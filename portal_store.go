package main

// portal_store.go — klantportal data-laag: vps-koppeltabel, portal-customers,
// portal-sessies en de portal-auditlog. Alle queries zijn tenant-geïsoleerd
// (WHERE tenant_id = …) en wachtwoordhashes/secrets komen nooit in JSON.

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// vps koppelt een gesyncde server-row uit `servers` aan een portal-klant
// binnen de tenant (1-op-1 koppeltabel, eigen id voor de klantportal-flows).
type PortalVps struct {
	ID       int64  `json:"id"`
	TenantID int64  `json:"tenant_id"`
	NodeID   int64  `json:"node_id"`
	VmID     int    `json:"vmid"`
	Name     string `json:"name"`
	OS       string `json:"os"`
	Status   string `json:"status"`
	Cores    int    `json:"cores"`
	MemoryMB int    `json:"memory_mb"`
	DiskGB   int64  `json:"disk_gb"`
	IPv4     string `json:"ipv4"`
	// gekoppelde data (niet in de tabel zelf):
	ServerID   int64      `json:"server_id"`
	CustomerID int64      `json:"customer_id"`
	CreatedAt  *time.Time `json:"created_at,omitempty"`
}

// PortalCustomer is de portal-login-identiteit van een reseller-klant.
// password_hash mag via JSON "-" nooit een response verlaten.
type PortalCustomer struct {
	ID           int64      `json:"id"`
	TenantID     int64      `json:"tenant_id"`
	Email        string     `json:"email"`
	PasswordHash string     `json:"-"`
	Name         string     `json:"name"`
	Company      string     `json:"company"`
	Status       string     `json:"status"`
	ParentID     int64      `json:"parent_id"`
	ParentName   string     `json:"parent_name,omitempty"`
	CreatedAt    *time.Time `json:"created_at,omitempty"`
}

// vpsCols met prijs (servers.price_eur via JOIN) — vps-tabel heeft zelf geen prijs.
const vpsCols = `id, tenant_id, node_id, vmid, COALESCE(name,''), COALESCE(os,''), COALESCE(status,''), COALESCE(cores,0), COALESCE(memory_mb,0), COALESCE(disk_gb,0), COALESCE(ipv4,''), COALESCE(server_id,0), COALESCE(customer_id,0), created_at`

func scanPortalVps(row *sql.Row) (PortalVps, error) {
	var v PortalVps
	err := row.Scan(&v.ID, &v.TenantID, &v.NodeID, &v.VmID, &v.Name, &v.OS, &v.Status,
		&v.Cores, &v.MemoryMB, &v.DiskGB, &v.IPv4, &v.ServerID, &v.CustomerID, &v.CreatedAt)
	return v, err
}

// VpsList (tenant-scope) — vps-regels plus live veldinfo uit servers.
func (s *Store) VpsList(tenantID int64) ([]PortalVps, error) {
	rows, err := s.db.Query(`SELECT `+vpsCols+` FROM vps WHERE tenant_id=$1 ORDER BY id DESC LIMIT 500`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PortalVps{}
	for rows.Next() {
		var (
			v          PortalVps
			customerID sql.NullInt64
			createdAt  sql.NullTime
		)
		if err := rows.Scan(&v.ID, &v.TenantID, &v.NodeID, &v.VmID, &v.Name, &v.OS, &v.Status,
			&v.Cores, &v.MemoryMB, &v.DiskGB, &v.IPv4, &v.ServerID, &customerID, &createdAt); err != nil {
			return nil, err
		}
		if customerID.Valid {
			v.CustomerID = customerID.Int64
		}
		if createdAt.Valid {
			v.CreatedAt = &createdAt.Time
		}
		if v.Name == "" || v.Name == "-" {
			var svName, svStatus, svIP string
			var svCores, svMem int
			var svDisk int64
			if err := s.db.QueryRow(`SELECT COALESCE(name,''), COALESCE(status,''), COALESCE(ip_address,''), COALESCE(cores,0), COALESCE(memory_mb,0), COALESCE(disk_gb,0)
				FROM servers WHERE tenant_id=$1 AND id=$2`, tenantID, v.ServerID).
				Scan(&svName, &svStatus, &svIP, &svCores, &svMem, &svDisk); err == nil {
				name := safeStr(svName, 80)
				if name != "" && name != "-" {
					v.Name = name
				}
				v.Status, v.IPv4, v.Cores, v.MemoryMB, v.DiskGB = svStatus, svIP, svCores, svMem, svDisk
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// customer-scope variant (alleen gekoppelde vps'en).
func (s *Store) VpsListForCustomer(tenantID, customerID int64) ([]PortalVps, error) {
	rows, err := s.db.Query(`SELECT `+vpsCols+` FROM vps WHERE tenant_id=$1 AND customer_id=$2 ORDER BY id DESC LIMIT 500`, tenantID, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PortalVps{}
	for rows.Next() {
		var (
			v          PortalVps
			customerID sql.NullInt64
			createdAt  sql.NullTime
		)
		if err := rows.Scan(&v.ID, &v.TenantID, &v.NodeID, &v.VmID, &v.Name, &v.OS, &v.Status,
			&v.Cores, &v.MemoryMB, &v.DiskGB, &v.IPv4, &v.ServerID, &customerID, &createdAt); err != nil {
			return nil, err
		}
		if customerID.Valid {
			v.CustomerID = customerID.Int64
		}
		if createdAt.Valid {
			v.CreatedAt = &createdAt.Time
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VpsOfCustomer haalt één vps op die aan de klant is gekoppeld (tenant-isolatie in de query).
func (s *Store) VpsOfCustomer(tenantID, vpsID, customerID int64) (PortalVps, error) {
	var v PortalVps
	var customer sql.NullInt64
	var createdAt sql.NullTime
	row := s.db.QueryRow(`SELECT `+vpsCols+` FROM vps WHERE id=$1 AND tenant_id=$2 AND customer_id=$3`, vpsID, tenantID, customerID)
	if err := row.Scan(&v.ID, &v.TenantID, &v.NodeID, &v.VmID, &v.Name, &v.OS, &v.Status,
		&v.Cores, &v.MemoryMB, &v.DiskGB, &v.IPv4, &v.ServerID, &customer, &createdAt); err != nil {
		if err == sql.ErrNoRows {
			return v, errors.New("vps niet gevonden")
		}
		return v, err
	}
	if customer.Valid {
		v.CustomerID = customer.Int64
	}
	if createdAt.Valid {
		v.CreatedAt = &createdAt.Time
	}
	return v, nil
}

// VpsOfTenant haalt één vps op (tenant-scope, geen klant-eis; gebruikt bij assign).
func (s *Store) VpsOfTenant(tenantID, vpsID int64) (PortalVps, error) {
	var v PortalVps
	var customer sql.NullInt64
	var createdAt sql.NullTime
	row := s.db.QueryRow(`SELECT `+vpsCols+` FROM vps WHERE id=$1 AND tenant_id=$2`, vpsID, tenantID)
	if err := row.Scan(&v.ID, &v.TenantID, &v.NodeID, &v.VmID, &v.Name, &v.OS, &v.Status,
		&v.Cores, &v.MemoryMB, &v.DiskGB, &v.IPv4, &v.ServerID, &customer, &createdAt); err != nil {
		if err == sql.ErrNoRows {
			return v, errors.New("vps niet gevonden")
		}
		return v, err
	}
	if customer.Valid {
		v.CustomerID = customer.Int64
	}
	if createdAt.Valid {
		v.CreatedAt = &createdAt.Time
	}
	return v, nil
}

// VpsSetCustomer koppelt/ontkoppelt een vps aan een klant (0 = detach).
func (s *Store) VpsSetCustomer(tenantID, vpsID, customerID int64) (bool, error) {
	n, err := s.dbExec(`UPDATE vps SET customer_id=$3 WHERE tenant_id=$1 AND id=$2`, tenantID, vpsID, nullID(customerID))
	return n > 0, err
}

// VpsCreate registreert een bestaande servers-row als klant-vps (idempotent via server_id).
func (s *Store) VpsCreate(tenantID, serverID, nodeID int64, vmid int) (int64, error) {
	var id int64
	err := s.db.QueryRow(`INSERT INTO vps (tenant_id, node_id, vmid, server_id) VALUES ($1,$2,$3,$4)
		ON CONFLICT (tenant_id, server_id) DO UPDATE SET updated_at=now() RETURNING id`,
		tenantID, nodeID, vmid, serverID).Scan(&id)
	return id, err
}

// VpsDelete verwijdert een vps-row uit de klantportaal-tabel (server-row blijft).
func (s *Store) VpsDelete(tenantID, vpsID int64) (bool, error) {
	n, err := s.dbExec(`DELETE FROM vps WHERE tenant_id=$1 AND id=$2`, tenantID, vpsID)
	return n > 0, err
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// ---------- customers (portal-login-identiteit) ----------

// CustomerList (tenant-scope) — nu met parent-info.
func (s *Store) CustomerList(tenantID int64) ([]PortalCustomer, error) {
	rows, err := s.db.Query(`SELECT c.id, c.tenant_id, c.email, c.name, COALESCE(c.company,''), COALESCE(c.status,'active'), c.parent_id, COALESCE(p.name,''), c.created_at
		FROM customers c LEFT JOIN customers p ON p.id=c.parent_id
		WHERE c.tenant_id=$1 ORDER BY c.id DESC LIMIT 1000`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PortalCustomer{}
	for rows.Next() {
		var (
			c         PortalCustomer
			parentID  sql.NullInt64
			createdAt sql.NullTime
		)
		if err := rows.Scan(&c.ID, &c.TenantID, &c.Email, &c.Name, &c.Company, &c.Status, &parentID, &c.ParentName, &createdAt); err != nil {
			return nil, err
		}
		if parentID.Valid {
			c.ParentID = parentID.Int64
		}
		if createdAt.Valid {
			c.CreatedAt = &createdAt.Time
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SubCustomersOf: directe sub-klanten van een klant.
func (s *Store) SubCustomersOf(tenantID, parentID int64) ([]PortalCustomer, error) {
	rows, err := s.db.Query(`SELECT id, tenant_id, email, name, COALESCE(company,''), COALESCE(status,'active'), created_at
		FROM customers WHERE tenant_id=$1 AND parent_id=$2 ORDER BY id`, tenantID, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PortalCustomer{}
	for rows.Next() {
		var (
			c         PortalCustomer
			createdAt sql.NullTime
		)
		if err := rows.Scan(&c.ID, &c.TenantID, &c.Email, &c.Name, &c.Company, &c.Status, &createdAt); err != nil {
			return nil, err
		}
		if createdAt.Valid {
			c.CreatedAt = &createdAt.Time
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CustomerIsDescendantOf: is sub een (directe) sub-klant van parent?
// (1 niveau diep — sub-klanten van sub-klanten zijn niet toegestaan.)
func (s *Store) CustomerIsDescendantOf(tenantID, parent, sub int64) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM customers WHERE tenant_id=$1 AND id=$2 AND parent_id=$3`, tenantID, sub, parent).Scan(&n)
	return n > 0
}

// CustomerOfTenant haalt één klant op (tenant-scope).
func (s *Store) CustomerOfTenant(tenantID, customerID int64) (PortalCustomer, error) {
	var (
		c         PortalCustomer
		createdAt sql.NullTime
	)
	row := s.db.QueryRow(`SELECT c.id, c.tenant_id, c.email, c.name, COALESCE(c.company,''), COALESCE(c.status,'active'), COALESCE(c.parent_id,0), c.created_at
		FROM customers c WHERE c.id=$1 AND c.tenant_id=$2`, customerID, tenantID)
	if err := row.Scan(&c.ID, &c.TenantID, &c.Email, &c.Name, &c.Company, &c.Status, &c.ParentID, &createdAt); err != nil {
		if err == sql.ErrNoRows {
			return c, errors.New("klant niet gevonden")
		}
		return c, err
	}
	if createdAt.Valid {
		c.CreatedAt = &createdAt.Time
	}
	return c, nil
}

// CustomerByEmail binnen één tenant (portal-login); geen tenant-lookups aangezien
// de e-mail per tenant uniek is.
func (s *Store) CustomerByEmail(tenantID int64, email string) (PortalCustomer, string, error) {
	var (
		c         PortalCustomer
		hash      string
		createdAt sql.NullTime
	)
	row := s.db.QueryRow(`SELECT c.id, c.tenant_id, c.email, c.password_hash, c.name, COALESCE(c.company,''), COALESCE(c.status,'active'), COALESCE(c.parent_id,0), c.created_at
		FROM customers c WHERE c.tenant_id=$1 AND lower(c.email)=$2`, tenantID, strings.ToLower(strings.TrimSpace(email)))
	if err := row.Scan(&c.ID, &c.TenantID, &c.Email, &hash, &c.Name, &c.Company, &c.Status, &c.ParentID, &createdAt); err != nil {
		if err == sql.ErrNoRows {
			return c, "", errors.New("klant niet gevonden")
		}
		return c, "", err
	}
	if createdAt.Valid {
		c.CreatedAt = &createdAt.Time
	}
	return c, hash, nil
}

func (s *Store) CustomerCreate(tenantID int64, email, passwordHash, name, company, status string) (int64, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !validEmail(email) {
		return 0, errors.New("ongeldig e-mailadres")
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO customers (tenant_id, email, password_hash, name, company, status) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		tenantID, email, passwordHash, safeStr(name, 120), safeStr(company, 160), status).Scan(&id)
	return id, err
}

func (s *Store) CustomerUpdate(tenantID, customerID int64, name, company, status *string) (bool, error) {
	var sets []string
	var args []any
	if name != nil {
		sets = append(sets, "name=$"+itoa(len(args)+2))
	}
	if company != nil {
		sets = append(sets, "company=$"+itoa(len(args)+2))
	}
	if status != nil {
		sets = append(sets, "status=$"+itoa(len(args)+2))
	}
	if len(sets) == 0 {
		return true, nil
	}
	args = append(args, tenantID, customerID)
	for _, p := range []*string{name, company, status} {
		if p != nil {
			args = append(args, *p)
		}
	}
	q := `UPDATE customers SET ` + strings.Join(sets, ", ") + ` WHERE tenant_id=$1 AND id=$2`
	n, err := s.dbExec(q, args...)
	return n > 0, err
}

// CustomerSetPassword (owner-only via handler).
func (s *Store) CustomerSetPassword(tenantID, customerID int64, passwordHash string) (bool, error) {
	n, err := s.dbExec(`UPDATE customers SET password_hash=$3 WHERE tenant_id=$1 AND id=$2`, tenantID, customerID, passwordHash)
	return n > 0, err
}

func (s *Store) CustomerDelete(tenantID, customerID int64) (bool, error) {
	// vps-rows blijven (klanten worden ontkoppeld) via ON DELETE SET NULL
	n, err := s.dbExec(`DELETE FROM customers WHERE tenant_id=$1 AND id=$2`, tenantID, customerID)
	return n > 0, err
}

// ---------- portal-sessies (cookie bevat alleen een random token) ----------

const portalCookieName = "ivb_portal_session"

func (s *Store) PortalSessionCreate(tenantID, customerID int64, ttl time.Duration) (string, error) {
	token := randToken(32)
	_, err := s.dbExec(`INSERT INTO portal_sessions (token, tenant_id, customer_id, expires_at) VALUES ($1,$2,$3, now() + make_interval(secs => $4))`,
		token, tenantID, customerID, int(ttl.Seconds()))
	return token, err
}

// returns (tenantID, customerID, error)
func (s *Store) PortalSessionLookup(token string) (int64, int64, error) {
	var tenantID, customerID int64
	err := s.db.QueryRow(`SELECT tenant_id, customer_id FROM portal_sessions WHERE token=$1 AND expires_at > now()`, token).
		Scan(&tenantID, &customerID)
	if err == sql.ErrNoRows {
		return 0, 0, errors.New("sessie verlopen")
	}
	return tenantID, customerID, err
}

func (s *Store) PortalSessionDelete(token string) error {
	_, err := s.dbExec(`DELETE FROM portal_sessions WHERE token=$1`, token)
	return err
}

// ---------- portal-auditlog (actie, target, meta) ----------

type PortalAudit struct {
	ID        int64      `json:"id"`
	TenantID  int64      `json:"tenant_id"`
	Actor     string     `json:"actor"`
	Action    string     `json:"action"`
	Target    string     `json:"target"`
	Meta      string     `json:"meta"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// store.PortalAudit schrijft audit-rows (geen PVE/BMC-secrets in meta).
func (s *Store) PortalAudit(tenantID int64, actor, action, target, meta string) (int64, error) {
	var id int64
	err := s.db.QueryRow(`INSERT INTO portal_audit (tenant_id, actor, action, target, meta) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantID, safeStr(actor, 160), safeStr(action, 60), safeStr(target, 200), safeStr(meta, 500)).Scan(&id)
	return id, err
}

func (s *Store) PortalAuditList(tenantID int64, limit int) ([]PortalAudit, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id, tenant_id, actor, action, COALESCE(target,''), COALESCE(meta,''), created_at
		FROM portal_audit WHERE tenant_id=$1 ORDER BY id DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PortalAudit{}
	for rows.Next() {
		var (
			a         PortalAudit
			createdAt sql.NullTime
		)
		if err := rows.Scan(&a.ID, &a.TenantID, &a.Actor, &a.Action, &a.Target, &a.Meta, &createdAt); err != nil {
			return nil, err
		}
		if createdAt.Valid {
			a.CreatedAt = &createdAt.Time
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// herbruikbare helper voor portal-handlers
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
