package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ---------- VPS-jobs (reinstall/build-queue) ----------

// VpsJobRow: één provisioning-job.
type VpsJobRow struct {
	ID       int64  `json:"id"`
	TenantID int64  `json:"tenant_id"`
	ServerID int64  `json:"server_id"`
	VmID     int    `json:"vmid"`
	NodeID   int64  `json:"node_id"`
	JobType  string `json:"job_type"`
	Os       string `json:"os"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
	Message  string `json:"message"`
	Created  string `json:"created_at"`
}

// VpsJobAdd: queue een job (job_type: reinstall|password_reset|iso_mount).
func (s *Store) VpsJobAdd(tenantID, serverID int64, vmid int, nodeID int64, jobType, os string, createdBy int64) (int64, error) {
	switch jobType {
	case "reinstall", "password_reset", "iso_mount":
	default:
		return 0, errors.New("ongeldig job-type")
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO vps_jobs (tenant_id, server_id, vmid, node_id, job_type, os, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		tenantID, serverID, vmid, nodeID, jobType, os, createdBy).Scan(&id)
	return id, err
}

// VpsJobNext: pakt de oudste queued job atomair (SKIP LOCKED) en zet hem op running.
func (s *Store) VpsJobNext() (VpsJobRow, bool, error) {
	var j VpsJobRow
	var sid, nid interface{}
	err := s.db.QueryRow(`UPDATE vps_jobs SET status='running', updated_at=now()
		WHERE id = (SELECT id FROM vps_jobs WHERE status='queued' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id, tenant_id, server_id, vmid, node_id, job_type, os`).Scan(&j.ID, &j.TenantID, &sid, &j.VmID, &nid, &j.JobType, &j.Os)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return j, false, nil
		}
		return j, false, err
	}
	if v, ok := sid.(int64); ok {
		j.ServerID = v
	}
	if v, ok := nid.(int64); ok {
		j.NodeID = v
	}
	return j, true, nil
}

func (s *Store) VpsJobProgress(id int64, progress int, message string) {
	_, _ = s.dbExec(`UPDATE vps_jobs SET progress=$2, message=$3, updated_at=now() WHERE id=$1`, id, progress, message)
}

func (s *Store) VpsJobDone(id int64, status, message string) {
	_, _ = s.dbExec(`UPDATE vps_jobs SET status=$2, message=$3, progress=CASE WHEN $2='done' THEN 100 ELSE progress END, updated_at=now() WHERE id=$1`, id, status, message)
}

// VpsJobsList: recent jobs van een tenant.
func (s *Store) VpsJobsList(tenantID int64, limit int) ([]VpsJobRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.Query(`SELECT j.id, COALESCE(j.server_id,0), j.vmid, COALESCE(j.node_id,0), j.job_type, j.os, j.status, j.progress, COALESCE(j.message,''),
		to_char(j.created_at,'DD-MM HH24:MI') FROM vps_jobs j WHERE j.tenant_id=$1 ORDER BY j.id DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VpsJobRow{}
	for rows.Next() {
		var j VpsJobRow
		if err := rows.Scan(&j.ID, &j.ServerID, &j.VmID, &j.NodeID, &j.JobType, &j.Os, &j.Status, &j.Progress, &j.Message, &j.Created); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// ---------- Reinstall via PVE ----------

// isoForOS: PVE-storage-string per OS-label. De ISO moet één keer handmatig op de
// node staan (owner-stap in PVE-UI of via een storage-download); we checken of hij bestaat.
func isoForOS(os string) (string, bool) {
	m := map[string]string{
		"debian-12":    "local:iso/debian-12-netinst.iso",
		"ubuntu-24.04": "local:iso/ubuntu-24.04-live-server.iso",
		"alpine-3.21":  "local:iso/alpine-virt-3.21.iso",
		"rocky-9":      "local:iso/rocky-9-minimal.iso",
	}
	f, ok := m[os]
	return f, ok
}

// isoList: labels voor UI/catalogus.
func isoList() []string {
	return []string{"debian-12", "ubuntu-24.04", "alpine-3.21", "rocky-9"}
}

// isoExists: bestaat <volid> op de node-storage 'local'?
func isoExists(c *ProxmoxClient, node, volid string) bool {
	data, err := c.do("GET", fmt.Sprintf("/nodes/%s/storage/local/content?content=iso", node), nil, false)
	if err != nil {
		return false
	}
	var items []struct {
		Volid string `json:"volid"`
	}
	if json.Unmarshal(data, &items) != nil {
		return false
	}
	for _, it := range items {
		if it.Volid == strings.TrimPrefix(volid, "local:iso/") || strings.HasSuffix(it.Volid, strings.TrimPrefix(volid, "local:")) {
			return true
		}
	}
	return false
}

// pveVMStatus: kleine statuslezer.
func pveVMStatus(c *ProxmoxClient, node string, vmid int) (string, error) {
	data, err := c.do("GET", fmt.Sprintf("/nodes/%s/qemu/%d/status/current", node, vmid), nil, false)
	if err != nil {
		return "", err
	}
	var cur struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(data, &cur); err != nil {
		return "", err
	}
	return cur.Status, nil
}

// ReinstallServer: stop → ISO+boot instellen → start. De klant doorloopt daarna de installer.
func (s *Server) ReinstallServer(tenantID, serverID int64, os string) (map[string]any, error) {
	volid, known := isoForOS(os)
	if !known {
		return nil, fmt.Errorf("onbekend OS '%s' — beschikbaar: %s", os, strings.Join(isoList(), ", "))
	}
	sv, err := s.store.ServerOfTenant(tenantID, serverID)
	if err != nil {
		return nil, errors.New("server niet gevonden")
	}
	name, host, tokenID, secret, err := s.store.NodeSecret(tenantID, sv.NodeID)
	if err != nil {
		return nil, errors.New("node niet gevonden")
	}
	pve := NewProxmoxClient(host, tokenID, secret)
	node := sv.PveMember
	if node == "" {
		node = name
	}
	if !isoExists(pve, node, volid) {
		return nil, fmt.Errorf("ISO '%s' staat niet in storage 'local' op %s — upload eerst (owner-stap)", volid, node)
	}
	_ = pve.VMStop(node, sv.VmID)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if st, gerr := pveVMStatus(pve, node, sv.VmID); gerr == nil && st == "stopped" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	cfg := fmt.Sprintf("ide2=%s,media=cdrom\nboot=ide2\n", volid)
	if _, err := pve.do("PUT", fmt.Sprintf("/nodes/%s/qemu/%d/config", node, sv.VmID), strings.NewReader(cfg), true); err != nil {
		return nil, fmt.Errorf("pve config: %w", err)
	}
	if err := pve.VMStart(node, sv.VmID); err != nil {
		return nil, fmt.Errorf("pve start: %w", err)
	}
	_ = s.store.ServerSetStatus(tenantID, serverID, "running")
	return map[string]any{"ok": true, "os": os, "iso": volid, "vmid": sv.VmID, "node": node}, nil
}

// RunVpsWorker: verwerkt queued jobs één voor één (backoff 3s als queue leeg).
func (s *Server) RunVpsWorker() {
	go func() {
		for {
			j, ok, err := s.store.VpsJobNext()
			if err == nil && ok {
				ok2 := true
				if j.ServerID == 0 {
					s.store.VpsJobDone(j.ID, "failed", "server onbekend")
					ok2 = false
				}
				if ok2 {
					switch j.JobType {
					case "reinstall":
						s.store.VpsJobProgress(j.ID, 20, "VM stoppen + ISO instellen…")
						res, rerr := s.ReinstallServer(j.TenantID, j.ServerID, j.Os)
						if rerr != nil {
							s.store.VpsJobDone(j.ID, "failed", rerr.Error())
						} else {
							b, _ := json.Marshal(map[string]any{"vmid": res["vmid"], "node": res["node"]})
							s.store.VpsJobDone(j.ID, "done", "installer geboot: "+string(b))
						}
					case "password_reset":
						s.store.VpsJobProgress(j.ID, 50, "root-wachtwoord reset via agent (nog stub)")
						s.store.VpsJobDone(j.ID, "queued", "wacht op agent-hook")
					default:
						s.store.VpsJobDone(j.ID, "failed", "onbekend job-type "+j.JobType)
					}
				}
				continue
			}
			time.Sleep(3 * time.Second)
		}
	}()
}
