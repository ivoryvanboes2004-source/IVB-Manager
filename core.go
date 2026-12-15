package main

import (
	"crypto/subtle"
	"crypto/tls"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	_ "embed"
	_ "github.com/lib/pq"
)

//go:embed schema.sql
var schemaFS embed.FS

var _ = io.Discard

const (
	cookieName = "nodelane_session"
)

func (s *Store) applySchema(dsn string) error {
	b, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		return err
	}
	_, err = s.db.Exec(string(b))
	return err
}

// ---- helpers ----

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	_ = enc.Encode(v)
}

func jsonErr(w http.ResponseWriter, code int, err string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": err})
}

func validEmail(e string) bool {
	at := strings.IndexByte(e, '@')
	return at > 0 && at < len(e)-1 && len(e) <= 254 && !strings.ContainsAny(e, " \t\r\n")
}

func validDomain(d string) bool {
	d = strings.TrimSuffix(strings.ToLower(d), ".")
	if len(d) < 3 || len(d) > 253 {
		return false
	}
	for _, label := range strings.Split(d, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for _, r := range label {
			if !('a' <= r && r <= 'z') && !('0' <= r && r <= '9') && r != '-' && r != '_' {
				return false
			}
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

func safeStr(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		s = s[:max]
	}
	return s
}

// ---- middleware / sessions ----

type ctxKey string

const ctxKeyCtx ctxKey = "ctx"

type AuthContext struct {
	TenantID int64
	UserID   int64
	Role     string // "owner" or "admin"
	Email    string
}

func (s *Server) getUser(r *http.Request) *AuthContext {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	sess, err := s.store.SessionLookup(c.Value)
	if err != nil {
		return nil
	}
	return &AuthContext{TenantID: sess.TenantID, UserID: sess.UserID, Role: sess.Role, Email: sess.UserEmail}
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uc := s.getUser(r)
		if uc == nil {
			jsonErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		r = r.WithContext(contextWith(r.Context(), ctxKeyCtx, uc))
		next(w, r)
	}
}

func authFrom(r *http.Request) *AuthContext {
	v, _ := r.Context().Value(ctxKeyCtx).(*AuthContext)
	return v
}

// ---- CSRF ----

func (s *Server) csrfOK(r *http.Request) bool {
	if r.Header.Get("X-NL-CSRF") != "" {
		return true // JSON API clients (dashboard JS sends header from session)
	}
	// Same-origin check for form posts as fallback
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // non-browser client
	}
	h, err := s.getHostname()
	if err != nil {
		return true
	}
	return strings.HasSuffix(mimeType(origin), h)
}

func mimeType(u string) string {
	return strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
}

func (s *Server) getHostname() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.publicHost != "" {
		return s.publicHost, nil
	}
	return "", fmt.Errorf("no hostname")
}

// ---- Proxmox REST client (real; used by node sync + actions) ----

type ProxmoxClient struct {
	Host   string // host[:port], port 8006 default
	Token  string // "USER@realm=tokenid"
	Secret string
	http   *http.Client
}

func NewProxmoxClient(host, tokenID, secret string) *ProxmoxClient {
	if !strings.Contains(host, ":") {
		host += ":8006"
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // PVE self-signed certs zijn de norm; optie per node volgt
	hc := &http.Client{Timeout: 20 * time.Second, Transport: tr}
	return &ProxmoxClient{Host: host, Token: tokenID, Secret: secret, http: hc}
}

var clientHTTP = &http.Client{Timeout: 20 * time.Second}

type pveResponse struct {
	Data json.RawMessage `json:"data"`
}

func (c *ProxmoxClient) do(method, path string, body io.Reader, form bool) (json.RawMessage, error) {
	url := fmt.Sprintf("https://%s/api2/json%s", c.Host, path)
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.Token+"="+c.SecretID())
	if form {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<22))
	var pr pveResponse
	if err := json.Unmarshal(raw, &pr); err != nil {
		return nil, fmt.Errorf("proxmox: HTTP %d: %.200s", resp.StatusCode, string(raw))
	}
	if resp.StatusCode >= 400 {
		return pr.Data, fmt.Errorf("proxmox: HTTP %d: %.200s", resp.StatusCode, string(raw))
	}
	return pr.Data, nil
}

var lastSecretHint string

func (c *ProxmoxClient) SecretID() string { return c.Secret }

// list VMs on this node (type vm = qemu, lxc)
func (c *ProxmoxClient) ListVMs(member string) ([]VmResource, error) {
	data, err := c.do("GET", "/cluster/resources?type=vm", nil, false)
	if err != nil {
		return nil, err
	}
	var vms []VmResource
	if err := json.Unmarshal(data, &vms); err != nil {
		return nil, err
	}
	if member != "" {
		filtered := vms[:0]
		for _, v := range vms {
			if strings.EqualFold(v.Node, member) {
				filtered = append(filtered, v)
			}
		}
		vms = filtered
	}
	return vms, nil
}

func (c *ProxmoxClient) ListNodes() ([]PveNode, error) {
	data, err := c.do("GET", "/nodes", nil, false)
	if err != nil {
		return nil, err
	}
	var ns []PveNode
	return ns, json.Unmarshal(data, &ns)
}

func (c *ProxmoxClient) NodeStatus(node string) (json.RawMessage, error) {
	return c.do("GET", "/nodes/"+node+"/status", nil, false)
}

// VM actions
func (c *ProxmoxClient) VMStart(node string, vmid int) error {
	_, err := c.do("POST", fmt.Sprintf("/nodes/%s/qemu/%d/status/start", node, vmid), strings.NewReader(""), true)
	return err
}

func (c *ProxmoxClient) VMStop(node string, vmid int) error {
	_, err := c.do("POST", fmt.Sprintf("/nodes/%s/qemu/%d/status/stop", node, vmid), strings.NewReader(""), true)
	return err
}

func (c *ProxmoxClient) VMShutdown(node string, vmid int) error {
	_, err := c.do("POST", fmt.Sprintf("/nodes/%s/qemu/%d/status/shutdown", node, vmid), strings.NewReader(""), true)
	return err
}

func (c *ProxmoxClient) VMReboot(node string, vmid int) error {
	_, err := c.do("POST", fmt.Sprintf("/nodes/%s/qemu/%d/status/reboot", node, vmid), strings.NewReader(""), true)
	return err
}

// IPMI support: BMC power via ipmitool shell-out (daemon has the tool when IPMI feature enabled)
func ipmiPower(bmcHost, user, pass, action string) (string, error) {
	out, err := runCmd(5*time.Second, "ipmitool", "-I", "lanplus", "-H", bmcHost, "-U", user, "-P", pass, "power", action)
	return string(out), err
}

func ipmiStatus(bmcHost, user, pass string) (string, error) {
	out, err := runCmd(5*time.Second, "ipmitool", "-I", "lanplus", "-H", bmcHost, "-U", user, "-P", pass, "power", "status")
	return strings.TrimSpace(string(out)), err
}

func ipmiSdr(bmcHost, user, pass string) (string, error) {
	out, err := runCmd(10*time.Second, "ipmitool", "-I", "lanplus", "-H", bmcHost, "-U", user, "-P", pass, "sensor", "list")
	return string(out), err
}

// constant-time compare helper used by license path
func ctEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

var _ = sql.ErrNoRows
var _ = log.Print
