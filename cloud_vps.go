package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
)

// ---------------------------------------------------------------------------
// VPS Cloud (Virtualizor-stijl): een klant (customers.id) krijgt van de admin
// een cloud-account met resource-limieten (vCPU, RAM, disk, IP's). De klant
// maakt zelf VPS'en aan en verdeelt zijn limiet over zijn VPS'en.
// ---------------------------------------------------------------------------

// CloudAcc: resource-limiet + verbruik voor één klant.
type CloudAcc struct {
	ID         int64  `json:"id"`
	TenantID   int64  `json:"tenant_id"`
	CustomerID int64  `json:"customer_id"`
	Customer   string `json:"customer_name"`
	MaxCores   int    `json:"max_cores"`
	MaxMemMB   int    `json:"max_mem_mb"`
	MaxDiskGB  int    `json:"max_disk_gb"`
	MaxIPs     int    `json:"max_ips"`
	Active     bool   `json:"active"`
	Note       string `json:"note"`
	Created    string `json:"created_at"`
	// verbruik (geaggregeerd)
	UsedCores int        `json:"used_cores"`
	UsedMemMB int        `json:"used_mem_mb"`
	UsedDisk  int64      `json:"used_disk_gb"`
	UsedIPs   int        `json:"used_ips"`
	VMCount   int        `json:"vm_count"`
	Price     eurNumeric `json:"price_eur"`
}

// eurNumeric: bedrag als float met 2 decimalen voor JSON.
type eurNumeric = float64

// CloudPricing: eenheidsprijzen per tenant (betalen naar rato).
type CloudPricing struct {
	PerCoreEUR   eurNumeric `json:"per_core"`
	PerGBRAMEUR  eurNumeric `json:"per_gb_ram"`
	PerGBDiskEUR eurNumeric `json:"per_gb_disk"`
	PerIPEUR     eurNumeric `json:"per_ip"`
	UpdatedAt    string     `json:"updated_at"`
}

// CloudPricingGet: prijzen van tenant (defaults als er geen rij is).
func (s *Store) CloudPricingGet(tenantID int64) CloudPricing {
	var p CloudPricing
	err := s.db.QueryRow(`SELECT price_per_core_eur, price_per_gb_ram_eur, price_per_gb_disk_eur, price_per_ip_eur,
		to_char(updated_at,'DD-MM HH24:MI') FROM cloud_pricing WHERE tenant_id=$1`, tenantID).
		Scan(&p.PerCoreEUR, &p.PerGBRAMEUR, &p.PerGBDiskEUR, &p.PerIPEUR, &p.UpdatedAt)
	if err != nil {
		// geen rij: defaults
		p = CloudPricing{PerCoreEUR: 1.5, PerGBRAMEUR: 1.0, PerGBDiskEUR: 0.15, PerIPEUR: 1.5, UpdatedAt: ""}
	}
	return p
}

// CloudPricingSet: eenheidsprijzen bijwerken (admin).
func (s *Store) CloudPricingSet(tenantID int64, core, ram, disk, ip float64) error {
	if core < 0 || ram < 0 || disk < 0 || ip < 0 {
		return errors.New("prijzen kunnen niet negatief zijn")
	}
	_, err := s.dbExec(`INSERT INTO cloud_pricing (tenant_id, price_per_core_eur, price_per_gb_ram_eur, price_per_gb_disk_eur, price_per_ip_eur)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id) DO UPDATE SET price_per_core_eur=$2, price_per_gb_ram_eur=$3, price_per_gb_disk_eur=$4, price_per_ip_eur=$5, updated_at=now()`,
		tenantID, core, ram, disk, ip)
	return err
}

// CloudVMPrice: maandprijs voor een VM-spec naar rato.
func cloudVMPrice(p CloudPricing, cores, memMB, diskGB int, withIP bool) eurNumeric {
	price := float64(cores)*p.PerCoreEUR + (float64(memMB)/1024)*p.PerGBRAMEUR + float64(diskGB)*p.PerGBDiskEUR
	if withIP {
		price += p.PerIPEUR
	}
	return eurNumeric(math.Round(price*100) / 100)
}

// serversPriceSync: herberekent price_eur voor alle cloud-VM's van een tenant
// (na prijswijziging; met_ip afgeleid van ip_address; only rows met cloud_account_id).
func (s *Store) serversPriceSync(tenantID int64) {
	p := s.CloudPricingGet(tenantID)
	rows, err := s.db.Query(`SELECT id, cores, memory_mb, disk_gb, (ip_address IS NOT NULL AND ip_address<>'') FROM servers WHERE tenant_id=$1 AND cloud_account_id IS NOT NULL AND status<>'deleted'`, tenantID)
	if err != nil {
		return
	}
	defer rows.Close()
	type row struct {
		id           int64
		cores, memMB int
		diskGB       int64
		withIP       bool
	}
	var upd []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.cores, &r.memMB, &r.diskGB, &r.withIP); err != nil {
			return
		}
		upd = append(upd, r)
	}
	for _, r := range upd {
		_, _ = s.dbExec(`UPDATE servers SET price_eur=$2 WHERE id=$1`, r.id, cloudVMPrice(p, r.cores, r.memMB, int(r.diskGB), r.withIP))
	}
}

// CloudAccAdd: maak cloud-account voor een klant (admin-actie).
func (s *Store) CloudAccAdd(tenantID, customerID int64, maxCores, maxMemMB, maxDiskGB, maxIPs int, note string) (int64, error) {
	if maxCores <= 0 || maxMemMB <= 0 || maxDiskGB <= 0 || maxIPs < 0 {
		return 0, errors.New("limieten moeten positief zijn (ips mag 0 zijn)")
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO cloud_accounts (tenant_id, customer_id, max_cores, max_mem_mb, max_disk_gb, max_ips, note)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')) RETURNING id`,
		tenantID, customerID, maxCores, maxMemMB, maxDiskGB, maxIPs, note).Scan(&id)
	return id, err
}

// CloudAccUpdate: limieten aanpassen (admin-actie).
func (s *Store) CloudAccUpdate(tenantID, accID int64, maxCores, maxMemMB, maxDiskGB, maxIPs int, active *bool) error {
	if maxCores <= 0 || maxMemMB <= 0 || maxDiskGB <= 0 || maxIPs < 0 {
		return errors.New("limieten moeten positief zijn (ips mag 0 zijn)")
	}
	if active != nil {
		if _, err := s.dbExec(`UPDATE cloud_accounts SET max_cores=$3, max_mem_mb=$4, max_disk_gb=$5, max_ips=$6, active=$7 WHERE id=$1 AND tenant_id=$2`,
			accID, tenantID, maxCores, maxMemMB, maxDiskGB, maxIPs, *active); err != nil {
			return err
		}
		return nil
	}
	_, err := s.dbExec(`UPDATE cloud_accounts SET max_cores=$3, max_mem_mb=$4, max_disk_gb=$5, max_ips=$6 WHERE id=$1 AND tenant_id=$2`,
		accID, tenantID, maxCores, maxMemMB, maxDiskGB, maxIPs)
	return err
}

// CloudAccDelete.
func (s *Store) CloudAccDelete(tenantID, accID int64) error {
	_, err := s.dbExec(`DELETE FROM cloud_accounts WHERE id=$1 AND tenant_id=$2`, accID, tenantID)
	return err
}

// CloudAccUsage: verbruik van één account (som van niet-verwijderde VM's).
type cloudUsage struct {
	cores, memMB int
	diskGB       int64
	ips          int
	count        int
}

func (s *Store) cloudUsage(accID int64) cloudUsage {
	var u cloudUsage
	_ = s.db.QueryRow(`SELECT COALESCE(SUM(cores),0), COALESCE(SUM(memory_mb),0), COALESCE(SUM(disk_gb),0),
		COUNT(*) FILTER (WHERE ip_address IS NOT NULL AND ip_address<>''), COUNT(*)
		FROM servers WHERE cloud_account_id=$1 AND status<>'deleted'`, accID).
		Scan(&u.cores, &u.memMB, &u.diskGB, &u.ips, &u.count)
	return u
}

// CloudAccOf: één account (tenant-scope).
func (s *Store) CloudAccOf(tenantID, accID int64) (CloudAcc, error) {
	accs, err := s.CloudAccsList(tenantID)
	if err != nil {
		return CloudAcc{}, err
	}
	for _, a := range accs {
		if a.ID == accID {
			return a, nil
		}
	}
	return CloudAcc{}, errors.New("cloud-account niet gevonden")
}

// CloudAccsList: accounts + verbruik.
func (s *Store) CloudAccsList(tenantID int64) ([]CloudAcc, error) {
	rows, err := s.db.Query(`SELECT a.id, a.customer_id, COALESCE(c.name,'?'), a.max_cores, a.max_mem_mb, a.max_disk_gb, a.max_ips, a.active, COALESCE(a.note,''),
		to_char(a.created_at,'DD-MM HH24:MI')
		FROM cloud_accounts a LEFT JOIN customers c ON c.id=a.customer_id
		WHERE a.tenant_id=$1 ORDER BY a.id`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CloudAcc{}
	for rows.Next() {
		var a CloudAcc
		if err := rows.Scan(&a.ID, &a.CustomerID, &a.Customer, &a.MaxCores, &a.MaxMemMB, &a.MaxDiskGB, &a.MaxIPs, &a.Active, &a.Note, &a.Created); err != nil {
			return nil, err
		}
		u := s.cloudUsage(a.ID)
		a.UsedCores, a.UsedMemMB, a.UsedDisk, a.UsedIPs, a.VMCount = u.cores, u.memMB, u.diskGB, u.ips, u.count
		out = append(out, a)
	}
	return out, rows.Err()
}

// cloudVMPriceFor: store-wrapper voor prijsberekening bij build-registratie.
func (s *Store) cloudVMPriceFor(tenantID int64, cores, memMB, diskGB int, withIP bool) eurNumeric {
	return cloudVMPrice(s.CloudPricingGet(tenantID), cores, memMB, diskGB, withIP)
}

// CloudVMCreate: klant maakt zelf een VPS binnen zijn limieten.
// spec: {"name","cores","memory_mb","disk_gb","bridge","os","with_ip":bool}
// Valideert limieten, claimt een IP uit IPAM (optioneel), queue'd de build-job.
func (s *Server) CloudVMCreate(tenantID, accID, userID int64, spec map[string]any) (int64, eurNumeric, error) {
	var (
		custID     int64
		maxC, maxM int
		maxD       int
		maxI       int
		active     bool
	)
	err := s.store.db.QueryRow(`SELECT customer_id, max_cores, max_mem_mb, max_disk_gb, max_ips, active FROM cloud_accounts WHERE id=$1 AND tenant_id=$2`,
		accID, tenantID).Scan(&custID, &maxC, &maxM, &maxD, &maxI, &active)
	if err != nil {
		return 0, 0, errors.New("cloud-account niet gevonden")
	}
	if !active {
		return 0, 0, errors.New("cloud-account is gepauzeerd")
	}
	get := func(k string) float64 {
		if v, ok := spec[k].(float64); ok {
			return v
		}
		return 0
	}
	name, _ := spec["name"].(string)
	os, _ := spec["os"].(string)
	if os == "" {
		os = "debian-12"
	}
	withIP, _ := spec["with_ip"].(bool)
	cores := int(get("cores"))
	memMB := int(get("memory_mb"))
	diskGB := int(get("disk_gb"))
	if cores <= 0 || memMB <= 0 || diskGB <= 0 {
		return 0, 0, errors.New("cores, memory_mb en disk_gb zijn vereist")
	}
	if !regexpNameOK(name) {
		return 0, 0, errors.New("ongeldige naam")
	}
	u := s.store.cloudUsage(accID)
	if u.cores+cores > maxC {
		return 0, 0, fmt.Errorf("limiet CPU: %d van %d vCPU in gebruik, %d gevraagd", u.cores, maxC, cores)
	}
	if u.memMB+memMB > maxM {
		return 0, 0, fmt.Errorf("limiet RAM: %d van %d MB in gebruik, %d gevraagd", u.memMB, maxM, memMB)
	}
	if u.diskGB+int64(diskGB) > int64(maxD) {
		return 0, 0, fmt.Errorf("limiet storage: %d van %d GB in gebruik, %d gevraagd", u.diskGB, maxD, diskGB)
	}
	if withIP && u.ips+1 > maxI {
		return 0, 0, fmt.Errorf("limiet IP's: %d van %d in gebruik", u.ips, maxI)
	}
	price := cloudVMPrice(s.store.CloudPricingGet(tenantID), cores, memMB, diskGB, withIP)
	jobID, err := s.store.VpsJobAdd(tenantID, 0, 0, 0, "build", cloudSpecJSON(name, cores, memMB, diskGB, os), userID)
	if err != nil {
		return 0, 0, err
	}
	// koppel klant + cloud-account later aan de servers-rij via job-result; bewaar intent in job-spec
	_, _ = s.store.dbExec(`UPDATE vps_jobs SET os=$2 WHERE id=$1`,
		jobID, cloudSpecWithAcc(name, cores, memMB, diskGB, os, accID, custID, withIP))
	return jobID, price, nil
}

// cloudSpecJSON: build-spec string.
func cloudSpecJSON(name string, cores, memMB, diskGB int, os string) string {
	return fmt.Sprintf(`{"name":%q,"cores":%d,"memory_mb":%d,"disk_gb":%d,"os":%q}`, name, cores, memMB, diskGB, os)
}

// cloudSpecWithAcc: spec + cloud-meta (acc/customer/ip-wens) voor de build-worker.
func cloudSpecWithAcc(name string, cores, memMB, diskGB int, os string, accID, custID int64, withIP bool) string {
	return fmt.Sprintf(`{"name":%q,"cores":%d,"memory_mb":%d,"disk_gb":%d,"os":%q,"cloud_acc_id":%d,"customer_id":%d,"with_ip":%t}`,
		name, cores, memMB, diskGB, os, accID, custID, withIP)
}

// regexpNameOK: hostname-label-check (zelfde regex als CloudVpsCreate).
func regexpNameOK(name string) bool {
	if len(name) == 0 || len(name) > 63 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		okAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !(okAlnum || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

var _ = strconv.Itoa // keep import alive (removed if unused)

// nullInt64: 0 → NULL, anders waarde.
func nullInt64(v int64) interface{} {
	if v == 0 {
		return nil
	}
	return v
}

// IPAMClaimFree: claim het eerste vrije adres uit de eerste pool van de tenant.
// Leeg resultaat = geen free adres (geen fout: VPS kan zonder IP gebouwd worden).
func (s *Store) IPAMClaimFree(tenantID int64, hostname string, serverID int64) string {
	var ip string
	err := s.db.QueryRow(`UPDATE ipam_addresses SET status='used', hostname=CASE WHEN $2<>'' THEN $2 ELSE hostname END,
		server_id=CASE WHEN $3<>0 THEN $3 ELSE server_id END, updated_at=now()
		WHERE id = (SELECT a.id FROM ipam_addresses a
			JOIN ipam_pools p ON p.id=a.pool_id AND p.tenant_id=a.tenant_id
			WHERE a.tenant_id=$1 AND a.status='free' ORDER BY a.ip LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING ip`, tenantID, hostname, serverID).Scan(&ip)
	if err != nil {
		return ""
	}
	return ip
}

// ---------- HTTP-handlers ----------

// handleCloudPricing: GET prijzen; POST {per_core, per_gb_ram, per_gb_disk, per_ip} (admin).
func (s *Server) handleCloudPricing(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method == http.MethodGet {
		jsonOK(w, s.store.CloudPricingGet(uc.TenantID))
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		PerCore   float64 `json:"per_core"`
		PerGBRAM  float64 `json:"per_gb_ram"`
		PerGBDisk float64 `json:"per_gb_disk"`
		PerIP     float64 `json:"per_ip"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	if err := s.store.CloudPricingSet(uc.TenantID, in.PerCore, in.PerGBRAM, in.PerGBDisk, in.PerIP); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.serversPriceSync(uc.TenantID)
	_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'cloud_pricing_update',$3)`,
		uc.TenantID, uc.Email, fmt.Sprintf("eenheidsprijzen: %.2f/vCPU, %.2f/GB RAM, %.2f/GB disk, %.2f/IP", in.PerCore, in.PerGBRAM, in.PerGBDisk, in.PerIP))
	jsonOK(w, map[string]any{"ok": true, "pricing": s.store.CloudPricingGet(uc.TenantID)})
}

// handleCloudAccounts: GET lijst; POST {action: add|update|delete, ...}.
func (s *Server) handleCloudAccounts(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method == http.MethodGet {
		accs, err := s.store.CloudAccsList(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, err.Error())
			return
		}
		jsonOK(w, map[string]any{"accounts": accs})
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		Action     string `json:"action"`
		ID         int64  `json:"id"`
		CustomerID int64  `json:"customer_id"`
		MaxCores   int    `json:"max_cores"`
		MaxMemMB   int    `json:"max_mem_mb"`
		MaxDiskGB  int    `json:"max_disk_gb"`
		MaxIPs     int    `json:"max_ips"`
		Active     *bool  `json:"active"`
		Note       string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	switch in.Action {
	case "add":
		if in.CustomerID <= 0 {
			jsonErr(w, http.StatusBadRequest, "customer_id vereist")
			return
		}
		// klant moet bij de tenant horen
		if _, err := s.store.CustomerOfTenant(uc.TenantID, in.CustomerID); err != nil {
			jsonErr(w, http.StatusNotFound, "klant niet gevonden")
			return
		}
		id, err := s.store.CloudAccAdd(uc.TenantID, in.CustomerID, in.MaxCores, in.MaxMemMB, in.MaxDiskGB, in.MaxIPs, in.Note)
		if err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'cloud_acc_add',$3)`,
			uc.TenantID, uc.Email, fmt.Sprintf("cloud-account %d: klant %d, limiet %d vCPU/%d MB/%d GB/%d IP's", id, in.CustomerID, in.MaxCores, in.MaxMemMB, in.MaxDiskGB, in.MaxIPs))
		jsonOK(w, map[string]any{"ok": true, "id": id})
	case "update":
		if err := s.store.CloudAccUpdate(uc.TenantID, in.ID, in.MaxCores, in.MaxMemMB, in.MaxDiskGB, in.MaxIPs, in.Active); err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'cloud_acc_update',$3)`,
			uc.TenantID, uc.Email, fmt.Sprintf("cloud-account %d aangepast (limiet %d vCPU/%d MB/%d GB/%d IP's)", in.ID, in.MaxCores, in.MaxMemMB, in.MaxDiskGB, in.MaxIPs))
		jsonOK(w, map[string]any{"ok": true})
	case "delete":
		if err := s.store.CloudAccDelete(uc.TenantID, in.ID); err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'cloud_acc_delete',$3)`,
			uc.TenantID, uc.Email, "cloud-account "+strconv.FormatInt(in.ID, 10)+" verwijderd")
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusBadRequest, "onbekende action")
	}
}

// handleCloudVM: POST — klant (of admin namens klant) maakt een VPS binnen limieten.
func (s *Server) handleCloudVM(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		AccountID int64  `json:"account_id"`
		Name      string `json:"name"`
		Cores     int    `json:"cores"`
		MemoryMB  int    `json:"memory_mb"`
		DiskGB    int    `json:"disk_gb"`
		OS        string `json:"os"`
		WithIP    bool   `json:"with_ip"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	if in.Name == "" || in.Cores <= 0 || in.MemoryMB <= 0 || in.DiskGB <= 0 {
		jsonErr(w, http.StatusBadRequest, "naam, cores, memory_mb en disk_gb zijn vereist")
		return
	}
	spec := map[string]any{
		"name": in.Name, "cores": float64(in.Cores), "memory_mb": float64(in.MemoryMB),
		"disk_gb": float64(in.DiskGB), "os": in.OS, "with_ip": in.WithIP,
	}
	jobID, price, err := s.CloudVMCreate(uc.TenantID, in.AccountID, uc.UserID, spec)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'cloud_vm_create',$3)`,
		uc.TenantID, uc.Email, fmt.Sprintf("cloud-VPS %q aangevraagd (account %d): %d vCPU/%d MB/%d GB, €%.2f/mnd", in.Name, in.AccountID, in.Cores, in.MemoryMB, in.DiskGB, price))
	jsonOK(w, map[string]any{"ok": true, "job_id": jobID, "price_eur": price, "status": "queued"})
}

var (
	_ = json.Marshal
	_ = http.MethodGet
)
