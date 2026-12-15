package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/dist/*
var webFS embed.FS

var httpCli = &http.Client{Timeout: 30 * time.Second}

type Server struct {
	store      *Store
	mux        *http.ServeMux
	httpServer *http.Server
	licURL     string

	mu         sync.RWMutex
	publicHost string
}

// dbExec helper on store (small passthrough so other files don't need the sql import)
func (s *Store) dbExec(q string, args ...any) (int64, error) {
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) syncTenantID() int64 { return s.lastTenant }

// lastTenant tracks the tenant being synced (single-tenant CLI + tests; set per request)
var lastTenant int64

func (s *Server) syncTenantID() int64 { return lastTenant }

func NewServer(store *Store, publicHost, licURL string) *Server {
	s := &Server{store: store, mux: http.NewServeMux(), licURL: licURL}
	if publicHost != "" {
		s.publicHost = publicHost
	}
	s.routes()
	return s
}

// startAutoSync: achtergrondticket dat elke 5 min alle Proxmox-nodes synced
// (tags → IP's, status-refresh, vps-spiegeling). Uit te zetten met NODELANE_AUTOSYNC=0.
// Draait één eerste pass vlak na opstarten en gebruikt expliciete tenant-ids:
// de ticker heeft geen request-context (lastTenant=0 → "node niet gevonden").
func (s *Server) startAutoSync() {
	if os.Getenv("NODELANE_AUTOSYNC") == "0" {
		return
	}
	syncAll := func() {
		log.Printf("[autosync] pass start")
		nodes, err := s.store.AllProxmoxNodes()
		if err != nil {
			log.Printf("[autosync] AllProxmoxNodes: %v", err)
			return
		}
		log.Printf("[autosync] %d nodes", len(nodes))
		for _, n := range nodes {
			res, err := s.NodeSync(n.TenantID, n.ID)
			if err != nil {
				log.Printf("[autosync] node %d (tenant %d): %v", n.ID, n.TenantID, err)
			} else {
				log.Printf("[autosync] node %d (tenant %d): %+v", n.ID, n.TenantID, res)
			}
		}
		log.Printf("[autosync] pass done")
	}
	go syncAll()
	s.RunVpsWorker()
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for range t.C {
			syncAll()
		}
	}()
}

// AllProxmoxNodes: alle proxmox-nodes over alle tenants (voor de auto-sync-loop).
func (s *Store) AllProxmoxNodes() ([]Node, error) {
	rows, err := s.db.Query(`SELECT id, tenant_id, name, host, status, COALESCE(core_count,0), node_type, COALESCE(pve_version,''), last_sync, COALESCE(parent_server,'') FROM nodes WHERE node_type='proxmox' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.TenantID, &n.Name, &n.Host, &n.Status, &n.CoreCount, &n.NodeType, &n.PveVersion, &n.LastSync, &n.ParentServer); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Server) routes() {
	// health + version
	s.mux.HandleFunc("/api/health", s.handleHealth)

	// auth
	s.mux.HandleFunc("/api/auth/login", s.handleLogin)
	s.mux.HandleFunc("/api/auth/register", s.handleRegister)
	s.mux.HandleFunc("/api/auth/logout", s.handleLogout)
	s.mux.HandleFunc("/api/auth/me", s.handleMe)

	// nodes (proxmox + bmc)
	s.mux.HandleFunc("/api/nodes", s.handleNodes)
	s.mux.HandleFunc("/api/nodes/sync", s.handleNodeSync)
	s.mux.HandleFunc("/api/bmc/action", s.handleBMCAction)

	// servers
	s.mux.HandleFunc("/api/servers", s.handleServers)
	s.mux.HandleFunc("/api/dashboard", s.handleDashboard)
	s.mux.HandleFunc("/api/team", s.handleTeam)
	s.mux.HandleFunc("/api/team/", s.handleTeamItem)
	s.mux.HandleFunc("/api/servers/action", s.handleServerAction)
	s.mux.HandleFunc("/api/servers/rdns", s.handleServerRdns)

	// rdns-pagina (subnet-overzicht)
	s.mux.HandleFunc("/api/rdns/overview", s.handleRdnsOverview)
	s.mux.HandleFunc("/api/rdns/set", s.handleRdnsSet)
	s.mux.HandleFunc("/api/rdns/zone", s.handleRdnsZone)
	s.mux.HandleFunc("/api/rdns/history", s.handleRdnsHistory)
	s.mux.HandleFunc("/api/ipam", s.handleIPAM)
	s.mux.HandleFunc("/api/ipam/pool", s.handleIPAMPool)
	s.mux.HandleFunc("/api/ipam/addr", s.handleIPAMAddr)
	s.mux.HandleFunc("/api/vps/jobs", s.handleVpsJobs)
	s.mux.HandleFunc("/api/vps/plans", s.handleVpsPlans)
	s.mux.HandleFunc("/api/cloud/accounts", s.handleCloudAccounts)
	s.mux.HandleFunc("/api/cloud/vm", s.handleCloudVM)
	s.mux.HandleFunc("/api/vps/job", s.handleVpsJob)
	s.mux.HandleFunc("/api/paymenter/webhook", s.handlePaymenterWebhook)
	s.mux.HandleFunc("/api/paymenter/payments", s.handlePaymenterList)
	s.mux.HandleFunc("/api/servers/live", s.handleServerLive)
	s.mux.HandleFunc("/api/servers/samples", s.handleServerSamples)

	// license client
	s.mux.HandleFunc("/api/license/status", s.handleLicenseStatus)

	// klantportal (customer portal)
	s.mux.HandleFunc("/api/portal/login", s.handlePortalLogin)
	s.mux.HandleFunc("/api/portal/logout", s.handlePortalLogout)
	s.mux.HandleFunc("/api/portal/me", s.handlePortalMe)
	s.mux.HandleFunc("/api/portal/overview", s.handlePortalOverview)
	s.mux.HandleFunc("/api/portal/power", s.handlePortalPower)
	s.mux.HandleFunc("/api/portal/reinstall", s.handlePortalReinstall)
	s.mux.HandleFunc("/api/portal/traffic", s.handlePortalTraffic)
	s.mux.HandleFunc("/api/portal/cloud/accounts", s.handlePortalCloudAccounts)
	s.mux.HandleFunc("/api/portal/cloud/vm", s.handlePortalCloudVM)
	s.mux.HandleFunc("/api/portal/cloud/quote", s.handlePortalCloudQuote)
	s.mux.HandleFunc("/api/portal/subcustomers", s.handlePortalSubCustomers)
	s.mux.HandleFunc("/api/cloud/pricing", s.handleCloudPricing)
	s.mux.HandleFunc("/api/portal/servers/", s.handlePortalServerGet)

	// portal-admin (klantenbeheer, vps-toewijzing, audit)
	s.mux.HandleFunc("/api/admin/customers", s.handleAdminCustomers)
	s.mux.HandleFunc("/api/admin/customers/password", s.handleAdminCustomerPassword)
	s.mux.HandleFunc("/api/admin/vps", s.handleAdminVps)
	s.mux.HandleFunc("/api/admin/audit", s.handleAdminAudit)
	s.mux.HandleFunc("/api/tickets", s.handleTickets)
	s.mux.HandleFunc("/api/portal/tickets", s.handlePortalTickets)

	// tenant-instellingen
	s.mux.HandleFunc("/api/settings", s.handleSettings)

	// api keys
	s.mux.HandleFunc("/api/keys", s.handleAPIKeys)

	// public v1 API (api key auth)
	s.mux.HandleFunc("/api/v1/nodes", s.apiAuthWrap(s.apiNodes))
	s.mux.HandleFunc("/api/v1/servers", s.apiAuthWrap(s.apiServers))
	s.mux.HandleFunc("/api/v1/servers/action", s.apiAuthWrap(s.apiServerAction))
	s.mux.HandleFunc("/api/v1/bmc/action", s.apiAuthWrap(s.apiBMCAction))

	// license server (lic.nodelane.dev)
	s.mux.HandleFunc("/lic/activate", s.licActivate)
	s.mux.HandleFunc("/lic/heartbeat", s.licHeartbeat)
	s.mux.HandleFunc("/lic/revoke", s.licRevoke)

	// dashboard static
	s.mux.HandleFunc("/", s.handleStatic)
}

func (s *Server) Start(addr string) error {
	s.httpServer = &http.Server{
		Addr:              addr,
		Handler:           s.securityHeaders(s.mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.httpServer.SetKeepAlivesEnabled(true)
	return s.httpServer.ListenAndServe()
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

// ---------- handlers: meta ----------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, map[string]any{
		"ok":      true,
		"product": ProductName,
		"version": Version,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

// ---------- auth handlers ----------

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	var in struct{ Email, Password string }
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	uid, tenantID, pwHash, role, err := s.store.UserByEmail(in.Email)
	if err != nil || !checkPassword(pwHash, in.Password) {
		jsonErr(w, http.StatusUnauthorized, "verkeerde inloggegevens")
		return
	}
	token, err := s.store.SessionCreate(uid, tenantID, role, 14*24*time.Hour)
	if err != nil {
		jsonErr(w, 500, "sessie fout")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: isSecureReq(r), MaxAge: 14 * 24 * 3600,
	})
	_, _ = s.store.dbExec(`UPDATE users SET last_login=now() WHERE id=$1`, uid)
	_, _ = s.store.dbExec(`INSERT INTO audit_log (tenant_id, user_id, action, ip) VALUES ($1,$2,'login',$3)`, tenantID, uid, clientIP(r))
	jsonOK(w, map[string]any{"ok": true, "csrf": csrfFor(token), "role": role})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	var in struct{ Email, Password, Company string }
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	if len(in.Password) < 8 {
		jsonErr(w, http.StatusBadRequest, "wachtwoord te kort (min. 8)")
		return
	}
	if !validEmail(in.Email) {
		jsonErr(w, http.StatusBadRequest, "ongeldig e-mailadres")
		return
	}
	// first registered user becomes the demo tenant owner
	tenantID, err := s.store.CreateTenant(safeStr(in.Company, 100))
	if err != nil {
		jsonErr(w, 500, "tenant fout")
		return
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		jsonErr(w, 500, "hash fout")
		return
	}
	uid, err := s.store.CreateUser(tenantID, in.Email, hash, "owner")
	if err != nil {
		if strings.Contains(err.Error(), "users_email_lower_uidx") || strings.Contains(err.Error(), "23505") {
			jsonErr(w, http.StatusConflict, "dit e-mailadres is al in gebruik — log in")
			return
		}
		jsonErr(w, 500, "gebruiker fout")
		return
	}
	token, err := s.store.SessionCreate(uid, tenantID, "owner", 14*24*time.Hour)
	if err != nil {
		jsonErr(w, 500, "sessie fout")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: isSecureReq(r), MaxAge: 14 * 24 * 3600,
	})
	jsonOK(w, map[string]any{"ok": true, "tenant_id": tenantID, "csrf": csrfFor(token)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(cookieName)
	if err == nil && c.Value != "" {
		_ = s.store.SessionDelete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	jsonOK(w, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	uc := s.getUser(r)
	if uc == nil {
		jsonErr(w, http.StatusUnauthorized, "uitgelogd")
		return
	}
	t, _ := s.store.TenantLicense(uc.TenantID)
	count, _ := s.store.NodeCount(uc.TenantID)
	desc, _ := s.store.TenantDescription(uc.TenantID)
	jsonOK(w, map[string]any{
		"email": uc.Email, "tenant_id": uc.TenantID, "role": uc.Role,
		"tenant_name": t.Name, "tenant_desc": desc, "nodes_in_use": count,
		"license": map[string]any{"status": t.Status, "nodes_limit": t.NodesLimit, "price_per_node": t.PricePerNode, "currency": t.Currency},
	})
}

// ---------- dashboard ----------
func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	st, err := s.store.DashboardStats(uc.TenantID)
	if err != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	jsonOK(w, map[string]any{"stats": st})
}

// ---------- teambeheer ----------
var roleGuard = func(uc *AuthContext, w http.ResponseWriter) bool {
	if uc.Role != "owner" {
		jsonErr(w, http.StatusForbidden, "alleen owner mag team beheren")
		return false
	}
	return true
}

func (s *Server) handleTeam(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
		users, err := s.store.UserListTenant(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, "db fout")
			return
		}
		jsonOK(w, map[string]any{"users": users, "me": map[string]any{"id": uc.UserID, "role": uc.Role}})
	case http.MethodPost:
		if !roleGuard(uc, w) {
			return
		}
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Role     string `json:"role"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		in.Email = strings.TrimSpace(strings.ToLower(in.Email))
		if !strings.Contains(in.Email, "@") || len(in.Password) < 10 {
			jsonErr(w, http.StatusBadRequest, "e-mail + wachtwoord (min. 10) vereist")
			return
		}
		if in.Role == "" {
			in.Role = "viewer"
		}
		id, err := s.store.UserCreateTenant(uc.TenantID, in.Email, in.Password, in.Role)
		if err != nil {
			jsonErr(w, err2code(err), err.Error())
			return
		}
		_, _ = s.store.dbExec(`INSERT INTO audit_log (tenant_id, actor, action, target) VALUES ($1,$2,'team_add',$3)`, uc.TenantID, uc.Email, fmt.Sprintf("user:%d (%s)", id, in.Role))
		jsonOK(w, map[string]any{"ok": true, "id": id})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET/POST alleen")
	}
}

func (s *Server) handleTeamItem(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !roleGuard(uc, w) {
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 3 {
		jsonErr(w, http.StatusBadRequest, "user-id ontbreekt")
		return
	}
	uid, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldig id")
		return
	}
	switch r.Method {
	case http.MethodPatch:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		var in struct {
			Role     string `json:"role"`
			Password string `json:"password"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		if in.Password != "" {
			if len(in.Password) < 10 {
				jsonErr(w, http.StatusBadRequest, "wachtwoord min. 10 tekens")
				return
			}
			if err := s.store.UserSetPassword(uc.TenantID, uid, in.Password); err != nil {
				jsonErr(w, err2code(err), err.Error())
				return
			}
			_, _ = s.store.dbExec(`INSERT INTO audit_log (tenant_id, actor, action, target) VALUES ($1,$2,'team_password', $3)`, uc.TenantID, uc.Email, fmt.Sprintf("user:%d", uid))
		}
		if in.Role != "" {
			if err := s.store.UserSetRole(uc.TenantID, uid, in.Role); err != nil {
				jsonErr(w, err2code(err), err.Error())
				return
			}
			_, _ = s.store.dbExec(`INSERT INTO audit_log (tenant_id, actor, action, target) VALUES ($1,$2,'team_role', $3)`, uc.TenantID, uc.Email, fmt.Sprintf("user:%d → %s", uid, in.Role))
		}
		jsonOK(w, map[string]any{"ok": true})
	case http.MethodDelete:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		if uid == uc.UserID {
			jsonErr(w, http.StatusBadRequest, "je kunt jezelf niet verwijderen")
			return
		}
		if err := s.store.UserDeleteTenant(uc.TenantID, uid); err != nil {
			jsonErr(w, err2code(err), err.Error())
			return
		}
		_, _ = s.store.dbExec(`INSERT INTO audit_log (tenant_id, actor, action, target) VALUES ($1,$2,'team_remove', $3)`, uc.TenantID, uc.Email, fmt.Sprintf("user:%d", uid))
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "PATCH/DELETE alleen")
	}
}

// ---------- tenant-instellingen ----------
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
		t, _ := s.store.TenantLicense(uc.TenantID)
		desc, _ := s.store.TenantDescription(uc.TenantID)
		jsonOK(w, map[string]any{"tenant_name": t.Name, "tenant_desc": desc})
	case http.MethodPost:
		var in struct {
			Name        string `json:"tenant_name"`
			Description string `json:"tenant_desc"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		if strings.TrimSpace(in.Name) == "" {
			jsonErr(w, http.StatusBadRequest, "naam mag niet leeg zijn")
			return
		}
		if len(in.Description) > 2000 {
			jsonErr(w, http.StatusBadRequest, "omschrijving te lang (max 2000)")
			return
		}
		if err := s.store.TenantUpdateProfile(uc.TenantID, in.Name, in.Description); err != nil {
			jsonErr(w, 500, "opslaan mislukt")
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET of POST")
	}
}

// ---------- nodes ----------

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
		nodes, err := s.store.NodeList(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, "db fout")
			return
		}
		count, _ := s.store.NodeCount(uc.TenantID)
		t, _ := s.store.TenantLicense(uc.TenantID)
		jsonOK(w, map[string]any{"nodes": nodes, "count": count, "licensed": t.NodesLimit})
	case http.MethodPost:
		// add proxmox node or bmc
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		var in struct {
			Name         string `json:"name"`
			Host         string `json:"host"`
			TokenID      string `json:"token_id"`
			Secret       string `json:"secret"`
			BMCUser      string `json:"bmc_user"`
			BMCPass      string `json:"bmc_pass"`
			ParentServer string `json:"parent_server"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		// license seats
		if err := s.checkNodeQuota(uc.TenantID); err != nil {
			jsonErr(w, http.StatusPaymentRequired, err.Error())
			return
		}
		var id int64
		var err error
		if in.BMCUser != "" {
			if err := checkBMCSafeHost(in.Host); err != nil {
				jsonErr(w, http.StatusBadRequest, err.Error())
				return
			}
			id, err = s.store.NodeAddBMC(uc.TenantID, in.Name, in.Host, in.BMCUser, in.BMCPass, in.ParentServer)
		} else {
			if in.TokenID == "" || in.Secret == "" {
				jsonErr(w, http.StatusBadRequest, "TokenID+Secret verplicht voor Proxmox-node (of geef BMCUser voor IPMI)")
				return
			}
			id, err = s.store.NodeAdd(uc.TenantID, in.Name, in.Host, in.TokenID, in.Secret)
		}
		if err != nil {
			jsonErr(w, err2code(err), err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "node_id": id})
	case http.MethodDelete:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
			return
		}
		var in struct{ ID int64 }
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		n, err := s.store.NodeDelete(uc.TenantID, in.ID)
		if err != nil || n == 0 {
			jsonErr(w, 404, "node niet gevonden")
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET/POST/DELETE")
	}
}

func (s *Server) checkNodeQuota(tenantID int64) error {
	t, err := s.store.TenantLicense(tenantID)
	if err != nil {
		return fmt.Errorf("licentie onbekend")
	}
	if t.Status != "active" && t.NodesLimit == 0 {
		return fmt.Errorf("geen actieve licentie — activeer eerst een IVB Manager-licentie")
	}
	count, err := s.store.NodeCount(tenantID)
	if err != nil {
		return err
	}
	if t.NodesLimit > 0 && count >= t.NodesLimit {
		return fmt.Errorf("node-limiet bereikt (%d) — koop extra nodes", t.NodesLimit)
	}
	return nil
}

func (s *Server) handleNodeSync(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	if !s.csrfCheck(r) {
		jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
		return
	}
	var in struct {
		NodeID   int64 `json:"node_id"`
		TenantID int64 `json:"tenant_id"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	if in.TenantID != 0 && in.TenantID != uc.TenantID {
		jsonErr(w, http.StatusForbidden, "verkeerde tenant")
		return
	}
	// run sync in this request tenant scope
	lastTenant = uc.TenantID
	res, err := s.NodeSync(uc.TenantID, in.NodeID)
	if err != nil {
		jsonErr(w, 502, err.Error())
		return
	}
	jsonOK(w, res)
}

// ---------- servers ----------

func (s *Server) handleServers(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	servers, err := s.store.ServerList(uc.TenantID, 300)
	if err != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	jsonOK(w, map[string]any{"servers": servers})
}

// ---------- rdns ----------

// tagIP: haal het eerste IPv4-adres uit een PVE tags-veld ("\" 89.23.83.10\"").
func tagIP(tags string) string {
	for _, t := range strings.FieldsFunc(tags, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		q := strings.Trim(t, "\"")
		p := strings.Split(q, ".")
		if len(p) == 4 {
			ok := true
			for _, x := range p {
				n := 0
				if x == "" {
					ok = false
					break
				}
				for _, c := range x {
					if c < '0' || c > '9' {
						ok = false
						break
					}
					n = n*10 + int(c-'0')
				}
				if n > 255 {
					ok = false
					break
				}
			}
			if ok {
				return q
			}
		}
	}
	return ""
}

// rdnsName: IP → reverse-naam (4.3.2.1.in-addr.arpa.) — voor /24 zones op de
// PowerDNS-master (89.23.83.19).
func rdnsName(ip string) string {
	p := strings.Split(strings.TrimSpace(ip), ".")
	if len(p) != 4 {
		return ""
	}
	return p[3] + "." + p[2] + "." + p[1] + "." + p[0] + ".in-addr.arpa."
}

func pdnsZone(ip string) string {
	p := strings.Split(strings.TrimSpace(ip), ".")
	if len(p) != 4 {
		return ""
	}
	return p[2] + "." + p[1] + "." + p[0] + ".in-addr.arpa."
}

var pdnsBase = "http://127.0.0.1:18081/api/v1"
var pdnsKey = "87f3e13fdb3ea9f9b82488c48c53eabadc4343c09ca65437f5a608c677bb3f55"

func pdnsRequest(path, method string, body any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, pdnsBase+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", pdnsKey)
	resp, err := httpCli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("powerdns: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

// ServerLive: live metrics van één VM rechtstreeks via PVE.
type ServerLive struct {
	CPU       float64 `json:"cpu_pct"`
	MemUsedMB float64 `json:"mem_used_mb"`
	MemTotal  int64   `json:"mem_total_mb"`
	DiskUsed  float64 `json:"disk_used_gb"`
	DiskTotal int64   `json:"disk_total_gb"`
	NetInMB   float64 `json:"net_in_mb"`
	NetOutMB  float64 `json:"net_out_mb"`
	UptimeS   int64   `json:"uptime_s"`
	Status    string  `json:"status"`
}

// pveVmCurrent: PVE-status/current-response (velden zoals PVE stuurt).
type pveVmCurrent struct {
	Status  string  `json:"status"`
	CPU     float64 `json:"cpu"`
	Mem     int64   `json:"mem"`
	MaxMem  int64   `json:"maxmem"`
	Uptime  int64   `json:"uptime"`
	NetIn   int64   `json:"netin"`
	NetOut  int64   `json:"netout"`
	MaxDisk int64   `json:"maxdisk"`
	Disk    int64   `json:"disk"`
}

// ServerMetricsLive: PVE-live-cijfers (qemu, lxc-fallback) voor één server.
func (s *Server) ServerMetricsLive(tenantID, serverID int64) (ServerLive, error) {
	var out ServerLive
	sv, err := s.store.ServerOfTenant(tenantID, serverID)
	if err != nil {
		return out, errors.New("server niet gevonden")
	}
	name, host, tokenID, secret, err := s.store.NodeSecret(tenantID, sv.NodeID)
	if err != nil {
		return out, errors.New("node niet gevonden")
	}
	client := NewProxmoxClient(host, tokenID, secret)
	client.Token = tokenID
	client.Secret = secret
	node := sv.PveMember
	if node == "" {
		node = name
	}
	var member string
	if vms, err := client.ListVMs(""); err == nil {
		for _, v := range vms {
			if v.VMID == sv.VmID {
				member = v.Node
				break
			}
		}
	}
	if member != "" {
		node = member
	}
	typ := "qemu"
	data, err := client.do("GET", fmt.Sprintf("/nodes/%s/%s/%d/status/current", node, typ, sv.VmID), nil, false)
	if err != nil || data == nil {
		typ = "lxc"
		data, err = client.do("GET", fmt.Sprintf("/nodes/%s/%s/%d/status/current", node, typ, sv.VmID), nil, false)
		if err != nil || data == nil {
			return out, fmt.Errorf("pve live status: %v", err)
		}
	}
	var cur pveVmCurrent
	if err := json.Unmarshal(data, &cur); err != nil {
		return out, err
	}
	out.Status = cur.Status
	out.CPU = cur.CPU * 100 // PVE geeft fractie (0..1)
	if cur.MaxMem > 0 {
		out.MemTotal = cur.MaxMem / (1024 * 1024)
		out.MemUsedMB = float64(cur.Mem) / (1024 * 1024)
	}
	if cur.MaxDisk > 0 {
		out.DiskTotal = cur.MaxDisk / (1024 * 1024 * 1024)
		out.DiskUsed = float64(cur.Disk) / (1024 * 1024 * 1024)
	}
	out.NetInMB = float64(cur.NetIn) / (1024 * 1024)
	out.NetOutMB = float64(cur.NetOut) / (1024 * 1024)
	out.UptimeS = cur.Uptime
	return out, nil
}

// pdnsIPToName: IP → volledige PTR-recordnaam (A en AAAA).
func pdnsIPToName(ip string) string {
	if v4 := net.ParseIP(ip).To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa.", v4[3], v4[2], v4[1], v4[0])
	}
	v6 := net.ParseIP(ip)
	if v6 == nil {
		return ""
	}
	full := expandIPv6(v6) // 32 hex-nibbles
	if len(full) != 32 {
		return ""
	}
	nib := make([]byte, 63)
	for i := 0; i < 32; i++ {
		nib[i*2] = full[31-i]
		if i < 31 {
			nib[i*2+1] = '.'
		}
	}
	return string(nib) + ".ip6.arpa."
}

// expandIPv6: volledige 4-hextet-achtige expansie ("2a13:9500:1e2:2::10" → "2a13950001e200020000000000000010").
func expandIPv6(ip net.IP) string {
	// Gebruik netip? eenvoudiger: handmatig via ip.To16() en big-endian hex
	b := ip.To16()
	if b == nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// ptrZoneForIP: zone-naam + of we hem beheren (/24 voor v4, /48 voor v6).
func ptrZoneForIP(ip string) (string, bool) {
	v4 := net.ParseIP(ip).To4()
	if v4 != nil {
		return fmt.Sprintf("%d.%d.%d.in-addr.arpa.", v4[2], v4[1], v4[0]), true
	}
	v6 := net.ParseIP(ip)
	if v6 == nil || v6.To4() != nil {
		return "", false
	}
	full := expandIPv6(v6)
	if len(full) != 32 {
		return "", false
	}
	// eerste 12 nibbles (hoog → laag) omgedraaid → dotted nibble-zone (/48)
	rev := make([]byte, 23) // 12 nibbles + 11 punten
	for i := 0; i < 12; i++ {
		rev[i*2] = full[11-i]
		if i < 11 {
			rev[i*2+1] = '.'
		}
	}
	return string(rev) + ".ip6.arpa.", true
}

// handleRdnsOverview: zone-gedreven rDNS-scherm — PowerDNS-zones zijn de bron van waarheid.
// Elke PTR-rij uit elke beheerde zone komt in beeld (met of zonder gekoppelde VM), plus vrije IP's,
// klaar voor GRE/WG-tunnel-endpoints die nog geen VM hebben.
func (s *Server) handleRdnsOverview(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	zones, err := s.pdnsZones()
	if err != nil {
		jsonErr(w, 502, "powerdns onbereikbaar: "+err.Error())
		return
	}
	vms, err := s.store.RdnsIPIndex(uc.TenantID)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	out := []RdnsEntry{}
	zl := []map[string]any{}
	for _, zone := range zones {
		var raw json.RawMessage
		if err := s.pdnsGetRaw("/servers/localhost/zones/"+url.PathEscape(zone), &raw); err != nil {
			continue
		}
		var zf struct {
			Rrsets []struct {
				Name    string `json:"name"`
				Type    string `json:"type"`
				Records []struct {
					Content  string `json:"content"`
					Disabled bool   `json:"disabled"`
				} `json:"records"`
			} `json:"rrsets"`
		}
		if json.Unmarshal(raw, &zf) != nil {
			continue
		}
		count := 0
		for _, rr := range zf.Rrsets {
			if rr.Type != "PTR" {
				continue
			}
			content := ""
			for _, rec := range rr.Records {
				if !rec.Disabled && rec.Content != "" {
					content = rec.Content
					break
				}
			}
			ip := ptrNameToIP(rr.Name, zone)
			if ip == "" {
				continue
			}
			count++
			e := RdnsEntry{IP: ip, Rdns: strings.TrimSuffix(content, "."), InPowerDNS: true, Zone: zone}
			if vm, ok := vms[ip]; ok {
				e.ServerID, e.VmID, e.Name, e.Node, e.Status = vm.ServerID, vm.VmID, vm.Name, vm.Node, vm.Status
			}
			out = append(out, e)
		}
		// Hele subnet in beeld: voor een /24-equivalente v4-zone (zoals 83.23.89.in-addr.arpa.)
		// de overige adressen als 'vrij' tonen (cap 256 adressen per zone).
		if strings.HasSuffix(zone, ".in-addr.arpa.") {
			zp := strings.Split(strings.TrimSuffix(zone, ".in-addr.arpa."), ".")
			if len(zp) == 3 { // a.b.c → /24-zone
				base := zp[2] + "." + zp[1] + "." + zp[0]
				for i := 1; i <= 254; i++ {
					ip := base + "." + strconv.Itoa(i)
					found := false
					for _, e := range out {
						if e.IP == ip {
							found = true
							break
						}
					}
					if !found {
						e := RdnsEntry{IP: ip, Rdns: "", InPowerDNS: true, Zone: zone}
						if vm, ok := vms[ip]; ok {
							e.ServerID, e.VmID, e.Name, e.Node, e.Status = vm.ServerID, vm.VmID, vm.Name, vm.Node, vm.Status
						}
						out = append(out, e)
					}
				}
			}
		}
		zl = append(zl, map[string]any{"zone": zone, "count": count})
	}
	// Vrij beheerbaar IP's ( GRE/WG-endpoints nog zonder VM) toevoegen
	for ip, vm := range vms {
		zone, ok := ptrZoneForIP(ip)
		if !ok {
			continue
		}
		found := false
		for _, e := range out {
			if e.IP == ip {
				found = true
				break
			}
		}
		if !found {
			out = append(out, RdnsEntry{IP: ip, ServerID: vm.ServerID, VmID: vm.VmID, Name: vm.Name, Node: vm.Node, Status: vm.Status, Zone: zone})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].IP, out[j].IP
		af, bf := net.ParseIP(a), net.ParseIP(b)
		if af != nil && bf != nil {
			return bytes.Compare(af.To16(), bf.To16()) < 0
		}
		return a < b
	})
	hist, _ := s.store.RdnsHistoryList(uc.TenantID, 25)
	jsonOK(w, map[string]any{"entries": out, "zones": zl, "history": hist, "pdns_ok": true})
}

// pdnsZones: alle reverse-zonennamen die PowerDNS serveert (in-addr.arpa + ip6.arpa).
func (s *Server) pdnsZones() ([]string, error) {
	var raw json.RawMessage
	if err := s.pdnsGetRaw("/servers/localhost/zones", &raw); err != nil {
		return nil, err
	}
	var zs []struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &zs); err != nil {
		return nil, err
	}
	out := []string{}
	for _, z := range zs {
		if strings.HasSuffix(z.Name, ".in-addr.arpa.") || strings.HasSuffix(z.Name, ".ip6.arpa.") {
			out = append(out, z.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// reverseZoneForCIDR: geeft de kleinste reverse-zone (in-addr.arpa/ip6.arpa) die de hele prefix dekt.
// v4: veelvouden van 8 bits (/8,/16,/24,/32); v6: veelvouden van 4 bits (bijv. /48).
func reverseZoneForCIDR(cidr string) (string, error) {
	_, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", errors.New("ongeldig CIDR (bijv. 89.23.83.0/24)")
	}
	if ip4 := ipnet.IP.To4(); ip4 != nil {
		ones, _ := ipnet.Mask.Size()
		if ones%8 != 0 || ones == 0 {
			return "", errors.New("v4-prefix moet een veelvoud van 8 zijn (/8, /16, /24, /32)")
		}
		parts := []string{}
		for i := ones/8 - 1; i >= 0; i-- {
			parts = append(parts, strconv.Itoa(int(ip4[i])))
		}
		return strings.Join(parts, ".") + ".in-addr.arpa.", nil
	}
	ones, _ := ipnet.Mask.Size()
	if ones%4 != 0 || ones == 0 {
		return "", errors.New("v6-prefix moet een veelvoud van 4 zijn (bijv. /48)")
	}
	full := expandIPv6(ipnet.IP.To16())
	if full == "" {
		return "", errors.New("v6-net ongeldig")
	}
	nib := full[:ones/4]
	rev := []byte{}
	for i := len(nib) - 1; i >= 0; i-- {
		rev = append(rev, nib[i])
	}
	return strings.Join(strings.Split(string(rev), ""), ".") + ".ip6.arpa.", nil
}

// ptrNameToIP: PTR-recordnaam + zone → IP (v4 en v6).
func ptrNameToIP(name, zone string) string {
	z := strings.TrimSuffix(zone, ".")
	n := strings.TrimSuffix(name, ".")
	if !strings.HasSuffix(n, z) {
		return ""
	}
	rel := strings.TrimSuffix(n, z)
	rel = strings.TrimSuffix(rel, ".") // linker punt van de overgebleven prefix
	relParts := []string{}
	if rel != "" {
		relParts = strings.Split(rel, ".")
	}
	zp := strings.Split(z, ".")
	if strings.HasSuffix(z, ".in-addr.arpa") {
		// "83.23.89.in-addr.arpa" → 89.23.83.<rel>
		if len(zp) != 5 || len(relParts) != 1 {
			return ""
		}
		return zp[2] + "." + zp[1] + "." + zp[0] + "." + relParts[0]
	}
	// v6: zone = nibbles low→high + "ip6" + "arpa"
	if len(zp) < 3 || zp[len(zp)-2] != "ip6" || zp[len(zp)-1] != "arpa" {
		return ""
	}
	znib := zp[:len(zp)-2]
	if len(relParts)+len(znib) != 32 {
		return ""
	}
	all := append(append([]string{}, relParts...), znib...) // low→high
	hx := make([]byte, 32)
	for i := 0; i < 32; i++ {
		hx[i] = all[31-i][0]
	}
	raw, err := hex.DecodeString(string(hx))
	if err != nil || len(raw) != 16 {
		return ""
	}
	return net.IP(raw).String()
}

// pdnsGetRaw: GET via de PowerDNS-tunnel (path wordt URL-escaped gebruikt door de aanroeper).
func (s *Server) pdnsGetRaw(path string, out *json.RawMessage) error {
	req, err := http.NewRequest("GET", pdnsBase+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", pdnsKey)
	resp, err := httpCli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("powerdns: HTTP %d", resp.StatusCode)
	}
	*out = json.RawMessage(b)
	return nil
}

// handleRdnsZone: POST {cidr, ns1?, ns2?} — maakt de reverse-zone in PowerDNS klaar voor gebruik:
// zone (Master) + SOA (ns1/ns2) + NS-records. Bestaande zones worden met rust gelaten.
func (s *Server) handleRdnsZone(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		CIDR string `json:"cidr"`
		NS1  string `json:"ns1"`
		NS2  string `json:"ns2"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	ns1 := strings.ToLower(strings.TrimSpace(in.NS1))
	if ns1 == "" {
		ns1 = "ns1.ivb-netwerk.nl"
	}
	ns2 := strings.ToLower(strings.TrimSpace(in.NS2))
	if ns2 == "" {
		ns2 = "ns2.ivb-netwerk.nl"
	}
	for _, n := range []string{ns1, ns2} {
		if !regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,120})$`).MatchString(strings.TrimSuffix(n, ".")) {
			jsonErr(w, http.StatusBadRequest, "ongeldige NS-hostname: "+n)
			return
		}
	}
	zone, err := reverseZoneForCIDR(strings.TrimSpace(in.CIDR))
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// bestaat de zone al?
	var probe json.RawMessage
	if err := s.pdnsGetRaw("/servers/localhost/zones/"+url.PathEscape(zone), &probe); err == nil && len(probe) > 0 {
		jsonOK(w, map[string]any{"ok": true, "zone": zone, "created": false, "msg": "zone bestond al"})
		return
	}
	// zone-create (Master); RRsets via replace-rrsets in dezelfde call
	dot := func(h string) string {
		if !strings.HasSuffix(h, ".") {
			return h + "."
		}
		return h
	}
	ns1d, ns2d := dot(ns1), dot(ns2)
	hostmaster := dot("hostmaster." + ns1d)
	serial := time.Now().Format("2006010203")
	soa := fmt.Sprintf("%s %s %s 10800 3600 604800 3600", ns1d, hostmaster, serial)
	doc := map[string]any{
		"name":         zone,
		"kind":         "Master",
		"dnssec":       false,
		"soa_edit_api": "DEFAULT",
		"rrsets": []map[string]any{
			{"name": zone, "type": "SOA", "ttl": 3600, "changetype": "REPLACE", "records": []map[string]any{{"content": soa, "disabled": false}}},
			{"name": zone, "type": "NS", "ttl": 3600, "changetype": "REPLACE", "records": []map[string]any{
				{"content": ns1d, "disabled": false},
				{"content": ns2d, "disabled": false},
			}},
		},
	}
	if err := pdnsRequest("/servers/localhost/zones", "POST", doc); err != nil {
		jsonErr(w, 502, "powerdns zone-create mislukt: "+err.Error())
		return
	}
	// audit
	_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'rdns_zone_add',$3)`,
		uc.TenantID, uc.Email, "zone "+zone+" aangemaakt ("+in.CIDR+")")
	jsonOK(w, map[string]any{"ok": true, "zone": zone, "created": true})
}

// handleRdnsHistory: mutatie-log.
func (s *Server) handleRdnsHistory(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	hist, err := s.store.RdnsHistoryList(uc.TenantID, 50)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	jsonOK(w, map[string]any{"history": hist})
}

// handleServerLive: live PVE-metrics van één server.
func (s *Server) handleServerLive(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	q := r.URL.Query()
	id, _ := strconv.ParseInt(q.Get("server_id"), 10, 64)
	live, err := s.ServerMetricsLive(uc.TenantID, id)
	if err != nil {
		jsonErr(w, 502, err.Error())
		return
	}
	jsonOK(w, live)
}

// handleServerSamples: 5-min-metric-samples (auto-sync) van één server.
func (s *Server) handleServerSamples(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	q := r.URL.Query()
	id, _ := strconv.ParseInt(q.Get("server_id"), 10, 64)
	smp, err := s.store.RdnsSamplesGet(uc.TenantID, id, 72)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	jsonOK(w, map[string]any{"samples": smp})
}

// handleServerRdns: zet/wis PTR voor een server-IP (alleen eigen /24-zone) via PowerDNS.
func (s *Server) handleServerRdns(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		ServerID int64  `json:"server_id"`
		Hostname string `json:"hostname"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	hostname := strings.ToLower(strings.TrimSpace(in.Hostname))
	sv, err := s.store.ServerOfTenant(uc.TenantID, in.ServerID)
	if err != nil {
		jsonErr(w, http.StatusNotFound, "server niet gevonden")
		return
	}
	ip := sv.IPAddress
	if ip == "" {
		ip = tagIP(sv.Tags)
	}
	if ip == "" {
		jsonErr(w, http.StatusBadRequest, "server heeft geen IP — kan geen rDNS instellen")
		return
	}
	zone := pdnsZone(ip)
	if zone != "83.23.89.in-addr.arpa." {
		jsonErr(w, http.StatusForbidden, "rDNS alleen voor eigen ranges (83.23.89.in-addr.arpa)")
		return
	}
	name := rdnsName(ip)
	if hostname == "" {
		// leegmaken (default PTR 'hosted-by' vangt op)
		err = pdnsRequest("/servers/localhost/zones/"+zone, "PATCH", map[string]any{
			"rrsets": []map[string]any{{"name": name, "type": "PTR", "changetype": "REPLACE", "ttl": 3600, "records": []map[string]string{}}},
		})
		if err != nil {
			jsonErr(w, 502, err.Error())
			return
		}
		_ = s.store.ServerSetRdns(uc.TenantID, in.ServerID, "")
		s.store.RdnsHistoryAdd(uc.TenantID, in.ServerID, ip, "", "wis")
		jsonOK(w, map[string]any{"ok": true, "ip": ip, "rdns": "(default)"})
		return
	}
	if !validDomain(hostname) {
		jsonErr(w, http.StatusBadRequest, "ongeldige hostname (bijv. iets.ivb-netwerk.nl)")
		return
	}
	err = pdnsRequest("/servers/localhost/zones/"+zone, "PATCH", map[string]any{
		"rrsets": []map[string]any{{"name": name, "type": "PTR", "changetype": "REPLACE", "ttl": 3600, "records": []map[string]any{{"content": strings.TrimSuffix(hostname, ".") + ".", "disabled": false}}}},
	})
	if err != nil {
		jsonErr(w, 502, err.Error())
		return
	}
	_ = s.store.ServerSetRdns(uc.TenantID, in.ServerID, hostname)
	s.store.RdnsHistoryAdd(uc.TenantID, in.ServerID, ip, hostname, "zet")
	jsonOK(w, map[string]any{"ok": true, "ip": ip, "rdns": hostname})
}

// handleRdnsSet: PTR zetten/wissen op een willekeurig IP uit een beheerde zone (ook zonder VM).
// Body: {"ip":"89.23.83.50","hostname":"tunnel01.ivb-netwerk.nl"} (hostname leeg = wissen).
func (s *Server) handleRdnsSet(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		IP       string `json:"ip"`
		Hostname string `json:"hostname"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	ip := strings.TrimSpace(in.IP)
	zone, ok := ptrZoneForIP(ip)
	if !ok {
		jsonErr(w, http.StatusBadRequest, "ongeldig IP")
		return
	}
	var exists json.RawMessage
	if err := s.pdnsGetRaw("/servers/localhost/zones/"+url.PathEscape(zone), &exists); err != nil {
		jsonErr(w, 502, "powerdns-zone onbereikbaar: "+err.Error())
		return
	}
	hostname := strings.ToLower(strings.TrimSpace(in.Hostname))
	name := pdnsIPToName(ip)
	if name == "" {
		jsonErr(w, http.StatusBadRequest, "PTR-naam kon niet worden afgeleid")
		return
	}
	if hostname == "" {
		if err := pdnsRequest("/servers/localhost/zones/"+url.PathEscape(zone), "PATCH", map[string]any{
			"rrsets": []map[string]any{{"name": name, "type": "PTR", "changetype": "REPLACE", "ttl": 3600, "records": []map[string]string{}}},
		}); err != nil {
			jsonErr(w, 502, err.Error())
			return
		}
		var svID int64
		_ = s.store.db.QueryRow(`SELECT id FROM servers WHERE tenant_id=$1 AND (ip_address=$2 OR split_part(tags,' ',1)=$2)`, uc.TenantID, ip).Scan(&svID)
		if svID != 0 {
			_ = s.store.ServerSetRdns(uc.TenantID, svID, "")
		}
		s.store.RdnsHistoryAdd(uc.TenantID, svID, ip, "", "wis")
		jsonOK(w, map[string]any{"ok": true, "ip": ip, "rdns": "(default)"})
		return
	}
	if !validDomain(hostname) {
		jsonErr(w, http.StatusBadRequest, "ongeldige hostname (bijv. iets.ivb-netwerk.nl)")
		return
	}
	if err := pdnsRequest("/servers/localhost/zones/"+url.PathEscape(zone), "PATCH", map[string]any{
		"rrsets": []map[string]any{{"name": name, "type": "PTR", "changetype": "REPLACE", "ttl": 3600, "records": []map[string]any{{"content": strings.TrimSuffix(hostname, ".") + ".", "disabled": false}}}},
	}); err != nil {
		jsonErr(w, 502, err.Error())
		return
	}
	var svID int64
	_ = s.store.db.QueryRow(`SELECT id FROM servers WHERE tenant_id=$1 AND (ip_address=$2 OR split_part(tags,' ',1)=$2)`, uc.TenantID, ip).Scan(&svID)
	if svID != 0 {
		_ = s.store.ServerSetRdns(uc.TenantID, svID, hostname)
	}
	s.store.RdnsHistoryAdd(uc.TenantID, svID, ip, hostname, "zet")
	jsonOK(w, map[string]any{"ok": true, "ip": ip, "rdns": hostname})
}

func (s *Server) handleServerAction(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		ServerID int64  `json:"server_id"`
		Action   string `json:"action"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	res, err := s.doServerAction(uc.TenantID, in.ServerID, in.Action)
	if err != nil {
		jsonErr(w, err2code(err), err.Error())
		return
	}
	jsonOK(w, res)
}

// ---------- bmc ----------

func (s *Server) handleBMCAction(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method != http.MethodPost || !s.csrfCheck(r) {
		jsonErr(w, http.StatusBadRequest, "POST + CSRF vereist")
		return
	}
	var in struct {
		NodeID int64  `json:"node_id"`
		Action string `json:"action"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	res, err := s.BMCAction(uc.TenantID, in.NodeID, in.Action)
	if err != nil {
		// output may carry partial diagnostics; return with 502 but include it
		w.WriteHeader(502)
		jsonOK(w, map[string]any{"error": err.Error(), "result": res})
		return
	}
	jsonOK(w, res)
}

// ---------- license ----------

func (s *Server) handleLicenseStatus(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	t, err := s.store.TenantLicense(uc.TenantID)
	if err != nil {
		jsonErr(w, 500, "tenant onbekend")
		return
	}
	count, _ := s.store.NodeCount(uc.TenantID)
	jsonOK(w, map[string]any{
		"instance_key": t.InstanceKey, "status": t.Status,
		"nodes_in_use": count, "nodes_limit": t.NodesLimit,
	})
}

// ---------- api keys ----------

func (s *Server) handleAPIKeys(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if !s.csrfCheck(r) && r.Method != http.MethodGet {
		jsonErr(w, http.StatusForbidden, "CSRF-check mislukt")
		return
	}
	switch r.Method {
	case http.MethodGet:
		keys, err := s.store.APIKeyList(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, "db fout")
			return
		}
		jsonOK(w, map[string]any{"keys": keys})
	case http.MethodPost:
		var in struct{ Name string }
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		raw, rec, err := s.store.APIKeyCreate(uc.TenantID, in.Name)
		if err != nil {
			jsonErr(w, 500, "key fout")
			return
		}
		jsonOK(w, map[string]any{"key": raw, "record": rec}) // raw shown once
	case http.MethodDelete:
		var in struct{ ID int64 }
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		ok, err := s.store.APIKeyRevoke(uc.TenantID, in.ID)
		if err != nil || !ok {
			jsonErr(w, 404, "key niet gevonden")
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET/POST/DELETE")
	}
}

// ---------- static ----------

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	// serve embedded web/dist with SPA fallback
	sub, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		jsonErr(w, 500, "assets fout")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	data, err := fs.ReadFile(sub, path)
	if err != nil {
		// SPA fallback
		data, err = fs.ReadFile(sub, "index.html")
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(offlineIndexHTML))
			return
		}
		path = "index.html"
	}
	ct := "text/plain; charset=utf-8"
	switch {
	case strings.HasSuffix(path, ".html"):
		ct = "text/html; charset=utf-8"
	case strings.HasSuffix(path, ".css"):
		ct = "text/css; charset=utf-8"
	case strings.HasSuffix(path, ".js"):
		ct = "application/javascript"
	case strings.HasSuffix(path, ".svg"):
		ct = "image/svg+xml"
	case strings.HasSuffix(path, ".png"):
		ct = "image/png"
	case strings.HasSuffix(path, ".ico"):
		ct = "image/x-icon"
	case strings.HasSuffix(path, ".woff2"):
		ct = "font/woff2"
	}
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(data)
}

const offlineIndexHTML = `<!doctype html><html><head><meta charset="utf-8"><title>IVB Manager</title>
<style>body{font-family:system-ui;background:#0b1220;color:#dbe7ff;display:grid;place-items:center;min-height:100vh;margin:0}
.c{text-align:center;padding:2rem}h1{font-size:2rem;margin:.2em 0}p{color:#8aa3cf}code{background:#16223c;padding:.2em .45em;border-radius:6px}</style></head>
<body><div class="c"><h1>⚡ IVB Manager</h1><p>Dashboard-assets nog niet gebouwd.</p>
<p>Voer <code>nodelane-web build</code> uit of gebruik <code>/api/health</code> en de REST-API.</p>
<p><code>curl -H "Authorization: Bearer nlk_…" https://host/api/v1/nodes</code></p></div></body></html>`

// ---------- helpers ----------

type jsonBody struct{ raw io.ReadCloser }

func readJSON(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return errors.New("lege body")
	}
	return json.Unmarshal(body, v)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.SplitN(xff, ",", 2)
		return strings.TrimSpace(parts[0])
	}
	return r.RemoteAddr
}

func isSecureReq(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return r.Header.Get("X-Forwarded-Proto") == "https"
}

func (s *Server) csrfCheck(r *http.Request) bool {
	uc := s.getUser(r)
	if uc == nil {
		return false
	}
	tok := r.Header.Get("X-NL-CSRF")
	if tok == "" {
		return false
	}
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	return ctEqual(csrfFor(c.Value), tok)
}

func authRequired(s *Server, w http.ResponseWriter, r *http.Request) *AuthContext {
	uc := s.getUser(r)
	if uc == nil {
		jsonErr(w, http.StatusUnauthorized, "niet ingelogd")
		return nil
	}
	return uc
}

func err2code(err error) int {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "niet gevonden"), strings.Contains(msg, "ongeldig"):
		return http.StatusBadRequest
	case strings.Contains(msg, "limiet"), strings.Contains(msg, "licentie"):
		return http.StatusPaymentRequired
	case strings.Contains(msg, "bestaat al"), strings.Contains(msg, "duplicate"):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// apiAuthWrap guards public API routes with license keys.
func (s *Server) apiAuthWrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "" {
			auth = r.Header.Get("X-API-Key")
		}
		auth = strings.TrimPrefix(auth, "Bearer ")
		if auth == "" {
			jsonErr(w, http.StatusUnauthorized, "API-key vereist (Authorization: Bearer nlk_…)")
			return
		}
		tenantID, keyName, err := s.store.APIKeyAuth(auth)
		if err != nil {
			jsonErr(w, http.StatusUnauthorized, err.Error())
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), ctxKeyCtx, &AuthContext{TenantID: tenantID, Role: "api", Email: keyName}))
		next(w, r)
	}
}

// public api handlers

func (s *Server) apiNodes(w http.ResponseWriter, r *http.Request) {
	uc := authFrom(r)
	nodes, err := s.store.NodeList(uc.TenantID)
	if err != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	jsonOK(w, map[string]any{"nodes": nodes})
}

func (s *Server) apiServers(w http.ResponseWriter, r *http.Request) {
	uc := authFrom(r)
	servers, err := s.store.ServerList(uc.TenantID, 300)
	if err != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	jsonOK(w, map[string]any{"servers": servers})
}

func (s *Server) apiServerAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	uc := authFrom(r)
	var in struct {
		ServerID int64  `json:"server_id"`
		Action   string `json:"action"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	res, err := s.doServerAction(uc.TenantID, in.ServerID, in.Action)
	if err != nil {
		jsonErr(w, err2code(err), err.Error())
		return
	}
	jsonOK(w, res)
}

func (s *Server) apiBMCAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	uc := authFrom(r)
	var in struct {
		NodeID int64  `json:"node_id"`
		Action string `json:"action"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	res, err := s.BMCAction(uc.TenantID, in.NodeID, in.Action)
	if err != nil {
		w.WriteHeader(502)
		jsonOK(w, map[string]any{"error": err.Error(), "result": res})
		return
	}
	jsonOK(w, res)
}
