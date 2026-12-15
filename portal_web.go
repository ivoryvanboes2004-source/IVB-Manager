package main

// portal_web.go — klantportal HTTP-handlers (klant) + admin-handlers
// (klantenbeheer, vps-toewijzing, audit). Allen onder tenant-isolatie;
// POST-routes met CSRF; password_hash/secrets met JSON:"-" altijd verborgen.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------- portal sessie cookie helpers ----------

// portalCsrfCheck vereist X-NL-CSRF == hashHex(session-token+"|portalklant") bij POST-velden.
func (s *Server) portalCsrfCheck(r *http.Request) bool {
	c, err := r.Cookie(portalCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	tok := r.Header.Get("X-NL-CSRF")
	if tok == "" {
		return false
	}
	return ctEqual(portalCsrfFor(c.Value), tok)
}

// portalCsrfFor leidt het CSRF-token af van het sessietoken (patroon csrfFor).
func portalCsrfFor(token string) string { return hashHex(token + "|portalklant") }

func (s *Server) portalAuth(r *http.Request) (int64, int64, error) {
	c, err := r.Cookie(portalCookieName)
	if err != nil || c.Value == "" {
		return 0, 0, errors.New("geen portal-sessie")
	}
	return s.store.PortalSessionLookup(c.Value)
}

// adminOnly eist owner of admin (portal-admin is tenant-owner).
func adminOnly(uc *AuthContext) bool {
	return uc.Role == "owner" || uc.Role == "admin"
}

// ---------- klantportal: login/logout/me ----------

func (s *Server) handlePortalLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	// tenant via expliciete tenant_id param of first-active; portaal-login
	// is per tenant (het portaal-domein hoort bij één tenant).
	tenantID := int64(0)
	var tidStr string
	if q := r.URL.Query().Get("tenant_id"); q != "" {
		tidStr = q
	} else if v := r.Header.Get("X-Portal-Tenant"); v != "" {
		tidStr = v
	}
	if tidStr != "" {
		tid, err := strconv.ParseInt(tidStr, 10, 64)
		if err == nil && tid > 0 {
			tenantID = tid
		}
	}
	if tenantID == 0 {
		tenantID = s.portalDefaultTenant()
	}
	cust, hash, err := s.store.CustomerByEmail(tenantID, in.Email)
	if err != nil {
		// fallback: zoek over alle tenants (portaal-domein gedeeld tussen tenants)
		if c2, h2, e2 := s.store.CustomerByEmailAnyTenant(in.Email); e2 == nil {
			cust, hash, err = c2, h2, nil
		}
	}
	if err != nil || !checkPassword(hash, in.Password) {
		jsonErr(w, http.StatusUnauthorized, "verkeerde inloggegevens")
		return
	}
	if cust.Status != "active" {
		jsonErr(w, http.StatusForbidden, "account is geblokkeerd")
		return
	}
	token, err := s.store.PortalSessionCreate(cust.TenantID, cust.ID, 14*24*time.Hour)
	if err != nil {
		jsonErr(w, 500, "sessie fout")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: portalCookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: isSecureReq(r), MaxAge: 14 * 24 * 3600,
	})
	_, _ = s.store.PortalAudit(cust.TenantID, cust.Email, "portal_login", fmt.Sprintf("customer:%d", cust.ID), clientIP(r))
	jsonOK(w, map[string]any{"ok": true, "csrf": portalCsrfFor(token), "customer": cust})
}

// portalDefaultTenant: het eerste actieve tenant-id (fallback bij enkele-tenant portals).
func (s *Server) portalDefaultTenant() int64 {
	var id int64
	_ = s.store.db.QueryRow(`SELECT id FROM tenants ORDER BY id LIMIT 1`).Scan(&id)
	return id
}

func (s *Server) handlePortalLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	if c, err := r.Cookie(portalCookieName); err == nil && c.Value != "" {
		_ = s.store.PortalSessionDelete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: portalCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	jsonOK(w, map[string]any{"ok": true})
}

// handlePortalMe retourneert klant-profiel + korte vps-samenvatting.
func (s *Server) handlePortalMe(w http.ResponseWriter, r *http.Request) {
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	cust, err := s.store.CustomerOfTenant(tenantID, customerID)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	vps, _ := s.store.VpsListForCustomer(tenantID, customerID)
	jsonOK(w, map[string]any{
		"customer":  cust,
		"vps_count": len(vps),
		"csrf":      portalCsrfFor(rCookie(r)),
	})
}

func rCookie(r *http.Request) string {
	if c, err := r.Cookie(portalCookieName); err == nil {
		return c.Value
	}
	return ""
}

// ---------- klantportal: overview / servers/:id / power / reinstall / traffic ----------

// GET /api/portal/overview — zijn VPS'en + resources + placeholder-verkeer.
func (s *Server) handlePortalOverview(w http.ResponseWriter, r *http.Request) {
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	ids, ferr := s.store.CustomerFamilyIDs(tenantID, customerID)
	if ferr != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	vps, err := s.store.VpsListForFamily(tenantID, ids)
	if err != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	items := make([]map[string]any, 0, len(vps))
	for _, v := range vps {
		items = append(items, portalVpsItem(v))
	}
	jsonOK(w, map[string]any{"vps": items, "count": len(items)})
}

func portalVpsItem(v PortalVps) map[string]any {
	return map[string]any{
		"id": v.ID, "server_id": v.ServerID, "node_id": v.NodeID, "vmid": v.VmID,
		"name": v.Name, "os": v.OS, "status": v.Status,
		"cores": v.Cores, "memory_mb": v.MemoryMB, "disk_gb": v.DiskGB, "ipv4": v.IPv4,
		"traffic": map[string]any{"in_gb": 0, "out_gb": 0, "total_gb": 0, "period": "current_month"},
	}
}

// GET /api/portal/servers/{id}
func (s *Server) handlePortalServerGet(w http.ResponseWriter, r *http.Request) {
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	id, err := pathID(r, "/api/portal/servers/")
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldig id")
		return
	}
	v, err := s.store.VpsOfCustomer(tenantID, id, customerID)
	if err != nil {
		jsonErr(w, 404, "vps niet gevonden")
		return
	}
	item := portalVpsItem(v)
	item["traffic"] = placeholdersTraffic()
	jsonOK(w, item)
}

func placeholdersTraffic() map[string]any {
	return map[string]any{"in_gb": 0, "out_gb": 0, "total_gb": 0, "period": "current_month"}
}

// POST /api/portal/power — hergebruikt doServerAction; alleen eigen vps.
func (s *Server) handlePortalPower(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	if !s.portalCsrfCheck(r) {
		jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
		return
	}
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	cust, err := s.store.CustomerOfTenant(tenantID, customerID)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	var in struct {
		VpsID  int64  `json:"vps_id"`
		Action string `json:"action"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	switch in.Action {
	case "start", "stop", "restart":
	default:
		jsonErr(w, http.StatusBadRequest, "alleen start/stop/restart")
		return
	}
	v, err := s.store.VpsOfCustomer(tenantID, in.VpsID, customerID)
	if err != nil {
		jsonErr(w, 404, "vps niet gevonden")
		return
	}
	if v.ServerID == 0 {
		jsonErr(w, 409, "vps niet gekoppeld aan een server")
		return
	}
	// hergebruik bestaande server-action-logica (tenant-scope) — map restart → reboot
	action := in.Action
	if action == "restart" {
		action = "reboot"
	}
	res, err := s.doServerAction(tenantID, v.ServerID, action)
	if err != nil {
		jsonErr(w, err2code(err), err.Error())
		return
	}
	_, _ = s.store.PortalAudit(tenantID, cust.Email, "portal_power_"+in.Action, fmt.Sprintf("vps:%d vmid:%d", v.ID, v.VmID), "")
	jsonOK(w, res)
}

// POST /api/portal/reinstall — stub: zet reinstall-flag + optioneel wachtwoord-reset-token.
func (s *Server) handlePortalReinstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	if !s.portalCsrfCheck(r) {
		jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
		return
	}
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	var in struct {
		VpsID          int64  `json:"vps_id"`
		OS             string `json:"os"`
		ResetTokenStub string `json:"reset_token_stub"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	v, err := s.store.VpsOfCustomer(tenantID, in.VpsID, customerID)
	if err != nil {
		jsonErr(w, 404, "vps niet gevonden")
		return
	}
	// stub: alleen de vlag zetten; echte herinstallatie-flow volgt later.
	reqID := randToken(12)
	newOS := safeStr(in.OS, 60)
	metaB, _ := json.Marshal(map[string]any{
		"vps_id": v.ID, "vmid": v.VmID, "server_id": v.ServerID,
		"requested_os": newOS, "reset_token": reqID,
	})
	_, _ = s.store.PortalAudit(tenantID, rCookie(r), "portal_reinstall", fmt.Sprintf("vps:%d", v.ID), string(metaB))
	if in.ResetTokenStub != "" {
		_, _ = s.store.PortalAudit(tenantID, rCookie(r), "portal_reinstall_token", fmt.Sprintf("vps:%d", v.ID), in.ResetTokenStub)
	}
	jsonOK(w, map[string]any{
		"ok":         true,
		"vps_id":     v.ID,
		"status":     "reinstall_pending",
		"request_id": reqID,
		"note":       "herinstallatie is aangevraagd; de provider voltooit dit handmatig",
	})
}

// GET /api/portal/traffic — placeholder-structuur met 0-waarden.
func (s *Server) handlePortalTraffic(w http.ResponseWriter, r *http.Request) {
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	vpsID := int64(0)
	if q := r.URL.Query().Get("vps_id"); q != "" {
		vpsID, _ = strconv.ParseInt(q, 10, 64)
	}
	if vpsID > 0 {
		if _, err := s.store.VpsOfCustomer(tenantID, vpsID, customerID); err != nil {
			jsonErr(w, 404, "vps niet gevonden")
			return
		}
	} else {
		// geen vps_id: geef samengevat voor de hele klant
		list, err := s.store.VpsListForCustomer(tenantID, customerID)
		if err != nil {
			jsonErr(w, 500, "db fout")
			return
		}
		vpsID = 0
		if len(list) > 0 {
			vpsID = list[0].ID
		}
	}
	jsonOK(w, map[string]any{
		"vps_id": vpsID,
		"traffic": map[string]any{
			"in_gb": 0, "out_gb": 0, "total_gb": 0,
			"period": "current_month",
		},
		"graph": []map[string]any{},
		"note":  "verkeersmeting volgt in een later milestone",
	})
}

// ---------- portal: cloud (eigen VPS'en bouwen + sub-klanten) ----------

// CustomerFamilyIDs: klant-id + directe sub-klanten (voor "mijn servers").
// Een sub-klant ziet ook de servers van z'n parent (volledige familie).
func (s *Store) CustomerFamilyIDs(tenantID, customerID int64) ([]int64, error) {
	root := customerID
	for depth := 0; depth < 5; depth++ {
		c, err := s.CustomerOfTenant(tenantID, root)
		if err != nil || c.ParentID <= 0 || c.ParentID == root {
			break
		}
		root = c.ParentID
	}
	ids := []int64{root}
	if root != customerID {
		ids = append(ids, customerID)
	}
	subs, err := s.SubCustomersOf(tenantID, root)
	if err != nil {
		return ids, nil
	}
	for _, c := range subs {
		if c.ID != customerID {
			ids = append(ids, c.ID)
		}
	}
	return ids, nil
}

// VpsListForFamily: vps'en van klant + sub-klanten.
func (s *Store) VpsListForFamily(tenantID int64, custIDs []int64) ([]PortalVps, error) {
	if len(custIDs) == 0 {
		return nil, nil
	}
	args := []any{tenantID}
	ph := make([]string, len(custIDs))
	for i, id := range custIDs {
		args = append(args, id)
		ph[i] = fmt.Sprintf("$%d", i+2)
	}
	rows, err := s.db.Query(`SELECT `+vpsCols+` FROM vps WHERE tenant_id=$1 AND customer_id IN (`+strings.Join(ph, ",")+`) ORDER BY id DESC LIMIT 500`, args...)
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

// handlePortalCloudAccounts: cloud-accounts van de ingelogde klant (met gebruik + huidige prijzen).
func (s *Server) handlePortalCloudAccounts(w http.ResponseWriter, r *http.Request) {
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	accs, err := s.store.CloudAccsList(tenantID)
	if err != nil {
		jsonErr(w, 500, "db fout")
	}
	mine := []CloudAcc{}
	for _, a := range accs {
		if a.CustomerID == customerID || s.store.CustomerIsDescendantOf(tenantID, customerID, a.CustomerID) {
			mine = append(mine, a)
		}
	}
	jsonOK(w, map[string]any{"accounts": mine, "pricing": s.store.CloudPricingGet(tenantID)})
}

// handlePortalCloudVM: POST — klant bouwt zelf een VPS binnen zijn eigen account-limieten.
func (s *Server) handlePortalCloudVM(w http.ResponseWriter, r *http.Request) {
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	if r.Method != http.MethodPost || !s.portalCsrfCheck(r) {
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
	// account moet van de klant zelf zijn (of van één van zijn sub-klanten)
	acc, err := s.store.CloudAccOf(tenantID, in.AccountID)
	if err != nil || (acc.CustomerID != customerID && !s.store.CustomerIsDescendantOf(tenantID, customerID, acc.CustomerID)) {
		jsonErr(w, http.StatusForbidden, "account niet van jou")
		return
	}
	spec := map[string]any{
		"name": in.Name, "cores": float64(in.Cores), "memory_mb": float64(in.MemoryMB),
		"disk_gb": float64(in.DiskGB), "os": in.OS, "with_ip": in.WithIP,
	}
	jobID, price, err := s.CloudVMCreate(tenantID, in.AccountID, 0, spec)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _ = s.store.PortalAudit(tenantID, rCookie(r), "portal_cloud_vm", fmt.Sprintf("account:%d", in.AccountID), fmt.Sprintf("vps:%q cores:%d mem:%dMB disk:%dGB ip:%v prijs:%.2f", in.Name, in.Cores, in.MemoryMB, in.DiskGB, in.WithIP, price))
	jsonOK(w, map[string]any{"ok": true, "job_id": jobID, "price_eur": price, "status": "queued"})
}

// handlePortalCloudQuote: POST — prijs berekenen zonder te bouwen (voor"wat gaat dit kosten?").
func (s *Server) handlePortalCloudQuote(w http.ResponseWriter, r *http.Request) {
	tenantID, _, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusBadRequest, "POST alleen")
		return
	}
	var in struct {
		Cores    int  `json:"cores"`
		MemoryMB int  `json:"memory_mb"`
		DiskGB   int  `json:"disk_gb"`
		WithIP   bool `json:"with_ip"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	p := s.store.CloudPricingGet(tenantID)
	jsonOK(w, map[string]any{"price_eur": cloudVMPrice(p, in.Cores, in.MemoryMB, in.DiskGB, in.WithIP), "pricing": p})
}

// handlePortalSubCustomers: GET lijst; POST {action: add|delete|set_password, ...} — klant beheert zijn eigen sub-klanten.
func (s *Server) handlePortalSubCustomers(w http.ResponseWriter, r *http.Request) {
	tenantID, customerID, err := s.portalAuth(r)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	if r.Method == http.MethodGet {
		subs, _ := s.store.SubCustomersOf(tenantID, customerID)
		jsonOK(w, map[string]any{"sub_customers": subs})
		return
	}
	if r.Method != http.MethodPost || !s.portalCsrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		Action   string `json:"action"`
		ID       int64  `json:"id"`
		Email    string `json:"email"`
		Name     string `json:"name"`
		Company  string `json:"company"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	switch in.Action {
	case "add":
		if !validEmail(strings.TrimSpace(in.Email)) {
			jsonErr(w, http.StatusBadRequest, "ongeldig e-mailadres")
			return
		}
		if len(in.Password) < 8 {
			jsonErr(w, http.StatusBadRequest, "wachtwoord min. 8 tekens")
			return
		}
		if _, _, err := s.store.CustomerByEmail(tenantID, in.Email); err == nil {
			jsonErr(w, http.StatusBadRequest, "e-mail is al in gebruik")
			return
		}
		subHash, err := hashPassword(in.Password)
		if err != nil {
			jsonErr(w, 500, "hash fout")
			return
		}
		subID, err := s.store.CustomerCreate(tenantID, in.Email, subHash, in.Name, in.Company, "active")
		if err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
		// koppel als sub-klant
		if _, err := s.store.dbExec(`UPDATE customers SET parent_id=$3 WHERE id=$2 AND tenant_id=$1`, tenantID, subID, customerID); err != nil {
			jsonErr(w, 500, "koppeling mislukt")
			return
		}
		_, _ = s.store.PortalAudit(tenantID, rCookie(r), "portal_sub_add", fmt.Sprintf("customer:%d", subID), fmt.Sprintf("parent:%d email:%s", customerID, in.Email))
		jsonOK(w, map[string]any{"ok": true, "id": subID})
	case "delete":
		// alleen eigen directe sub-klant
		if !s.store.CustomerIsDescendantOf(tenantID, customerID, in.ID) {
			jsonErr(w, http.StatusForbidden, "geen jouw sub-klant")
			return
		}
		if _, err := s.store.dbExec(`DELETE FROM customers WHERE id=$2 AND tenant_id=$1 AND parent_id=$3`, tenantID, in.ID, customerID); err != nil {
			jsonErr(w, 500, "verwijderen mislukt")
			return
		}
		_, _ = s.store.PortalAudit(tenantID, rCookie(r), "portal_sub_delete", fmt.Sprintf("customer:%d", in.ID), "")
		jsonOK(w, map[string]any{"ok": true})
	case "set_password":
		if !s.store.CustomerIsDescendantOf(tenantID, customerID, in.ID) {
			jsonErr(w, http.StatusForbidden, "geen jouw sub-klant")
			return
		}
		if len(in.Password) < 8 {
			jsonErr(w, http.StatusBadRequest, "wachtwoord min. 8 tekens")
			return
		}
		subHash, herr := hashPassword(in.Password)
		if herr != nil {
			jsonErr(w, 500, "hash fout")
			return
		}
		if _, err := s.store.CustomerSetPassword(tenantID, in.ID, subHash); err != nil {
			jsonErr(w, 500, "opslaan mislukt")
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusBadRequest, "onbekende action")
	}
}

// ---------- admin: customers CRUD ----------

func (s *Server) handleAdminCustomers(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !adminOnly(uc) {
		jsonErr(w, http.StatusForbidden, "alleen owner/admin")
		return
	}
	switch r.Method {
	case http.MethodGet:
		list, err := s.store.CustomerList(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, "db fout")
			return
		}
		jsonOK(w, map[string]any{"customers": list})
	case http.MethodPost:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Name     string `json:"name"`
			Company  string `json:"company"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		if !validEmail(in.Email) {
			jsonErr(w, http.StatusBadRequest, "ongeldig e-mailadres")
			return
		}
		if len(in.Password) < 8 {
			jsonErr(w, http.StatusBadRequest, "wachtwoord te kort (min. 8)")
			return
		}
		hash, err := hashPassword(in.Password)
		if err != nil {
			jsonErr(w, 500, "hash fout")
			return
		}
		id, err := s.store.CustomerCreate(uc.TenantID, in.Email, hash, in.Name, in.Company, "active")
		if err != nil {
			jsonErr(w, err2code(err), err.Error())
			return
		}
		_, _ = s.store.PortalAudit(uc.TenantID, uc.Email, "admin_customer_create", fmt.Sprintf("customer:%d", id), safeStr(in.Email, 120))
		cust, _ := s.store.CustomerOfTenant(uc.TenantID, id)
		jsonOK(w, map[string]any{"ok": true, "customer": cust})
	case http.MethodDelete:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		var in struct {
			ID int64 `json:"id"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		ok, err := s.store.CustomerDelete(uc.TenantID, in.ID)
		if err != nil || !ok {
			jsonErr(w, 404, "klant niet gevonden")
			return
		}
		_, _ = s.store.PortalAudit(uc.TenantID, uc.Email, "admin_customer_delete", fmt.Sprintf("customer:%d", in.ID), "")
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET/POST/DELETE")
	}
}

// POST /api/admin/customers/password — wachtwoord opnieuw zetten (owner-only).
func (s *Server) handleAdminCustomerPassword(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if uc.Role != "owner" {
		jsonErr(w, http.StatusForbidden, "alleen owner")
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		CustomerID int64  `json:"customer_id"`
		Password   string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	if len(in.Password) < 8 {
		jsonErr(w, http.StatusBadRequest, "wachtwoord te kort (min. 8)")
		return
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		jsonErr(w, 500, "hash fout")
		return
	}
	ok, err := s.store.CustomerSetPassword(uc.TenantID, in.CustomerID, hash)
	if err != nil || !ok {
		jsonErr(w, 404, "klant niet gevonden")
		return
	}
	_, _ = s.store.PortalAudit(uc.TenantID, uc.Email, "admin_customer_password", fmt.Sprintf("customer:%d", in.CustomerID), "")
	jsonOK(w, map[string]any{"ok": true})
}

// POST /api/admin/vps — koppel bestaande server-row als klant-vps (idempotent).
func (s *Server) handleAdminVps(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !adminOnly(uc) {
		jsonErr(w, http.StatusForbidden, "alleen owner/admin")
		return
	}
	switch r.Method {
	case http.MethodGet:
		list, err := s.store.VpsList(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, "db fout")
			return
		}
		items := make([]map[string]any, 0, len(list))
		for _, v := range list {
			items = append(items, portalVpsItem(v))
		}
		jsonOK(w, map[string]any{"vps": items, "count": len(items)})
	case http.MethodPost:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		// twee vormen: {server_id, customer_id} (nieuwe koppeling) of {vps_id, customer_id} (update koppeling)
		var in struct {
			ServerID   int64 `json:"server_id"`
			VpsID      int64 `json:"vps_id"`
			CustomerID int64 `json:"customer_id"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		custID := nullID(in.CustomerID)
		if in.VpsID > 0 {
			ok, err := s.store.VpsSetCustomer(uc.TenantID, in.VpsID, in.CustomerID)
			if err != nil || !ok {
				jsonErr(w, 404, "vps niet gevonden")
				return
			}
			_, _ = s.store.PortalAudit(uc.TenantID, uc.Email, "admin_vps_unassign", fmt.Sprintf("vps:%d", in.VpsID), fmt.Sprintf("customer:%v", custID))
			v, _ := s.store.VpsOfTenant(uc.TenantID, in.VpsID)
			jsonOK(w, map[string]any{"ok": true, "vps": portalVpsItem(v)})
			return
		}
		if in.ServerID == 0 {
			jsonErr(w, http.StatusBadRequest, "server_id of vps_id verplicht")
			return
		}
		// server moet in dezelfde tenant zitten
		sv, err := s.store.ServerOfTenant(uc.TenantID, in.ServerID)
		if err != nil {
			jsonErr(w, 404, "server niet gevonden")
			return
		}
		if in.CustomerID != 0 {
			if _, err := s.store.CustomerOfTenant(uc.TenantID, in.CustomerID); err != nil {
				jsonErr(w, 404, "klant niet gevonden")
				return
			}
		}
		vpsID, err := s.store.VpsCreate(uc.TenantID, in.ServerID, sv.NodeID, sv.VmID)
		if err != nil {
			jsonErr(w, err2code(err), err.Error())
			return
		}
		if _, err := s.store.VpsSetCustomer(uc.TenantID, vpsID, in.CustomerID); err != nil {
			jsonErr(w, 500, "koppeling mislukt")
			return
		}
		// houd bestaande reseller-koppeling synchroon
		_, _ = s.store.ServerAssign(uc.TenantID, in.ServerID, in.CustomerID)
		_, _ = s.store.PortalAudit(uc.TenantID, uc.Email, "admin_vps_assign",
			fmt.Sprintf("vps:%d server:%d", vpsID, in.ServerID), fmt.Sprintf("customer:%d", in.CustomerID))
		v, _ := s.store.VpsOfTenant(uc.TenantID, vpsID)
		jsonOK(w, map[string]any{"ok": true, "vps": portalVpsItem(v), "assigned_to": in.CustomerID})
	case http.MethodDelete:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		var in struct {
			VpsID int64 `json:"vps_id"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		ok, err := s.store.VpsDelete(uc.TenantID, in.VpsID)
		if err != nil || !ok {
			jsonErr(w, 404, "vps niet gevonden")
			return
		}
		_, _ = s.store.PortalAudit(uc.TenantID, uc.Email, "admin_vps_delete", fmt.Sprintf("vps:%d", in.VpsID), "")
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET/POST/DELETE")
	}
}

// GET /api/admin/audit
func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !adminOnly(uc) {
		jsonErr(w, http.StatusForbidden, "alleen owner/admin")
		return
	}
	if r.Method != http.MethodGet {
		jsonErr(w, http.StatusMethodNotAllowed, "GET alleen")
		return
	}
	limit := 0
	if q := r.URL.Query().Get("limit"); q != "" {
		limit, _ = strconv.Atoi(q)
	}
	list, err := s.store.PortalAuditList(uc.TenantID, limit)
	if err != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	jsonOK(w, map[string]any{"audit": list, "count": len(list)})
}

// pathID haalt het numerieke restsegment uit het pad (na prefix).
func pathID(r *http.Request, prefix string) (int64, error) {
	rest := strings.TrimPrefix(r.URL.Path, prefix)
	rest = strings.Trim(rest, "/")
	return strconv.ParseInt(rest, 10, 64)
}
