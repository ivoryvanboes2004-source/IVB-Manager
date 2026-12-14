package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ================= License SERVER side (lic.nodelane.dev on this binary too) =================
// Routes: POST /lic/activate, /lic/heartbeat, /lic/revoke
// Auth: POST /lic/activate with {"license_key": "...", "instance": "host-hash"} → binds key to instance, returns instance_key token
// Heartbeat: {"instance_key": "...", "nodes": N} → extends, returns status + nodes_limit
// Revoke: admin (env NODELANE_ADMIN_TOKEN) → revokes instantly.

func (s *Server) licActivate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	var in struct {
		LicenseKey string `json:"license_key"`
		Instance   string `json:"instance"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	var (
		tenantID int64
		plan     string
		maxNodes int
		status   string
	)
	err := s.store.db.QueryRow(`SELECT id, plan, max_nodes, status FROM license_keys WHERE key=$1`, in.LicenseKey).
		Scan(&tenantID, &plan, &maxNodes, &status)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "licentiesleutel onbekend")
		return
	}
	if status == "revoked" {
		jsonErr(w, http.StatusForbidden, "licentiesleutel ingetrokken")
		return
	}
	instanceHash := hmacHex(licenseSecret(), in.Instance+in.LicenseKey)
	// idempotent re-activation of same instance ok; different instance blocked
	var existingInstance string
	qerr := s.store.db.QueryRow(`SELECT instance_key FROM license_keys WHERE key=$1`, in.LicenseKey).Scan(&existingInstance)
	if qerr == nil && existingInstance != "" && existingInstance != instanceHash {
		jsonErr(w, http.StatusConflict, "sleutel al gekoppeld aan een andere installatie")
		return
	}
	_, err = s.store.dbExec(`UPDATE license_keys SET status='active', instance_key=$2 WHERE key=$1`, in.LicenseKey, instanceHash)
	if err != nil {
		jsonErr(w, 500, "db fout")
		return
	}
	_, _ = s.store.dbExec(`INSERT INTO license_events (key_id, instance_key, event, nodes, ip)
		SELECT id, $2, 'activate', 0, $3 FROM license_keys WHERE key=$1`, in.LicenseKey, instanceHash, clientIP(r))
	// Panel-sessie? koppel dan key+plan aan die tenant (UI-activatie)
	if sess := s.sessionFromCookie(r); sess != nil {
		if err := s.store.TenantLinkLicense(sess.TenantID, instanceHash, plan, maxNodes); err == nil {
			jsonOK(w, map[string]any{
				"ok": true, "instance_key": instanceHash, "plan": plan, "max_nodes": maxNodes, "linked_tenant": sess.TenantID,
			})
			return
		}
	}
	jsonOK(w, map[string]any{
		"ok": true, "instance_key": instanceHash, "plan": plan, "max_nodes": maxNodes,
	})
}

func (s *Server) licHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	var in struct {
		InstanceKey string `json:"instance_key"`
		Nodes       int    `json:"nodes"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	var (
		id       int64
		maxNodes int
		status   string
		price    float64
		currency string
	)
	err := s.store.db.QueryRow(`SELECT id, max_nodes, status, price_per_node, currency FROM license_keys WHERE instance_key=$1`, in.InstanceKey).
		Scan(&id, &maxNodes, &status, &price, &currency)
	if err != nil {
		jsonErr(w, http.StatusUnauthorized, "installatie onbekend — activeer opnieuw")
		return
	}
	if status == "revoked" {
		jsonErr(w, http.StatusForbidden, "licentie ingetrokken")
		return
	}
	if in.Nodes < 0 {
		in.Nodes = 0
	}
	if maxNodes > 0 && in.Nodes > maxNodes {
		_, _ = s.store.dbExec(`INSERT INTO license_events (key_id, instance_key, event, nodes, ip) VALUES ($1,$2,'limit_bump',$3,$4)`,
			id, in.InstanceKey, in.Nodes, clientIP(r))
		jsonOK(w, map[string]any{"ok": true, "status": "grace", "max_nodes": maxNodes, "message": fmt.Sprintf("meer nodes (%d) dan gelicentieerd (%d) — within grace", in.Nodes, maxNodes)})
		return
	}
	_, _ = s.store.dbExec(`INSERT INTO license_events (key_id, instance_key, event, nodes) VALUES ($1,$2,'heartbeat',$3)`, id, in.InstanceKey, in.Nodes)
	jsonOK(w, map[string]any{"ok": true, "status": "active", "max_nodes": maxNodes, "price_per_node": price, "currency": currency})
}

func (s *Server) licRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	adminTok := r.Header.Get("X-Admin-Token")
	if !ctEqual(adminTok, adminToken()) {
		jsonErr(w, http.StatusForbidden, "alleen admin")
		return
	}
	var in struct {
		LicenseKey string `json:"license_key"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	n, err := s.store.dbExec(`UPDATE license_keys SET status='revoked', revoked_at=now() WHERE key=$1`, in.LicenseKey)
	if err != nil || n == 0 {
		jsonErr(w, 404, "sleutel onbekend")
		return
	}
	jsonOK(w, map[string]any{"ok": true})
}

func licenseSecret() string {
	return getEnvDefault("NODELANE_LICENSE_SECRET", "nodelane-dev-license-secret")
}
func adminToken() string { return getEnvDefault("NODELANE_ADMIN_TOKEN", "nodelane-dev-admin") }

// ================= License CLIENT side (called by the panel binary on boot / hourly) =================

type LicenseClient struct {
	ServerURL string // e.g. https://lic.nodelane.dev
	http      *http.Client
}

func (lc *LicenseClient) post(path string, payload map[string]any) (map[string]any, error) {
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", strings.TrimRight(lc.ServerURL, "/")+path, strings.NewReader(string(b)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := lc.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("licentie-server HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var out map[string]any
	return out, json.Unmarshal(raw, &out)
}

func (lc *LicenseClient) Activate(licenseKey, instance string) (map[string]any, error) {
	return lc.post("/lic/activate", map[string]any{"license_key": licenseKey, "instance": instance})
}

func (lc *LicenseClient) Heartbeat(instanceKey string, nodeCount int) (map[string]any, error) {
	return lc.post("/lic/heartbeat", map[string]any{"instance_key": instanceKey, "nodes": nodeCount})
}

var _ = time.Second

// sessionFromCookie leest de panel-sessie-cookie direct (voor endpoints buiten de auth-middleware).
func (s *Server) sessionFromCookie(r *http.Request) *Session {
	if r == nil {
		return nil
	}
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	sess, err := s.store.SessionLookup(c.Value)
	if err != nil {
		return nil
	}
	return &sess
}
