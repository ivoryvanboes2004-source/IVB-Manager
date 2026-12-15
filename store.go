package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var ctxWith = context.WithValue

func contextWith(ctx context.Context, k, v any) context.Context {
	return ctxWith(ctx, k, v)
}

type Store struct {
	db         *sql.DB
	lastTenant int64
	mu         syncMutex
}

// tiny wrapper so we can swap later
type syncMutex = dummyMutex

type dummyMutex struct{}

func (dummyMutex) Lock()   {}
func (dummyMutex) Unlock() {}

func OpenStore(dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(time.Hour)
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ================= Auth / tenants =================

type Tenant struct {
	ID           int64
	Name         string
	Status       string
	InstanceKey  string
	NodesLimit   int
	PaidUntil    time.Time
	PricePerNode float64
	Currency     string
}

func (s *Store) CreateTenant(name string) (int64, error) {
	var id int64
	err := s.db.QueryRow(`INSERT INTO tenants (name) VALUES ($1) RETURNING id`, name).Scan(&id)
	return id, err
}

func (s *Store) CreateUser(tenantID int64, email, passwordHash, role string) (int64, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !validEmail(email) {
		return 0, errors.New("ongeldig e-mailadres")
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO users (tenant_id, email, password_hash, role) VALUES ($1,$2,$3,$4) RETURNING id`,
		tenantID, email, passwordHash, role).Scan(&id)
	return id, err
}

func (s *Store) UserByEmail(email string) (id, tenantID int64, pwHash, role string, err error) {
	err = s.db.QueryRow(`SELECT id, tenant_id, password_hash, role FROM users WHERE lower(email)=$1`,
		strings.ToLower(strings.TrimSpace(email))).Scan(&id, &tenantID, &pwHash, &role)
	if err == sql.ErrNoRows {
		return 0, 0, "", "", errors.New("gebruiker niet gevonden")
	}
	return
}

func (s *Store) UserTenant(userID int64) (int64, string, error) {
	var tenantID int64
	var email string
	err := s.db.QueryRow(`SELECT tenant_id, email FROM users WHERE id=$1`, userID).Scan(&tenantID, &email)
	return tenantID, email, err
}

type Session struct {
	TenantID  int64
	UserID    int64
	Role      string
	UserEmail string
}

func (s *Store) SessionCreate(userID, tenantID int64, role string, ttl time.Duration) (token string, err error) {
	token = randToken(32)
	_, err = s.db.Exec(`INSERT INTO sessions (token, user_id, tenant_id, role, expires_at) VALUES ($1,$2,$3,$4, now() + $5::interval)`,
		token, userID, tenantID, role, fmt.Sprintf("%d seconds", int(ttl.Seconds())))
	return token, err
}

func (s *Store) SessionLookup(token string) (Session, error) {
	var sess Session
	err := s.db.QueryRow(`
		SELECT se.tenant_id, se.user_id, se.role, u.email
		FROM sessions se JOIN users u ON u.id = se.user_id
		WHERE se.token = $1 AND se.expires_at > now()`,
		token).Scan(&sess.TenantID, &sess.UserID, &sess.Role, &sess.UserEmail)
	if err == sql.ErrNoRows {
		return sess, errors.New("session expired")
	}
	return sess, err
}

func (s *Store) SessionDelete(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token=$1`, token)
	return err
}

// CSRF token per session (random, stored; front-end echoes it in header)
// For simplicity derived from session token hash: H(token+"csrf")
func csrfFor(token string) string { return hashHex(token + "|csrf") }

// ================= Nodes =================

type Node struct {
	ID        int64  `json:"id"`
	TenantID  int64  `json:"tenant_id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Status    string `json:"status"`
	CoreCount int    `json:"core_count"`
	// secrets never leave this struct sealed-side
	TokenID      string     `json:"-"`
	Secret       string     `json:"-"` // stored sealed in prod
	NodeType     string     `json:"node_type"`
	ParentServer string     `json:"parent_server"`
	BMCUser      string     `json:"-"`
	BMCPass      string     `json:"-"`
	LastSync     *time.Time `json:"last_sync,omitempty"`
	PveVersion   string     `json:"pve_version,omitempty"`
}

func (s *Store) NodeAdd(tenantID int64, name, host, tokenID, secret string) (int64, error) {
	if !validHost(host) {
		return 0, errors.New("ongeldig host-adres")
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO nodes (tenant_id, name, host, token_id, secret, node_type) VALUES ($1,$2,$3,$4,$5,'proxmox') RETURNING id`,
		tenantID, safeStr(name, 80), strings.TrimSpace(host), safeStr(tokenID, 120), seal(secret)).Scan(&id)
	return id, err
}

func (s *Store) NodeAddBMC(tenantID int64, name, bmcHost, bmcUser, bmcPass, parentServer string) (int64, error) {
	if !validHost(bmcHost) {
		return 0, errors.New("ongeldig BMC-adres")
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO nodes (tenant_id, name, host, node_type, bmc_user, bmc_pass, parent_server) VALUES ($1,$2,$3,'bmc',$4,$5,$6) RETURNING id`,
		tenantID, safeStr(name, 80), strings.TrimSpace(bmcHost), seal(bmcUser), seal(bmcPass), safeStr(parentServer, 120)).Scan(&id)
	return id, err
}

func (s *Store) NodeList(tenantID int64) ([]Node, error) {
	rows, err := s.db.Query(`SELECT id, name, host, status, COALESCE(core_count,0), node_type, COALESCE(pve_version,''), last_sync, COALESCE(parent_server,'') FROM nodes WHERE tenant_id=$1 ORDER BY id`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.Name, &n.Host, &n.Status, &n.CoreCount, &n.NodeType, &n.PveVersion, &n.LastSync, &n.ParentServer); err != nil {
			return nil, err
		}
		n.TenantID = tenantID
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) NodeCount(tenantID int64) (int, error) {
	var c int
	err := s.db.QueryRow(`SELECT count(*) FROM nodes WHERE tenant_id=$1`, tenantID).Scan(&c)
	return c, err
}

func (s *Store) NodeSecret(tenantID, nodeID int64) (name, host, tokenID, secretOpen string, err error) {
	var sealed string
	err = s.db.QueryRow(`SELECT name, host, token_id, secret FROM nodes WHERE id=$1 AND tenant_id=$2 AND node_type='proxmox'`, nodeID, tenantID).
		Scan(&name, &host, &tokenID, &sealed)
	if err != nil {
		return
	}
	secretOpen = unseal(sealed)
	return
}

func (s *Store) NodeBMCSecret(tenantID, nodeID int64) (name, bmcHost, user, pass string, err error) {
	var su, sp string
	err = s.db.QueryRow(`SELECT name, host, bmc_user, bmc_pass FROM nodes WHERE id=$1 AND tenant_id=$2 AND node_type='bmc'`, nodeID, tenantID).
		Scan(&name, &bmcHost, &su, &sp)
	if err != nil {
		return
	}
	user, pass = unseal(su), unseal(sp)
	return
}

func (s *Store) NodeDelete(tenantID, nodeID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM nodes WHERE id=$1 AND tenant_id=$2`, nodeID, tenantID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, err
}

// ================= Servers (VMs) =================

type VmServer struct {
	ID         int64  `json:"id"`
	TenantID   int64  `json:"tenant_id"`
	NodeID     int64  `json:"node_id"`
	PveMember  string `json:"pve_member"`
	VmID       int    `json:"vmid"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Cores      int    `json:"cores"`
	MemoryMB   int    `json:"memory_mb"`
	DiskGB     int64  `json:"disk_gb"`
	IPAddress  string `json:"ip_address"`
	Tags       string `json:"tags"`
	Rdns       string `json:"rdns"`
	AssignedTo int64  `json:"assigned_to"`
}

func (s *Store) ServersUpsertFromPVE(tenantID, nodeID int64, vms []VmResource, now time.Time) (inserted, updated int, err error) {
	for _, vm := range vms {
		if vm.VMID == 0 {
			continue
		}
		// VM's die als cloud-build al in een andere tenant geregistreerd staan overslaan.
		var foreignCount int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM servers WHERE vmid=$1 AND node_id=$2 AND tenant_id<>$3 AND (cloud_account_id IS NOT NULL OR price_eur>0)`, vm.VMID, nodeID, tenantID).Scan(&foreignCount); err != nil {
			return inserted, updated, err
		}
		if foreignCount > 0 {
			continue
		}
		var id int64
		err := s.db.QueryRow(`INSERT INTO servers (tenant_id, node_id, vmid, name, status, pve_member, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (tenant_id, node_id, vmid) DO UPDATE SET name=EXCLUDED.name,
			  status=EXCLUDED.status, pve_member=EXCLUDED.pve_member, updated_at=EXCLUDED.updated_at
			RETURNING id, (xmax = 0) AS inserted`,
			tenantID, nodeID, vm.VMID, vm.Name, vm.Status, vm.Node, now).Scan(&id, &insertedOne)
		if err != nil {
			return inserted, updated, err
		}
		if insertedOne {
			inserted++
		} else {
			updated++
		}
	}
	return inserted, updated, nil
}

var insertedOne bool

func (s *Store) ServerList(tenantID int64, limit int) ([]VmServer, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id, node_id, COALESCE(pve_member,''), vmid, COALESCE(name,''), COALESCE(status,''), COALESCE(cores,0), COALESCE(memory_mb,0), COALESCE(disk_gb,0), COALESCE(ip_address,''), COALESCE(tags,''), COALESCE(rdns,''), COALESCE(assigned_to,0)
		FROM servers WHERE tenant_id=$1 ORDER BY node_id, vmid LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VmServer{}
	for rows.Next() {
		var sv VmServer
		var nodeID int64
		if err := rows.Scan(&sv.ID, &nodeID, &sv.PveMember, &sv.VmID, &sv.Name, &sv.Status, &sv.Cores, &sv.MemoryMB, &sv.DiskGB, &sv.IPAddress, &sv.Tags, &sv.Rdns, &sv.AssignedTo); err != nil {
			return nil, err
		}
		sv.TenantID = tenantID
		sv.NodeID = nodeID
		out = append(out, sv)
	}
	return out, rows.Err()
}

// RdnsEntry: één rDNS-record voor de subnet-overzichtspagina.
type RdnsEntry struct {
	ServerID   int64  `json:"server_id"`
	VmID       int    `json:"vmid"`
	Name       string `json:"name"`
	Node       string `json:"node"`
	IP         string `json:"ip"`
	Rdns       string `json:"rdns"`
	Status     string `json:"status"`
	InPowerDNS bool   `json:"in_powerdns"`
	Zone       string `json:"zone"`
}

// RdnsOverview: alle rDNS-rijen voor een tenant, gegroepeerd per /24-zone.
func (s *Store) RdnsOverview(tenantID int64) ([]RdnsEntry, error) {
	rows, err := s.db.Query(`
		SELECT sv.id, sv.vmid, COALESCE(sv.name,''), COALESCE(sv.pve_member,''),
		       COALESCE(NULLIF(sv.ip_address,''), split_part(COALESCE(sv.tags,''), ' ', 1)),
		       COALESCE(sv.rdns,''), COALESCE(sv.status,'')
		FROM servers sv
		WHERE sv.tenant_id=$1 AND (COALESCE(NULLIF(sv.ip_address,''), split_part(COALESCE(sv.tags,''), ' ', 1)) <> '')
		ORDER BY 5`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RdnsEntry{}
	for rows.Next() {
		var e RdnsEntry
		if err := rows.Scan(&e.ServerID, &e.VmID, &e.Name, &e.Node, &e.IP, &e.Rdns, &e.Status); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RdnsHistoryAdd: log een rDNS-wijziging (serverID 0 = vrije IP / subnetbreed).
func (s *Store) RdnsHistoryAdd(tenantID, serverID int64, ip, hostname, action string) {
	// 0 = geen server (vrij IP / subnet) → NULL i.p.v. FK-violatie
	if serverID == 0 {
		_, _ = s.dbExec(`INSERT INTO rdns_history (tenant_id, server_id, ip, hostname, action) VALUES ($1,NULL,$2,$3,$4)`,
			tenantID, ip, strings.ToLower(hostname), action)
		return
	}
	_, _ = s.dbExec(`INSERT INTO rdns_history (tenant_id, server_id, ip, hostname, action) VALUES ($1,$2,$3,$4,$5)`,
		tenantID, serverID, ip, strings.ToLower(hostname), action)
}

// RdnsIPIndex: ip → server-informatie (voor het koppelen van zone-rijen aan VM's).
func (s *Store) RdnsIPIndex(tenantID int64) (map[string]RdnsEntry, error) {
	rows, err := s.db.Query(`
		SELECT sv.id, sv.vmid, COALESCE(sv.name,''), COALESCE(sv.pve_member,''),
		       COALESCE(NULLIF(sv.ip_address,''), split_part(COALESCE(sv.tags,''), ' ', 1)),
		       '', COALESCE(sv.status,'')
		FROM servers sv
		WHERE sv.tenant_id=$1`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]RdnsEntry{}
	for rows.Next() {
		var e RdnsEntry
		if err := rows.Scan(&e.ServerID, &e.VmID, &e.Name, &e.Node, &e.IP, &e.Rdns, &e.Status); err != nil {
			return nil, err
		}
		if e.IP != "" && strings.Contains(e.IP, ".") || strings.Contains(e.IP, ":") {
			ip := strings.TrimSpace(e.IP)
			out[ip] = e
		}
	}
	return out, rows.Err()
}

// RdnsHistoryList: laatste N rDNS-mutaties van een tenant.
func (s *Store) RdnsHistoryList(tenantID int64, limit int) ([]map[string]any, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT h.ip, COALESCE(h.hostname,''), h.action, to_char(h.created_at,'DD-MM HH24:MI'),
		COALESCE(sv.name,''), sv.vmid
		FROM rdns_history h LEFT JOIN servers sv ON sv.id = h.server_id
		WHERE h.tenant_id=$1 ORDER BY h.created_at DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		ip, host, act, at, nm := "", "", "", "", ""
		var vmid int
		if err := rows.Scan(&ip, &host, &act, &at, &nm, &vmid); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"ip": ip, "hostname": host, "action": act, "at": at, "server": nm, "vmid": vmid})
	}
	return out, rows.Err()
}

// VmSamplePut: bewaar één metric-punt per server uit de PVE-live-status (door auto-sync aangeroepen; REPLACE op (tenant,server,minute)).
func (s *Store) VmSamplePut(tenantID, serverID int64, vmid int, cpuPct, memPct float64, rx, txBytes int64, status string) {
	// één punt per 5-min-blok: afgeronde timestamp als unieke sleutel
	_, _ = s.dbExec(`INSERT INTO server_metrics (tenant_id, server_id, vmid, cpu_pct, mem_pct, rx_bytes, tx_bytes, status, collected_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8, to_timestamp(floor(extract(epoch from now())/300)*300))
		ON CONFLICT (tenant_id, server_id, collected_at) DO UPDATE SET
		  cpu_pct=EXCLUDED.cpu_pct, mem_pct=EXCLUDED.mem_pct, rx_bytes=EXCLUDED.rx_bytes,
		  tx_bytes=EXCLUDED.tx_bytes, status=EXCLUDED.status`, tenantID, serverID, vmid, cpuPct, memPct, rx, txBytes, status)
}

// ServerIDsForNode: id+vmid van alle servers op een node (voor sample-mirror na sync).
func (s *Store) ServerIDsForNode(tenantID, nodeID int64) ([]struct {
	ID   int64
	VmID int
}, error) {
	rows, err := s.db.Query(`SELECT id, vmid FROM servers WHERE tenant_id=$1 AND node_id=$2`, tenantID, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []struct {
		ID   int64
		VmID int
	}
	for rows.Next() {
		var r struct {
			ID   int64
			VmID int
		}
		if err := rows.Scan(&r.ID, &r.VmID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RdnsSample: één 5-min-metapunt (uit de auto-sync) voor grafieken.
type RdnsSample struct {
	At        string  `json:"at"`
	CPUPct    float64 `json:"cpu_pct"`
	MemPct    float64 `json:"mem_pct"`
	RxB       float64 `json:"rx_b"`
	TxB       float64 `json:"tx_b"`
	RxBytes   float64 `json:"rx_bytes"`
	TxBytes   float64 `json:"tx_bytes"`
	Rx        float64 `json:"rx"`
	Tx        float64 `json:"tx"`
	Status    string  `json:"status"`
	UpdatedAt string  `json:"-"`
}

// RdnsSamplesGet: laatste N samples uit server_metrics (door de auto-sync gevuld).
func (s *Store) RdnsSamplesGet(tenantID, serverID int64, limit int) ([]RdnsSample, error) {
	if limit <= 0 || limit > 500 {
		limit = 144
	}
	rows, err := s.db.Query(`SELECT to_char(collected_at,'YYYY-MM-DD"T"HH24:MI:SSZ'),
		COALESCE(cpu_pct,0), COALESCE(mem_pct,0), COALESCE(rx_bytes,0), COALESCE(tx_bytes,0), COALESCE(status,'')
		FROM server_metrics WHERE server_id=$1 AND tenant_id=$2 ORDER BY collected_at DESC LIMIT $3`, serverID, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RdnsSample{}
	for rows.Next() {
		var m RdnsSample
		if err := rows.Scan(&m.At, &m.CPUPct, &m.MemPct, &m.RxBytes, &m.TxBytes, &m.Status); err != nil {
			return nil, err
		}
		m.Rx, m.Tx = m.RxBytes, m.TxBytes
		out = append(out, m)
	}
	return out, rows.Err()
}

// server action with ownership check
func (s *Store) ServerOfTenant(tenantID, serverID int64) (VmServer, error) {
	var sv VmServer
	var nodeID int64
	err := s.db.QueryRow(`SELECT id, node_id, COALESCE(pve_member,''), vmid, COALESCE(name,''), COALESCE(status,''), COALESCE(ip_address,''), COALESCE(tags,'') FROM servers WHERE id=$1 AND tenant_id=$2`, serverID, tenantID).
		Scan(&sv.ID, &nodeID, &sv.PveMember, &sv.VmID, &sv.Name, &sv.Status, &sv.IPAddress, &sv.Tags)
	sv.TenantID = tenantID
	sv.NodeID = nodeID
	return sv, err
}

// ServerSetRdns: rDNS-record voor een server (alleen binnen tenant).
func (s *Store) ServerSetRdns(tenantID, serverID int64, hostname string) error {
	res, err := s.db.Exec(`UPDATE servers SET rdns=$3 WHERE id=$1 AND tenant_id=$2`, serverID, tenantID, hostname)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("server niet gevonden")
	}
	return nil
}

func (s *Store) ServerSetStatus(tenantID, serverID int64, status string) error {
	_, err := s.db.Exec(`UPDATE servers SET status=$3, updated_at=now() WHERE id=$1 AND tenant_id=$2`, serverID, tenantID, status)
	return err
}

// ================= Licensing =================

func (s *Store) LicenseGet(tenantID int64) (Tenant, error) { return s.tenantLicenseImpl(tenantID) }

func (s *Store) TenantLicense(tenantID int64) (Tenant, error) {
	return s.tenantLicenseImpl(tenantID)
}

func (s *Store) tenantLicenseImpl(tenantID int64) (Tenant, error) {
	var t Tenant
	var paidUntil sql.NullTime
	err := s.db.QueryRow(`SELECT id, name, status, COALESCE(instance_key,''), nodes_limit, paid_until, price_per_node, currency FROM tenants WHERE id=$1`, tenantID).
		Scan(&t.ID, &t.Name, &t.Status, &t.InstanceKey, &t.NodesLimit, &paidUntil, &t.PricePerNode, &t.Currency)
	if paidUntil.Valid {
		t.PaidUntil = paidUntil.Time
	}
	return t, err
}

func (s *Store) LicenseHeartbeat(instanceKey, plan string, nodes int) (status string, nodesLimit int, err error) {
	err = s.db.QueryRow(`UPDATE tenants SET last_heartbeat=now(), nodes_limit=$2, plan=$3 WHERE instance_key=$1 RETURNING status, nodes_limit`,
		instanceKey, nodes, plan).Scan(&status, &nodesLimit)
	if errors.Is(err, sql.ErrNoRows) {
		return "unknown", 0, errors.New("onbekende installatie")
	}
	return
}

func (s *Store) InstanceKeyExists(key string) (bool, error) {
	var exists bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM tenants WHERE instance_key=$1)`, key).Scan(&exists)
	return exists, err
}

func (s *Store) TenantSetInstanceKey(tenantID int64, key string) error {
	_, err := s.db.Exec(`UPDATE tenants SET instance_key=$2, license_status='active', license_started_at=now() WHERE id=$1`, tenantID, key)
	return err
}

// ================= API keys =================

type APIKey struct {
	ID        int64      `json:"id"`
	TenantID  int64      `json:"tenant_id"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	Hash      string     `json:"-"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used"`
	Revoked   bool       `json:"revoked"`
}

func (s *Store) APIKeyCreate(tenantID int64, name string) (key string, rec APIKey, err error) {
	name = safeStr(name, 60)
	if name == "" {
		name = "api-key"
	}
	raw := "nlk_" + randToken(24)
	hash := hashHex(raw)
	prefix := raw[:10]
	var id int64
	err = s.db.QueryRow(`INSERT INTO api_keys (tenant_id, name, prefix, key_hash) VALUES ($1,$2,$3,$4) RETURNING id, created_at`,
		tenantID, name, prefix, hash).Scan(&id, &rec.CreatedAt)
	if err != nil {
		return "", rec, err
	}
	rec.ID, rec.TenantID, rec.Name, rec.Prefix, rec.Hash = id, tenantID, name, prefix, hash
	return raw, rec, nil
}

func (s *Store) APIKeyAuth(rawKey string) (int64, string, error) {
	if !strings.HasPrefix(rawKey, "nlk_") {
		return 0, "", errors.New("geen geldige key")
	}
	var tenantID int64
	var name string
	err := s.db.QueryRow(`SELECT tenant_id, name FROM api_keys WHERE key_hash=$1 AND revoked=false`, hashHex(rawKey)).Scan(&tenantID, &name)
	if err != nil {
		return 0, "", errors.New("geen geldige key")
	}
	_, err = s.db.Exec(`UPDATE api_keys SET last_used=now() WHERE key_hash=$1`, hashHex(rawKey))
	return tenantID, name, err
}

func (s *Store) APIKeyList(tenantID int64) ([]APIKey, error) {
	rows, err := s.db.Query(`SELECT id, name, prefix, created_at, last_used, revoked FROM api_keys WHERE tenant_id=$1 ORDER BY id DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedAt, &k.LastUsed, &k.Revoked); err != nil {
			return nil, err
		}
		k.TenantID = tenantID
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) APIKeyRevoke(tenantID, keyID int64) (bool, error) {
	res, err := s.db.Exec(`UPDATE api_keys SET revoked=true WHERE id=$1 AND tenant_id=$2`, keyID, tenantID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ================= Server assignment (to reseller customers) =================

func (s *Store) ServerAssign(tenantID, serverID, customerID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`UPDATE servers SET assigned_to=$3 WHERE id=$1 AND tenant_id=$2 RETURNING true`, serverID, tenantID, customerID).Scan(&ok)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

// ================= JSON marshal helpers =================

func marshalJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

var _ = marshalJSON

func (s *Store) TenantLinkLicense(tenantID int64, instanceKey, plan string, maxNodes int) error {
	_, err := s.db.Exec(`UPDATE tenants SET plan=$2,
		nodes_limit=CASE WHEN $3 > 0 THEN $3 ELSE 0 END,
		instance_key=$4, license_status='active', license_started_at=COALESCE(license_started_at, now()),
		paid_until=COALESCE(paid_until, now() + interval '30 days')
		WHERE id=$1`, tenantID, plan, maxNodes, instanceKey)
	return err
}

// TenantDescription leest de omschrijving van de tenant.
func (s *Store) TenantDescription(tenantID int64) (string, error) {
	var desc string
	err := s.db.QueryRow(`SELECT description FROM tenants WHERE id=$1`, tenantID).Scan(&desc)
	if err != nil {
		return "", err
	}
	return desc, nil
}

// TenantUpdateProfile werkt bedrijfsnaam + omschrijving bij.
func (s *Store) TenantUpdateProfile(tenantID int64, name, description string) error {
	_, err := s.db.Exec(`UPDATE tenants SET name=$2, description=$3 WHERE id=$1`, tenantID, name, description)
	return err
}

// ---------- dashboard ----------
type DashStats struct {
	Servers      int     `json:"servers"`
	Running      int     `json:"running"`
	Stopped      int     `json:"stopped"`
	Nodes        int     `json:"nodes"`
	NodesOnline  int     `json:"nodes_online"`
	Customers    int     `json:"customers"`
	Cores        int64   `json:"cores"`
	MemoryGB     float64 `json:"memory_gb"`
	DiskGB       int64   `json:"disk_gb"`
	TrafficInGB  float64 `json:"traffic_in_gb"`
	TrafficOutGB float64 `json:"traffic_out_gb"`
	TrafficSince string  `json:"traffic_since"`
}

func (s *Store) DashboardStats(tenantID int64) (DashStats, error) {
	var d DashStats
	var memMB int64
	err := s.db.QueryRow(`SELECT
		COALESCE(SUM(cores),0), COALESCE(SUM(memory_mb),0), COALESCE(SUM(disk_gb),0),
		COUNT(*) FILTER (WHERE status='running'), COUNT(*) FILTER (WHERE status='stopped'), COUNT(*)
		FROM servers WHERE tenant_id=$1`, tenantID).
		Scan(&d.Cores, &memMB, &d.DiskGB, &d.Running, &d.Stopped, &d.Servers)
	if err != nil {
		return d, err
	}
	d.MemoryGB = math.Round(float64(memMB)/1024*10) / 10
	_ = s.db.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER (WHERE status='online') FROM nodes WHERE tenant_id=$1`, tenantID).Scan(&d.Nodes, &d.NodesOnline)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM customers WHERE tenant_id=$1`, tenantID).Scan(&d.Customers)
	return d, nil
}

// ServersUpsertFromPVEMetrics: zelfde als ServersUpsertFromPVE, maar vult ook cores/memory_mb/disk_gb/ip_address.
func (s *Store) ServersUpsertFromPVEMetrics(tenantID, nodeID int64, vms []VmResource, now time.Time) (inserted, updated int, err error) {
	for _, vm := range vms {
		if vm.VMID == 0 {
			continue
		}
		// VM's die als cloud-build al in een andere tenant geregistreerd staan overslaan.
		var foreignCount int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM servers WHERE vmid=$1 AND node_id=$2 AND tenant_id<>$3 AND (cloud_account_id IS NOT NULL OR price_eur>0)`, vm.VMID, nodeID, tenantID).Scan(&foreignCount); err != nil {
			return inserted, updated, err
		}
		if foreignCount > 0 {
			continue
		}
		memMB := vm.MaxMem / (1024 * 1024)
		diskGB := vm.MaxDisk / (1024 * 1024 * 1024)
		var id int64
		var insertedOne bool
		err := s.db.QueryRow(`INSERT INTO servers (tenant_id, node_id, vmid, name, status, pve_member, cores, memory_mb, disk_gb, ip_address, tags, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'',$10,$11)
			ON CONFLICT (tenant_id, node_id, vmid) DO UPDATE SET name=EXCLUDED.name,
			  status=EXCLUDED.status, pve_member=EXCLUDED.pve_member, cores=EXCLUDED.cores,
			  memory_mb=EXCLUDED.memory_mb, disk_gb=EXCLUDED.disk_gb, tags=EXCLUDED.tags, updated_at=EXCLUDED.updated_at
			RETURNING id, (xmax = 0) AS inserted`,
			tenantID, nodeID, vm.VMID, vm.Name, vm.Status, vm.Node, vm.MaxCPU, memMB, diskGB, vm.Tags, now).
			Scan(&id, &insertedOne)
		if err != nil {
			return inserted, updated, err
		}
		if insertedOne {
			inserted++
		} else {
			updated++
		}
	}
	return inserted, updated, nil
}

// VpsMetricsSync spiegelt servers-metrics naar gekoppelde vps-rijen (klantportaal).
func (s *Store) VpsMetricsSync(tenantID, nodeID int64) error {
	_, err := s.dbExec(`UPDATE vps SET
		name = sv.name, os = vps.os, status = sv.status,
		cores = sv.cores, memory_mb = sv.memory_mb, disk_gb = sv.disk_gb, updated_at = now()
		FROM servers sv
		WHERE vps.tenant_id=$1 AND vps.server_id = sv.id AND sv.node_id=$2`, tenantID, nodeID)
	return err
}

// ServerMetricsTenant: alle servers incl. metrics voor kaart-weergave.
func (s *Store) ServerMetricsTenant(tenantID int64, limit int) ([]VmServer, error) {
	return s.ServerList(tenantID, limit)
}

// ---------- team-beheer ----------
type TeamUser struct {
	ID        int64  `json:"id"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	CreatedAt string `json:"created_at"`
	LastLogin string `json:"last_login"`
}

func (s *Store) UserListTenant(tenantID int64) ([]TeamUser, error) {
	rows, err := s.db.Query(`SELECT id, email, role,
		COALESCE(to_char(created_at,'DD-MM-YYYY'),''), COALESCE(to_char(last_login,'DD-MM HH24:MI'),'—')
		FROM users WHERE tenant_id=$1 ORDER BY (role='owner') DESC, id`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamUser{}
	for rows.Next() {
		var u TeamUser
		if err := rows.Scan(&u.ID, &u.Email, &u.Role, &u.CreatedAt, &u.LastLogin); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserCreateTenant voegt een teamlid toe (role owner|admin|viewer). Fout bij dubbele e-mail.
func (s *Store) UserCreateTenant(tenantID int64, email, password, role string) (int64, error) {
	if role != "owner" && role != "admin" && role != "viewer" {
		return 0, errors.New("ongeldige rol")
	}
	hash, err := hashPassword(password)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db.QueryRow(`INSERT INTO users (tenant_id, email, password_hash, role) VALUES ($1,$2,$3,$4) RETURNING id`,
		tenantID, email, hash, role).Scan(&id)
	return id, err
}

// ownerCount telt owners van een tenant.
func (s *Store) ownerCount(tenantID int64) int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE tenant_id=$1 AND role='owner'`, tenantID).Scan(&n)
	return n
}

// UserSetRole past de rol aan; de laatste owner kan niet gedegradeerd worden.
func (s *Store) UserSetRole(tenantID, userID int64, role string) error {
	if role != "owner" && role != "admin" && role != "viewer" {
		return errors.New("ongeldige rol")
	}
	var cur string
	if err := s.db.QueryRow(`SELECT role FROM users WHERE id=$1 AND tenant_id=$2`, userID, tenantID).Scan(&cur); err != nil {
		return errors.New("gebruiker niet gevonden")
	}
	if cur == "owner" && role != "owner" && s.ownerCount(tenantID) <= 1 {
		return errors.New("laatste eigenaar kan niet gedegradeerd worden")
	}
	_, err := s.dbExec(`UPDATE users SET role=$3 WHERE id=$1 AND tenant_id=$2`, userID, tenantID, role)
	if err == nil {
		_, _ = s.dbExec(`UPDATE sessions SET role=$3 WHERE user_id=$1 AND tenant_id=$2`, userID, tenantID, role)
	}
	return err
}

// UserDeleteTenant verwijdert een teamlid (self/laatste-owner-bescherming) en alle sessies.
func (s *Store) UserDeleteTenant(tenantID, userID int64) error {
	var role string
	if err := s.db.QueryRow(`SELECT role FROM users WHERE id=$1 AND tenant_id=$2`, userID, tenantID).Scan(&role); err != nil {
		return errors.New("gebruiker niet gevonden")
	}
	if role == "owner" && s.ownerCount(tenantID) <= 1 {
		return errors.New("laatste eigenaar kan niet verwijderd worden")
	}
	if _, err := s.dbExec(`DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
		return err
	}
	_, err := s.dbExec(`DELETE FROM users WHERE id=$1 AND tenant_id=$2`, userID, tenantID)
	return err
}

// UserSetPassword zet een nieuw wachtwoord voor een teamlid.
func (s *Store) UserSetPassword(tenantID, userID int64, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	n, err := s.dbExec(`UPDATE users SET password_hash=$3 WHERE id=$1 AND tenant_id=$2`, userID, tenantID, hash)
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("gebruiker niet gevonden")
	}
	_, _ = s.dbExec(`DELETE FROM sessions WHERE user_id=$1`, userID)
	return nil
}

// UserOfEmailAndTenant: exacte lookup voor dubbelchecks.
func (s *Store) UserOfEmailAndTenant(tenantID int64, email string) (TeamUser, error) {
	var u TeamUser
	err := s.db.QueryRow(`SELECT id, email, role, '', '' FROM users WHERE tenant_id=$1 AND lower(email)=lower($2)`, tenantID, email).
		Scan(&u.ID, &u.Email, &u.Role, &u.CreatedAt, &u.LastLogin)
	return u, err
}
