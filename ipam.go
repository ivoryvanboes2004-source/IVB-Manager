package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// ---------- Store: IPAM ----------

// PoolRow: één IPAM-pool.
type PoolRow struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	CIDR    string `json:"cidr"`
	Family  int    `json:"family"`
	Gateway string `json:"gateway"`
	Purpose string `json:"purpose"`
	Notes   string `json:"notes"`
}

// AddrRow: één IPAM-adres.
type AddrRow struct {
	ID       int64  `json:"id"`
	PoolID   int64  `json:"pool_id"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	Status   string `json:"status"`
	ServerID int64  `json:"server_id"`
	Rdns     string `json:"rdns"`
}

// IPAMPoolsList / IPAMPoolAdd
func (s *Store) IPAMPoolsList(tenantID int64) ([]PoolRow, error) {
	rows, err := s.db.Query(`SELECT id, name, cidr, family, COALESCE(gateway,''), purpose, COALESCE(notes,'') FROM ipam_pools WHERE tenant_id=$1 ORDER BY cidr`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PoolRow{}
	for rows.Next() {
		var p PoolRow
		if err := rows.Scan(&p.ID, &p.Name, &p.CIDR, &p.Family, &p.Gateway, &p.Purpose, &p.Notes); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) IPAMPoolAdd(tenantID int64, name, cidr, gateway, purpose, notes string) (int64, error) {
	fam := 4
	if strings.Contains(cidr, ":") {
		fam = 6
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO ipam_pools (tenant_id, name, cidr, family, gateway, purpose, notes) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		tenantID, name, cidr, fam, gateway, purpose, notes).Scan(&id)
	return id, err
}

// IPAMPoolDelete verwijdert pool + losse adressen (adres-rijen CASCADE niet; pool_id → NULL).
func (s *Store) IPAMPoolDelete(tenantID, poolID int64) error {
	_, err := s.dbExec(`DELETE FROM ipam_pools WHERE tenant_id=$1 AND id=$2`, tenantID, poolID)
	return err
}

// IPAMPoolSeed: genereer adressen uit de CIDR (alleen IPv4 /24 of kleiner, IPv6 /64 of /48 → te groot: alleen bestaande PTR's).
// Voor v4: alle host-adressen behalve net+broadcast en gateway. Voor v6: seed uit PowerDNS PTR's via caller.
func (s *Store) IPAMPoolSeed(tenantID, poolID int64) (int, error) {
	var cidr, gateway string
	var famInt int
	if err := s.db.QueryRow(`SELECT cidr, gateway, family FROM ipam_pools WHERE tenant_id=$1 AND id=$2`, tenantID, poolID).Scan(&cidr, &gateway, &famInt); err != nil {
		return 0, err
	}
	_, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return 0, fmt.Errorf("ongeldige CIDR: %w", err)
	}
	n := 0
	if v4 := ipnet.IP.To4(); v4 != nil && famInt == 4 {
		prefixLen, _ := ipnet.Mask.Size()
		if prefixLen < 24 {
			return 0, errors.New("v4-pool groter dan /24 wordt niet automatisch geseed — voeg adressen handmatig toe")
		}
		base := append([]byte(nil), v4.Mask(ipnet.Mask)...)
		for i := 1; i < (1 << (32 - prefixLen)); i++ {
			addr := append([]byte(nil), base...)
			addr[3] += byte(i)
			if addr[3] < byte(i) {
				continue // veld liep over
			}
			if gw := net.ParseIP(gateway); gw != nil && gw.To4().Equal(addr) {
				continue
			}
			if prefixLen == 24 && (addr[3] == 0 || addr[3] == 255) {
				continue
			}
			_, _ = s.dbExec(`INSERT INTO ipam_addresses (tenant_id, pool_id, ip, status) VALUES ($1,$2,$3,'free') ON CONFLICT (tenant_id, ip) DO UPDATE SET pool_id=$2`, tenantID, poolID, net.IP(addr).String())
			n++
			if n >= 4096 {
				break
			}
		}
	}
	return n, nil
}

// IPAMAddrSet: status/hostname/server op één adres.
func (s *Store) IPAMAddrSet(tenantID int64, ip, hostname, status string, serverID int64) error {
	if status != "" && status != "free" && status != "used" && status != "reserved" {
		return errors.New("ongeldige status (free|used|reserved)")
	}
	_, err := s.dbExec(`UPDATE ipam_addresses SET hostname=CASE WHEN $3<>'' THEN $3 ELSE hostname END,
		status=CASE WHEN $4<>'' THEN $4 ELSE status END,
		server_id=CASE WHEN $5<>0 THEN $5 ELSE server_id END,
		updated_at=now() WHERE tenant_id=$1 AND ip=$2`, tenantID, ip, hostname, status, serverID)
	return err
}

// IPAMAddrsList: alle adressen van een pool + vrije lijst.
func (s *Store) IPAMAddrsList(tenantID, poolID int64) ([]AddrRow, error) {
	rows, err := s.db.Query(`SELECT a.id, COALESCE(a.pool_id,0), a.ip, a.hostname, a.status, COALESCE(a.server_id,0), a.rdns
		FROM ipam_addresses a WHERE a.tenant_id=$1 AND (a.pool_id=$2 OR $2=0) ORDER BY a.ip`, tenantID, poolID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AddrRow{}
	for rows.Next() {
		var a AddrRow
		if err := rows.Scan(&a.ID, &a.PoolID, &a.IP, &a.Hostname, &a.Status, &a.ServerID, &a.Rdns); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------- handlers ----------

func (s *Server) handleIPAM(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	// auto-claim: server-IP's (alleen dotted-v4) mappen op IPAM-status (idempotent)
	_, _ = s.store.dbExec(`INSERT INTO ipam_addresses (tenant_id, pool_id, ip, hostname, status, server_id)
		SELECT sv.tenant_id, p.id,
		       COALESCE(NULLIF(sv.ip_address,''), split_part(COALESCE(sv.tags,''), ' ', 1)),
		       COALESCE(sv.name,''), 'used', sv.id
		FROM servers sv
		JOIN ipam_pools p ON p.tenant_id = sv.tenant_id
		WHERE sv.tenant_id=$1 AND COALESCE(NULLIF(sv.ip_address,''), split_part(COALESCE(sv.tags,''), ' ', 1)) ~ '^[0-9.]+$'
		ON CONFLICT (tenant_id, ip) DO UPDATE SET status='used', server_id=EXCLUDED.server_id, updated_at=now()`, uc.TenantID)
	pools, err := s.store.IPAMPoolsList(uc.TenantID)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	out := []map[string]any{}
	for _, p := range pools {
		addrs, _ := s.store.IPAMAddrsList(uc.TenantID, p.ID)
		used, free := 0, 0
		for _, a := range addrs {
			if a.Status == "free" {
				free++
			} else {
				used++
			}
		}
		out = append(out, map[string]any{"id": p.ID, "name": p.Name, "cidr": p.CIDR, "family": p.Family, "gateway": p.Gateway, "purpose": p.Purpose, "notes": p.Notes, "used": used, "free": free, "addrs_count": len(addrs)})
	}
	// pool-loos adressen
	loose, _ := s.store.IPAMAddrsList(uc.TenantID, 0)
	jsonOK(w, map[string]any{"pools": out, "loose": loose})
}

func (s *Server) handleIPAMPool(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !s.csrfCheck(r) {
		jsonErr(w, http.StatusForbidden, "CSRF vereist")
		return
	}
	var in struct {
		Name    string `json:"name"`
		CIDR    string `json:"cidr"`
		Gateway string `json:"gateway"`
		Purpose string `json:"purpose"`
		Notes   string `json:"notes"`
		Seed    bool   `json:"seed"`
		ID      int64  `json:"id"`
		Action  string `json:"action"` // delete|seed
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	switch in.Action {
	case "delete":
		if err := s.store.IPAMPoolDelete(uc.TenantID, in.ID); err != nil {
			jsonErr(w, 500, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true})
		return
	case "seed":
		n, err := s.store.IPAMPoolSeed(uc.TenantID, in.ID)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "seeded": n})
		return
	}
	if in.Name == "" || in.CIDR == "" {
		jsonErr(w, http.StatusBadRequest, "naam + CIDR verplicht")
		return
	}
	if _, _, err := net.ParseCIDR(in.CIDR); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige CIDR (bijv. 89.23.83.0/24)")
		return
	}
	purpose := in.Purpose
	if purpose == "" {
		purpose = "vps"
	}
	id, err := s.store.IPAMPoolAdd(uc.TenantID, in.Name, in.CIDR, in.Gateway, purpose, in.Notes)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	seeded := 0
	if in.Seed {
		seeded, _ = s.store.IPAMPoolSeed(uc.TenantID, id)
	}
	jsonOK(w, map[string]any{"ok": true, "id": id, "seeded": seeded})
}

func (s *Server) handleIPAMAddr(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !s.csrfCheck(r) {
		jsonErr(w, http.StatusForbidden, "CSRF vereist")
		return
	}
	var in struct {
		IP       string `json:"ip"`
		Hostname string `json:"hostname"`
		Status   string `json:"status"`
		ServerID int64  `json:"server_id"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	if net.ParseIP(strings.TrimSpace(in.IP)) == nil {
		jsonErr(w, http.StatusBadRequest, "ongeldig IP")
		return
	}
	if err := s.store.IPAMAddrSet(uc.TenantID, strings.TrimSpace(in.IP), safeStr(in.Hostname, 120), safeStr(in.Status, 12), in.ServerID); err != nil {
		jsonErr(w, 400, err.Error())
		return
	}
	jsonOK(w, map[string]any{"ok": true})
}

// ---------- VPS-job handlers ----------

// handleVpsJob: POST {server_id, job_type, os} — queue een provisioning-job.
func (s *Server) handleVpsJob(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !s.csrfCheck(r) {
		jsonErr(w, http.StatusForbidden, "CSRF vereist")
		return
	}
	var in struct {
		ServerID int64  `json:"server_id"`
		JobType  string `json:"job_type"`
		Os       string `json:"os"`
		Name     string `json:"name"`
		Cores    int    `json:"cores"`
		MemoryMB int    `json:"memory_mb"`
		DiskGB   int    `json:"disk_gb"`
		Bridge   string `json:"bridge"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	if in.JobType == "" {
		in.JobType = "reinstall"
	}
	spec := in.Os
	if in.JobType == "build" {
		// build: server_id is 0 (nieuwe VM); spec = JSON met resources
		smp := map[string]any{"name": in.Name, "cores": in.Cores, "memory_mb": in.MemoryMB, "disk_gb": in.DiskGB, "bridge": in.Bridge, "os": in.Os}
		b, _ := json.Marshal(smp)
		spec = string(b)
		if in.Name == "" {
			jsonErr(w, http.StatusBadRequest, "naam vereist voor build")
			return
		}
		id0, err := s.store.VpsJobAdd(uc.TenantID, 0, 0, 0, "build", spec, uc.UserID)
		if err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "job_id": id0, "status": "queued"})
		return
	}
	sv, err := s.store.ServerOfTenant(uc.TenantID, in.ServerID)
	if err != nil {
		jsonErr(w, http.StatusNotFound, "server niet gevonden")
		return
	}
	if spec == "" && in.JobType == "reinstall" {
		jsonErr(w, http.StatusBadRequest, "os vereist voor reinstall")
		return
	}
	id, err := s.store.VpsJobAdd(uc.TenantID, sv.ID, sv.VmID, sv.NodeID, in.JobType, spec, uc.UserID)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	jsonOK(w, map[string]any{"ok": true, "job_id": id, "status": "queued"})
}

// handleVpsJobs: GET — jobs + OS-catalogus.
func (s *Server) handleVpsJobs(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	jobs, err := s.store.VpsJobsList(uc.TenantID, 25)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	jsonOK(w, map[string]any{"jobs": jobs, "os_list": isoList()})
}
