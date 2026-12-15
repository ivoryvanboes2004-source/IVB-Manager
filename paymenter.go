package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// Paymenter-integratie: webhook-endpoint + optionele API-poll (installatie via settings).
// Config via env of settings-tabel: PAYMENTER_URL, PAYMENTER_API_KEY, PAYMENTER_WEBHOOK_SECRET.

func payURL() string    { return os.Getenv("PAYMENTER_URL") }
func payKey() string    { return os.Getenv("PAYMENTER_API_KEY") }
func paySecret() string { return os.Getenv("PAYMENTER_WEBHOOK_SECRET") }

// PaymenterEvent: webhook-payload (subset; raw bewaard).
type PaymenterEvent struct {
	Event     string `json:"event"`
	InvoiceID string `json:"invoice_id"`
	Status    string `json:"status"`
	Amount    struct {
		Cents    int64  `json:"cents"`
		Currency string `json:"currency"`
	} `json:"amount"`
	Customer struct {
		Ref string `json:"ref"`
	} `json:"customer"`
	Service struct {
		Ref string `json:"ref"`
	} `json:"service"`
}

// handlePaymenterWebhook: ontvangt Paymenter-webhooks (HMAC-geverifieerd indien secret gezet).
// Body vorm: free-form JSON; signature via X-Paymenter-Signature: sha256=<hex> over de rauwe body.
func (s *Server) handlePaymenterWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST alleen")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "body onleesbaar")
		return
	}
	if secret := paySecret(); secret != "" {
		sig := r.Header.Get("X-Paymenter-Signature")
		sig = strings.TrimPrefix(sig, "sha256=")
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(strings.ToLower(sig))) {
			jsonErr(w, http.StatusForbidden, "signature ongeldig")
			return
		}
	}
	// tenant-bepaling: header X-NL-Tenant of query ?tenant=
	tenantID, err := tenantFromReq(r)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var ev PaymenterEvent
	_ = json.Unmarshal(body, &ev)
	var raw map[string]any
	_ = json.Unmarshal(body, &raw)
	invoiceID := ev.InvoiceID
	if invoiceID == "" {
		if v, ok := raw["invoice"].(string); ok {
			invoiceID = v
		}
	}
	status := ev.Status
	if status == "" {
		if v, ok := raw["status"].(string); ok {
			status = v
		}
	}
	_, _ = s.store.dbExec(`INSERT INTO paymenter_payments (tenant_id, invoice_id, customer_ref, amount_cents, currency, status, service_ref, raw)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		tenantID, invoiceID, ev.Customer.Ref, ev.Amount.Cents, orDefault(ev.Amount.Currency, "EUR"), orDefault(status, "pending"), ev.Service.Ref, raw)
	s.store.PortalAudit(tenantID, "paymenter-webhook", "payment_"+orDefault(status, "pending"), "invoice:"+invoiceID, string(body))
	jsonOK(w, map[string]any{"ok": true})
}

// handlePaymenterList: betalingstransacties voor het admin-paneel.
func (s *Server) handlePaymenterList(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	rows, err := s.store.db.Query(`SELECT id, COALESCE(invoice_id,''), COALESCE(customer_ref,''), amount_cents, currency, status, COALESCE(service_ref,''), to_char(created_at,'DD-MM HH24:MI')
		FROM paymenter_payments WHERE tenant_id=$1 ORDER BY id DESC LIMIT 50`, uc.TenantID)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cents int64
		var inv, cust, cur, st, svc, at string
		if err := rows.Scan(&id, &inv, &cust, &cents, &cur, &st, &svc, &at); err != nil {
			continue
		}
		out = append(out, map[string]any{"id": id, "invoice": inv, "customer": cust, "amount": fmt.Sprintf("%.2f %s", float64(cents)/100, cur), "status": st, "service": svc, "at": at})
	}
	jsonOK(w, map[string]any{"payments": out, "configured": payURL() != ""})
}

// PaymenterAPI: lees service-status uit Paymenter (async bij provisioning).
func (s *Server) paymenterAPICall(path string) (json.RawMessage, error) {
	if payURL() == "" || payKey() == "" {
		return nil, errors.New("paymenter niet geconfigureerd (PAYMENTER_URL + PAYMENTER_API_KEY)")
	}
	req, _ := http.NewRequest("GET", strings.TrimRight(payURL(), "/")+path, nil)
	req.Header.Set("Authorization", "Bearer "+payKey())
	req.Header.Set("Accept", "application/json")
	resp, err := httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("paymenter: HTTP %d", resp.StatusCode)
	}
	return json.RawMessage(b), nil
}

// helper
func tenantFromReq(r *http.Request) (int64, error) {
	h := r.Header.Get("X-NL-Tenant")
	if h != "" {
		if id, err := strconv.ParseInt(h, 10, 64); err == nil {
			return id, nil
		}
	}
	q := r.URL.Query().Get("tenant")
	if q != "" {
		if id, err := strconv.ParseInt(q, 10, 64); err == nil {
			return id, nil
		}
	}
	// fallback: eerste tenant (single-tenant gateway-installaties)
	return 0, errors.New("tenant onbekend: geef X-NL-Tenant-header")
}

func orDefault(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}
