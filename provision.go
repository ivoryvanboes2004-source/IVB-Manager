package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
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
	case "reinstall", "password_reset", "iso_mount", "build":
	default:
		return 0, errors.New("ongeldig job-type")
	}
	var svID interface{}
	if serverID > 0 {
		svID = serverID
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO vps_jobs (tenant_id, server_id, vmid, node_id, job_type, os, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		tenantID, svID, vmid, nodeID, jobType, os, createdBy).Scan(&id)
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
				if j.ServerID == 0 && j.JobType != "build" {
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
					case "build":
						s.store.VpsJobProgress(j.ID, 30, "Cloud-VPS bouwen…")
						res, berr := s.CloudVpsCreate(j.TenantID, j.Os)
						if berr != nil {
							s.store.VpsJobDone(j.ID, "failed", berr.Error())
						} else {
							b, _ := json.Marshal(res)
							s.store.VpsJobDone(j.ID, "done", "gebouwd: "+string(b))
						}
					case "password_reset":
						s.store.VpsJobProgress(j.ID, 50, "wachtwoord-reset via PVE-agent…")
						pw, perr := s.ResetVpsPassword(j.TenantID, j.ServerID)
						if perr != nil {
							s.store.VpsJobDone(j.ID, "failed", perr.Error())
						} else {
							s.store.VpsJobDone(j.ID, "done", "root-wachtwoord: "+pw)
						}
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

// ---------- Cloud-VPS provisioning (Virtualizor-stijl) ----------

// CloudVpsCreate: nieuwe VM op een Proxmox-node van de tenant.
// specJSON: {"name":"web01","cores":2,"memory_mb":4096,"disk_gb":40,"bridge":"vmbr0","os":"debian-12"}
// Stappen: node kiezen → next VMID → VM aanmaken (ISO bij bekende OS) → servers-rij registreren → starten.
func (s *Server) CloudVpsCreate(tenantID int64, specJSON string) (map[string]any, error) {
	spec := map[string]any{}
	if specJSON != "" {
		if err := json.Unmarshal([]byte(specJSON), &spec); err != nil {
			return nil, errors.New("spec is geen geldige JSON")
		}
	}
	get := func(k string, dflt float64) float64 {
		if v, ok := spec[k].(float64); ok {
			return v
		}
		return dflt
	}
	name := strField(spec, "name", "cloudvps")
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,62}$`).MatchString(name) {
		return nil, errors.New("ongeldige naam")
	}
	cores := int(get("cores", 2))
	memMB := int(get("memory_mb", 4096))
	diskGB := int(get("disk_gb", 40))
	bridge := strField(spec, "bridge", "vmbr0")
	os := strField(spec, "os", "debian-12")
	cloudAccID := int64(get("cloud_acc_id", 0))
	custID := int64(get("customer_id", 0))
	withIP, _ := spec["with_ip"].(bool)

	// Proxmox-nodes van tenant (online eerst)
	nodes, err := s.store.NodeList(tenantID)
	if err != nil {
		return nil, errors.New("nodes onleesbaar")
	}
	var node *Node
	for i := range nodes {
		if nodes[i].NodeType == "proxmox" && nodes[i].Status != "offline" {
			node = &nodes[i]
			break
		}
	}
	if node == nil {
		return nil, errors.New("geen beschikbare Proxmox-node")
	}
	nm, host, tokenID, secret, err := s.store.NodeSecret(tenantID, node.ID)
	if err != nil {
		return nil, errors.New("node-credentials onleesbaar")
	}
	nodeName := node.Name
	if nodeName == "" {
		nodeName = nm
	}
	pve := NewProxmoxClient(host, tokenID, secret)

	// volgende VMID
	nid, err := pve.do("GET", "/cluster/nextid", nil, false)
	if err != nil {
		return nil, fmt.Errorf("pve nextid: %w", err)
	}
	vmid, err := strconv.Atoi(strings.Trim(strings.ReplaceAll(string(nid), "\"", ""), " \n"))
	if err != nil {
		return nil, errors.New("pve nextid onleesbaar")
	}

	cfg := map[string]string{
		"vmid":   strconv.Itoa(vmid),
		"name":   name,
		"cores":  strconv.Itoa(cores),
		"memory": strconv.Itoa(memMB),
		"scsi0":  fmt.Sprintf("local-lvm:%d", diskGB),
		"net0":   fmt.Sprintf("virtio,bridge=%s", bridge),
		"ostype": "l26",
		"agent":  "1",
		"boot":   "order=scsi0",
	}
	if iso, ok := isoForOS(os); ok {
		if isoExists(pve, nodeName, iso) {
			cfg["ide2"] = iso + ",media=cdrom"
			cfg["boot"] = "order=ide2,scsi0"
		}
	}
	values := url.Values{}
	for k, v := range cfg {
		values.Set(k, v)
	}
	if _, err := pve.do("POST", fmt.Sprintf("/nodes/%s/qemu", nodeName), strings.NewReader(values.Encode()), true); err != nil {
		return nil, fmt.Errorf("pve create: %w", err)
	}

	// servers-rij registreren (met cloud-account/klant-koppeling)
	var svID int64
	if err := s.store.db.QueryRow(`INSERT INTO servers (tenant_id, node_id, vmid, name, status, cores, memory_mb, disk_gb, pve_member, tags, cloud_account_id, assigned_to, price_eur)
		VALUES ($1,$2,$3,$4,'queued',$5,$6,$7,$8,'cloudvps',$9,$10,$11) RETURNING id`,
		tenantID, node.ID, vmid, name, cores, memMB, diskGB, nodeName, nullInt64(cloudAccID), nullInt64(custID), s.store.cloudVMPriceFor(tenantID, cores, memMB, diskGB, withIP)).Scan(&svID); err != nil {
		return nil, fmt.Errorf("servers-registratie: %w", err)
	}
	// klantportaal: vps-regel + klantkoppeling (zodat de klant hem meteen ziet)
	if custID > 0 {
		if vpsID, err := s.store.VpsCreate(tenantID, svID, node.ID, vmid); err == nil {
			_, _ = s.store.VpsSetCustomer(tenantID, vpsID, custID)
		}
	}
	// IP claimen uit IPAM-pool indien gewenst (within limiet gecontroleerd door CloudVMCreate)
	if withIP {
		if ip := s.store.IPAMClaimFree(tenantID, name, svID); ip != "" {
			_, _ = s.store.dbExec(`UPDATE servers SET ip_address=$2 WHERE id=$1`, svID, ip)
		}
	}
	if err := pve.VMStart(nodeName, vmid); err != nil {
		return map[string]any{"ok": true, "vmid": vmid, "server_id": svID, "node": nodeName, "start": err.Error()}, nil
	}
	return map[string]any{"ok": true, "vmid": vmid, "server_id": svID, "node": nodeName, "os": os}, nil
}

// strField: string-veld uit spec-map met default.
func strField(m map[string]any, key, dflt string) string {
	if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return dflt
}

// ResetVpsPassword: root-wachtwoord resetten via PVE (guest-agent exec);
// nieuwe credentials landen (één keer) in de job-message van de bijbehorende reset-job.
func (s *Server) ResetVpsPassword(tenantID, serverID int64) (string, error) {
	sv, err := s.store.ServerOfTenant(tenantID, serverID)
	if err != nil {
		return "", errors.New("server niet gevonden")
	}
	nm, host, tokenID, secret, err := s.store.NodeSecret(tenantID, sv.NodeID)
	if err != nil {
		return "", errors.New("node niet gevonden")
	}
	node := sv.PveMember
	if node == "" {
		node = nm
	}
	pve := NewProxmoxClient(host, tokenID, secret)
	pw := randToken(14)
	hash, err := execCommand(fmt.Sprintf("openssl passwd -6 %q", pw))
	if err != nil {
		return "", errors.New("hash genereren mislukt")
	}
	cmd := fmt.Sprintf("sudo usermod -p %q root 2>/dev/null || usermod -p %q root", hash, hash)
	body, _ := json.Marshal(map[string]any{"command": []string{"bash", "-lc", cmd}})
	if _, err := pve.do("POST", fmt.Sprintf("/nodes/%s/qemu/%d/agent/exec", node, sv.VmID), bytes.NewReader(body), false); err != nil {
		return "", fmt.Errorf("qemu-agent: %w (guest-agent geïnstalleerd? Draait de VM?)", err)
	}
	// audit (zonder geheim)
	_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,'system','password_reset',$2)`,
		tenantID, "root-wachtwoord gereset voor server "+strconv.FormatInt(serverID, 10))
	return pw, nil
}

// execCommand: voert shell-commando lokaal uit en Geeft stdout.
func execCommand(cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "bash", "-c", cmd).Output()
	return strings.TrimSpace(string(out)), err
}
