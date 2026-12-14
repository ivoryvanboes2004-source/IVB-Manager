package main

import (
	"context"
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
func (s *Server) NodeSync(nodeID int64) (map[string]any, error) {
	uc := authFrom2()
	_ = uc
	name, host, tokenID, secret, err := s.store.NodeSecret(s.syncTenantID(), nodeID)
	if err != nil {
		return nil, errors.New("node niet gevonden")
	}
	client := NewProxmoxClient(host, tokenID, secret)
	client.Token = tokenID
	client.Secret = secret

	ns, err := client.ListNodes()
	if err != nil {
		_, _ = s.store.dbExec(`UPDATE nodes SET status='offline', last_sync=now() WHERE id=$1 AND tenant_id=$2`, nodeID, s.syncTenantID())
		return nil, fmt.Errorf("proxmox onbereikbaar: %w", err)
	}
	totalCores := 0
	for _, n := range ns {
		totalCores += n.MaxCPU
	}
	vms, err := client.ListVMs(name)
	if err != nil {
		_, _ = s.store.dbExec(`UPDATE nodes SET status='offline', last_sync=now() WHERE id=$1 AND tenant_id=$2`, nodeID, s.syncTenantID())
		return nil, fmt.Errorf("proxmox VM-lijst: %w", err)
	}
	ins, upd, err := s.store.ServersUpsertFromPVEMetrics(s.syncTenantID(), nodeID, vms, time.Now())
	if err != nil {
		return nil, err
	}
	_ = s.store.VpsMetricsSync(s.syncTenantID(), nodeID)
	_, _ = s.store.dbExec(`UPDATE nodes SET status='online', core_count=$3, pve_version=$4, last_sync=now() WHERE id=$1 AND tenant_id=$2`,
		nodeID, s.syncTenantID(), totalCores, pveVersionOf(ns))

	return map[string]any{
		"node": name, "status": "online", "cores": totalCores,
		"vms_inserted": ins, "vms_updated": upd,
	}, nil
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
