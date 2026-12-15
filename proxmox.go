package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// VmResource mirrors Proxmox cluster/resources entries we care about.
type VmResource struct {
	Node    string `json:"node"`
	VMID    int    `json:"vmid"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	MaxCPU  int    `json:"maxcpu"`
	MaxMem  int64  `json:"maxmem"`
	MaxDisk int64  `json:"maxdisk"`
	Tags    string `json:"tags"`
}

type PveNode struct {
	Node       string  `json:"node"`
	Status     string  `json:"status"`
	Uptime     int64   `json:"uptime"`
	MaxMem     int64   `json:"maxmem"`
	Mem        int64   `json:"mem"`
	MaxCPU     int     `json:"maxcpu"`
	CPU        float64 `json:"cpu"`
	PVEVersion string  `json:"pveversion"`
}

// NodeSync pulls VMs from a Proxmox node and upserts them.
// tenantID expliciet: de achtergrond-ticker heeft geen request-context (lastTenant=0).
func (s *Server) NodeSync(tenantID, nodeID int64) (map[string]any, error) {
	name, host, tokenID, secret, err := s.store.NodeSecret(tenantID, nodeID)
	if err != nil {
		return nil, errors.New("node niet gevonden")
	}
	client := NewProxmoxClient(host, tokenID, secret)
	client.Token = tokenID
	client.Secret = secret

	ns, err := client.ListNodes()
	if err != nil {
		_, _ = s.store.dbExec(`UPDATE nodes SET status='offline', last_sync=now() WHERE id=$1 AND tenant_id=$2`, nodeID, tenantID)
		return nil, fmt.Errorf("proxmox onbereikbaar: %w", err)
	}
	totalCores := 0
	for _, n := range ns {
		totalCores += n.MaxCPU
	}
	vms, err := client.ListVMs(name)
	if err != nil {
		_, _ = s.store.dbExec(`UPDATE nodes SET status='offline', last_sync=now() WHERE id=$1 AND tenant_id=$2`, nodeID, tenantID)
		return nil, fmt.Errorf("proxmox VM-lijst: %w", err)
	}
	ins, upd, err := s.store.ServersUpsertFromPVEMetrics(tenantID, nodeID, vms, time.Now())
	if err != nil {
		return nil, err
	}
	_ = s.store.VpsMetricsSync(tenantID, nodeID)
	s.storeServerSamples(tenantID, name, vms)
	_, _ = s.store.dbExec(`UPDATE nodes SET status='online', core_count=$3, pve_version=$4, last_sync=now() WHERE id=$1 AND tenant_id=$2`,
		nodeID, tenantID, totalCores, pveVersionOf(ns))

	return map[string]any{
		"node": name, "status": "online", "cores": totalCores,
		"vms_inserted": ins, "vms_updated": upd,
	}, nil
}

// storeServerSamples: per VM op deze node live-metrics ophalen en als 5-min-sample bewaren.
// Best-effort: grafiekdata mag sync nooit breken.
func (s *Server) storeServerSamples(tenantID int64, nodeName string, vms []VmResource) {
	go func() {
		for _, vm := range vms {
			data, err := s.pveClient(tenantID, nodeName).do("GET",
				fmt.Sprintf("/nodes/%s/qemu/%d/status/current", nodeName, vm.VMID), nil, false)
			if err != nil || data == nil {
				continue
			}
			var cur pveVmCurrent
			if json.Unmarshal(data, &cur) != nil {
				continue
			}
			var svID int64
			_ = s.store.db.QueryRow(`SELECT id FROM servers WHERE tenant_id=$1 AND pve_member=$2 AND vmid=$3`, tenantID, nodeName, vm.VMID).Scan(&svID)
			if svID == 0 {
				continue
			}
			memPct := 0.0
			if cur.MaxMem > 0 {
				memPct = float64(cur.Mem) / float64(cur.MaxMem) * 100
			}
			s.store.VmSamplePut(tenantID, svID, vm.VMID, cur.CPU*100, memPct, cur.NetIn, cur.NetOut, cur.Status)
		}
	}()
}

// pveClient: nieuwe client met de secrets van een tenant+node-naam.
func (s *Server) pveClient(tenantID int64, nodeName string) *ProxmoxClient {
	rows, err := s.store.db.Query(`SELECT host, token_id, secret FROM nodes WHERE tenant_id=$1 AND name=$2 AND node_type='proxmox' LIMIT 1`, tenantID, nodeName)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var host, tokenID, sealed string
	if !rows.Next() {
		return nil
	}
	if err := rows.Scan(&host, &tokenID, &sealed); err != nil {
		return nil
	}
	c := NewProxmoxClient(host, tokenID, unseal(sealed))
	c.Token = tokenID
	c.Secret = unseal(sealed)
	return c
}

func pveVersionOf(ns []PveNode) string {
	if len(ns) == 0 {
		return ""
	}
	for _, n := range ns {
		if n.PVEVersion != "" {
			return n.PVEVersion
		}
	}
	return strings.TrimSpace(ns[0].PVEVersion)
}

func withPort(host string, port int) string {
	if strings.Contains(host, ":") {
		return host
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// BMC actions over ipmitool shell-out.
func (s *Server) BMCAction(tenantID, nodeID int64, action string) (map[string]any, error) {
	name, bmcHost, user, pass, err := s.store.NodeBMCSecret(tenantID, nodeID)
	if err != nil {
		return nil, errors.New("BMC niet gevonden")
	}
	if err := checkBMCSafeHost(bmcHost); err != nil {
		return nil, err
	}
	switch action {
	case "status":
		out, err := ipmiStatus(bmcHost, user, pass)
		return map[string]any{"node": name, "action": "status", "output": out}, err
	case "on", "off", "reset", "soft":
		out, err := ipmiPower(bmcHost, user, pass, action)
		if err != nil {
			return map[string]any{"node": name, "action": action, "output": out}, fmt.Errorf("ipmitool: %w", err)
		}
		return map[string]any{"node": name, "action": action, "ok": true}, nil
	case "sensors":
		out, err := ipmiSdr(bmcHost, user, pass)
		return map[string]any{"node": name, "action": "sensors", "output": out}, err
	default:
		return nil, errors.New("onbekende BMC-actie")
	}
}

// Guard: BMC host must be a private/LAN address or allowlisted public IP — BMCs should never be exposed raw.
func checkBMCSafeHost(host string) error {
	h := host
	if i := strings.LastIndex(host, ":"); i > 0 {
		h = host[:i]
	}
	if looksLikeIP(h) {
		if isPrivateIP(h) {
			return nil
		}
		return fmt.Errorf("BMC op publiek IP is uitgesloten (veiligheidsregel); zet de BMC op een management-VLAN")
	}
	return nil // dns names trusted
}

// background context helper stubs (kept out of server.go to keep files focused)
func authFrom2() *AuthContext { return nil }

var _ = context.Background
