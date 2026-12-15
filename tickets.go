package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Tickets: klant (klantportal) opent/beantwoordt; admin (IVB Manager) opent
// ticket naar klant, beantwoordt en sluit. Status-flow:
//   open (nieuw) → customer_reply (klant antwoordt) → answered (admin antwoordt)
//   → closed. Admin-zien: open + customer_reply = actie nodig.
// ---------------------------------------------------------------------------

type TicketRow struct {
	ID        int64  `json:"id"`
	CustID    int64  `json:"customer_id"`
	CustName  string `json:"customer_name"`
	CustEmail string `json:"customer_email"`
	ServerID  int64  `json:"server_id"`
	Subject   string `json:"subject"`
	Status    string `json:"status"`
	Priority  string `json:"priority"`
	CreatedBy string `json:"created_by"`
	Created   string `json:"created_at"`
	Updated   string `json:"updated_at"`
	Replies   int    `json:"replies"`
}

type TicketReplyRow struct {
	ID     int64  `json:"id"`
	Author string `json:"author"`
	Name   string `json:"author_name"`
	Body   string `json:"body"`
	At     string `json:"created_at"`
}

func ticketStatusOK(s string) bool {
	switch s {
	case "open", "customer_reply", "answered", "closed":
		return true
	}
	return false
}

func ticketPriorOK(s string) bool {
	switch s {
	case "low", "normal", "high":
		return true
	}
	return false
}

// TicketCreate: nieuw ticket (created_by customer|admin).
func (s *Store) TicketCreate(tenantID, custID, serverID int64, subject, priority, createdBy string) (int64, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return 0, errors.New("onderwerp vereist")
	}
	if len(subject) > 200 {
		subject = subject[:200]
	}
	if !ticketPriorOK(priority) {
		priority = "normal"
	}
	if createdBy != "customer" && createdBy != "admin" {
		createdBy = "customer"
	}
	var svID, cID interface{}
	if serverID > 0 {
		svID = serverID
	}
	if custID > 0 {
		cID = custID
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO tickets (tenant_id, customer_id, server_id, subject, priority, created_by)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, tenantID, cID, svID, subject, priority, createdBy).Scan(&id)
	return id, err
}

// TicketReplyAdd.
func (s *Store) TicketReplyAdd(tenantID, ticketID int64, author, authorName, body string) (int64, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return 0, errors.New("bericht vereist")
	}
	if author != "customer" && author != "admin" {
		author = "customer"
	}
	if authorName == "" {
		authorName = author
	}
	newStatus := "customer_reply"
	if author == "admin" {
		newStatus = "answered"
	}
	var id int64
	err := s.db.QueryRow(`WITH t AS (
			UPDATE tickets SET status=CASE WHEN status='closed' THEN 'closed' ELSE $4 END, updated_at=now()
			WHERE id=$2 AND tenant_id=$1 RETURNING id)
		INSERT INTO ticket_replies (ticket_id, author, author_name, body)
		SELECT id, $3, $5, $6 FROM t RETURNING id`,
		tenantID, ticketID, author, newStatus, authorName, body).Scan(&id)
	return id, err
}

// TicketSetStatus (admin): sluiten/heropenen/prioriteit.
func (s *Store) TicketSetStatus(tenantID, ticketID int64, status, priority string) error {
	if status != "" && !ticketStatusOK(status) {
		return errors.New("ongeldige status")
	}
	if priority != "" && !ticketPriorOK(priority) {
		return errors.New("ongeldige prioriteit")
	}
	if status == "" && priority == "" {
		return errors.New("niets te wijzigen")
	}
	_, err := s.dbExec(`UPDATE tickets SET
		status=CASE WHEN $3<>'' THEN $3 ELSE status END,
		priority=CASE WHEN $4<>'' THEN $4 ELSE priority END,
		updated_at=now() WHERE id=$1 AND tenant_id=$2`, ticketID, tenantID, status, priority)
	return err
}

// TicketsList: alle tickets van tenant (admin) — newest eerst.
func (s *Store) TicketsList(tenantID int64) ([]TicketRow, error) {
	rows, err := s.db.Query(`SELECT t.id, COALESCE(t.customer_id,0), COALESCE(c.name,'—'), COALESCE(c.email,''),
		COALESCE(t.server_id,0), t.subject, t.status, t.priority, t.created_by,
		to_char(t.created_at,'DD-MM HH24:MI'), to_char(t.updated_at,'DD-MM HH24:MI'),
		(SELECT COUNT(*) FROM ticket_replies r WHERE r.ticket_id=t.id)
		FROM tickets t LEFT JOIN customers c ON c.id=t.customer_id
		WHERE t.tenant_id=$1 ORDER BY t.updated_at DESC LIMIT 300`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TicketRow{}
	for rows.Next() {
		var t TicketRow
		if err := rows.Scan(&t.ID, &t.CustID, &t.CustName, &t.CustEmail, &t.ServerID, &t.Subject, &t.Status, &t.Priority, &t.CreatedBy, &t.Created, &t.Updated, &t.Replies); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TicketsListOfCustomer: tickets van één klant (portal).
func (s *Store) TicketsListOfCustomer(tenantID, custID int64) ([]TicketRow, error) {
	rows, err := s.db.Query(`SELECT t.id, COALESCE(t.customer_id,0), COALESCE(c.name,'—'), COALESCE(c.email,''),
		COALESCE(t.server_id,0), t.subject, t.status, t.priority, t.created_by,
		to_char(t.created_at,'DD-MM HH24:MI'), to_char(t.updated_at,'DD-MM HH24:MI'),
		(SELECT COUNT(*) FROM ticket_replies r WHERE r.ticket_id=t.id)
		FROM tickets t LEFT JOIN customers c ON c.id=t.customer_id
		WHERE t.tenant_id=$1 AND t.customer_id=$2 ORDER BY t.updated_at DESC LIMIT 100`, tenantID, custID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TicketRow{}
	for rows.Next() {
		var t TicketRow
		if err := rows.Scan(&t.ID, &t.CustID, &t.CustName, &t.CustEmail, &t.ServerID, &t.Subject, &t.Status, &t.Priority, &t.CreatedBy, &t.Created, &t.Updated, &t.Replies); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TicketGet: ticket + replies (tenant-scoped).
func (s *Store) TicketGet(tenantID, ticketID int64) (TicketRow, []TicketReplyRow, error) {
	var t TicketRow
	var cName, cEmail string
	var cid, svID interface{}
	err := s.db.QueryRow(`SELECT t.id, COALESCE(t.customer_id,0), COALESCE(t.server_id,0), t.subject, t.status, t.priority, t.created_by,
		to_char(t.created_at,'DD-MM HH24:MI'), to_char(t.updated_at,'DD-MM HH24:MI'),
		COALESCE(c.name,'—'), COALESCE(c.email,'')
		FROM tickets t LEFT JOIN customers c ON c.id=t.customer_id
		WHERE t.id=$1 AND t.tenant_id=$2`, ticketID, tenantID).
		Scan(&t.ID, &cid, &svID, &t.Subject, &t.Status, &t.Priority, &t.CreatedBy, &t.Created, &t.Updated, &cName, &cEmail)
	if err != nil {
		return t, nil, err
	}
	if v, ok := cid.(int64); ok {
		t.CustID = v
	}
	if v, ok := svID.(int64); ok {
		t.ServerID = v
	}
	t.CustID = t.CustID
	t.CustName, t.CustEmail = cName, cEmail
	rows, err := s.db.Query(`SELECT id, author, COALESCE(author_name,''), body, to_char(created_at,'DD-MM HH24:MI')
		FROM ticket_replies WHERE ticket_id=$1 ORDER BY id`, ticketID)
	if err != nil {
		return t, nil, err
	}
	defer rows.Close()
	reps := []TicketReplyRow{}
	for rows.Next() {
		var r TicketReplyRow
		if err := rows.Scan(&r.ID, &r.Author, &r.Name, &r.Body, &r.At); err != nil {
			return t, nil, err
		}
		reps = append(reps, r)
	}
	return t, reps, rows.Err()
}

// ---------- handlers: admin (IVB Manager) ----------

// handleTickets: GET lijst (+ ?id= detail); POST create/reply/status.
func (s *Server) handleTickets(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
		if q := r.URL.Query().Get("id"); q != "" {
			id, _ := strconv.ParseInt(q, 10, 64)
			t, reps, err := s.store.TicketGet(uc.TenantID, id)
			if err != nil {
				jsonErr(w, http.StatusNotFound, "ticket niet gevonden")
				return
			}
			jsonOK(w, map[string]any{"ticket": t, "replies": reps})
			return
		}
		list, err := s.store.TicketsList(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, err.Error())
			return
		}
		jsonOK(w, map[string]any{"tickets": list})
	case http.MethodPost:
		if !s.csrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF vereist")
			return
		}
		var in struct {
			Action     string `json:"action"`
			ID         int64  `json:"id"`
			CustomerID int64  `json:"customer_id"`
			ServerID   int64  `json:"server_id"`
			Subject    string `json:"subject"`
			Priority   string `json:"priority"`
			Status     string `json:"status"`
			Body       string `json:"body"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		switch in.Action {
		case "create":
			if in.CustomerID <= 0 {
				jsonErr(w, http.StatusBadRequest, "klant vereist — kies naar wie dit ticket gaat")
				return
			}
			if _, err := s.store.CustomerOfTenant(uc.TenantID, in.CustomerID); err != nil {
				jsonErr(w, http.StatusNotFound, "klant niet gevonden")
				return
			}
			id, err := s.store.TicketCreate(uc.TenantID, in.CustomerID, in.ServerID, in.Subject, in.Priority, "admin")
			if err != nil {
				jsonErr(w, http.StatusBadRequest, err.Error())
				return
			}
			if strings.TrimSpace(in.Body) != "" {
				_, _ = s.store.TicketReplyAdd(uc.TenantID, id, "admin", uc.Email, in.Body)
			}
			_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'ticket_create',$3)`,
				uc.TenantID, uc.Email, fmt.Sprintf("ticket %d naar klant %d: %s", id, in.CustomerID, in.Subject))
			jsonOK(w, map[string]any{"ok": true, "id": id})
		case "reply":
			if _, err := s.store.TicketReplyAdd(uc.TenantID, in.ID, "admin", uc.Email, in.Body); err != nil {
				jsonErr(w, http.StatusBadRequest, err.Error())
				return
			}
			_, _ = s.store.dbExec(`INSERT INTO portal_auditlog (tenant_id, actor, action, detail) VALUES ($1,$2,'ticket_reply',$3)`,
				uc.TenantID, uc.Email, fmt.Sprintf("antwoord op ticket %d", in.ID))
			jsonOK(w, map[string]any{"ok": true})
		case "status":
			if err := s.store.TicketSetStatus(uc.TenantID, in.ID, in.Status, in.Priority); err != nil {
				jsonErr(w, http.StatusBadRequest, err.Error())
				return
			}
			jsonOK(w, map[string]any{"ok": true})
		default:
			jsonErr(w, http.StatusBadRequest, "onbekende action")
		}
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET/POST")
	}
}

// ---------- handlers: klantportal ----------

// customerFromPortal: bepaalt klant-id uit portal-sessie (cookie).
func (s *Server) customerFromPortal(r *http.Request) (int64, int64, bool) {
	tenantID, custID, err := s.portalAuth(r)
	if err != nil || custID == 0 {
		return 0, 0, false
	}
	return custID, tenantID, true
}

// handlePortalTickets: GET lijst/detail; POST create/reply (klant-kant).
func (s *Server) handlePortalTickets(w http.ResponseWriter, r *http.Request) {
	custID, tenantID, ok := s.customerFromPortal(r)
	if !ok {
		jsonErr(w, http.StatusUnauthorized, "niet ingelogd")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if q := r.URL.Query().Get("id"); q != "" {
			id, _ := strconv.ParseInt(q, 10, 64)
			t, reps, err := s.store.TicketGet(tenantID, id)
			if err != nil || t.CustID != custID {
				jsonErr(w, http.StatusNotFound, "ticket niet gevonden")
				return
			}
			jsonOK(w, map[string]any{"ticket": t, "replies": reps})
			return
		}
		list, err := s.store.TicketsListOfCustomer(tenantID, custID)
		if err != nil {
			jsonErr(w, 500, err.Error())
			return
		}
		jsonOK(w, map[string]any{"tickets": list})
	case http.MethodPost:
		if !s.portalCsrfCheck(r) {
			jsonErr(w, http.StatusForbidden, "CSRF vereist")
			return
		}
		var in struct {
			Action   string `json:"action"`
			ID       int64  `json:"id"`
			Subject  string `json:"subject"`
			Priority string `json:"priority"`
			Body     string `json:"body"`
			ServerID int64  `json:"server_id"`
		}
		if err := readJSON(r, &in); err != nil {
			jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
			return
		}
		switch in.Action {
		case "create":
			id, err := s.store.TicketCreate(tenantID, custID, in.ServerID, in.Subject, in.Priority, "customer")
			if err != nil {
				jsonErr(w, http.StatusBadRequest, err.Error())
				return
			}
			if strings.TrimSpace(in.Body) != "" {
				_, _ = s.store.TicketReplyAdd(tenantID, id, "customer", "", in.Body)
			}
			jsonOK(w, map[string]any{"ok": true, "id": id})
		case "reply":
			// eigen-ticket check
			t, _, err := s.store.TicketGet(tenantID, in.ID)
			if err != nil || t.CustID != custID {
				jsonErr(w, http.StatusNotFound, "ticket niet gevonden")
				return
			}
			if _, err := s.store.TicketReplyAdd(tenantID, in.ID, "customer", "", in.Body); err != nil {
				jsonErr(w, http.StatusBadRequest, err.Error())
				return
			}
			jsonOK(w, map[string]any{"ok": true})
		default:
			jsonErr(w, http.StatusBadRequest, "onbekende action")
		}
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "GET/POST")
	}
}

var _ = time.Now

// CustomerByEmailAnyTenant: zoek klant over alle tenants (fallback wanneer het
// portaal-domein bij meerdere tenants gebruikt wordt).
func (s *Store) CustomerByEmailAnyTenant(email string) (PortalCustomer, string, error) {
	if email == "" {
		return PortalCustomer{}, "", errors.New("leeg e-mailadres")
	}
	rows, err := s.db.Query(`SELECT id, tenant_id, email, COALESCE(name,''), COALESCE(company,''), COALESCE(status,'active'), password_hash
		FROM customers WHERE lower(email)=lower($1) ORDER BY id LIMIT 2`, email)
	if err != nil {
		return PortalCustomer{}, "", err
	}
	defer rows.Close()
	returned := 0
	var out PortalCustomer
	var hash string
	for rows.Next() {
		var c PortalCustomer
		if err := rows.Scan(&c.ID, &c.TenantID, &c.Email, &c.Name, &c.Company, &c.Status, &hash); err != nil {
			return PortalCustomer{}, "", err
		}
		out = c
		returned++
	}
	if returned != 1 {
		return PortalCustomer{}, "", errors.New("niet gevonden of dubbel")
	}
	return out, hash, nil
}
