package main

import (
	"net/http"
	"strconv"
)

// ---------- VPS-plans (pakketten) ----------

type VpsPlan struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Cores    int     `json:"cores"`
	MemoryMB int     `json:"memory_mb"`
	DiskGB   int     `json:"disk_gb"`
	PriceEUR float64 `json:"price_eur"`
	Active   bool    `json:"active"`
}

func (st *Store) VpsPlansList(tenantID int64) ([]VpsPlan, error) {
	rows, err := st.db.Query(`SELECT id, name, cores, memory_mb, disk_gb, COALESCE(price_eur,0)::float8, active FROM vps_plans WHERE tenant_id=$1 ORDER BY id`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VpsPlan{}
	for rows.Next() {
		var p VpsPlan
		if err := rows.Scan(&p.ID, &p.Name, &p.Cores, &p.MemoryMB, &p.DiskGB, &p.PriceEUR, &p.Active); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (st *Store) VpsPlanAdd(tenantID int64, name string, cores, memMB, diskGB int, price float64) (int64, error) {
	var id int64
	err := st.db.QueryRow(`INSERT INTO vps_plans (tenant_id, name, cores, memory_mb, disk_gb, price_eur) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		tenantID, name, cores, memMB, diskGB, price).Scan(&id)
	return id, err
}

func (st *Store) VpsPlanDelete(tenantID, id int64) error {
	_, err := st.dbExec(`DELETE FROM vps_plans WHERE tenant_id=$1 AND id=$2`, tenantID, id)
	return err
}

func (s *Server) handleVpsPlans(w http.ResponseWriter, r *http.Request) {
	uc := authRequired(s, w, r)
	if uc == nil {
		return
	}
	if r.Method == http.MethodGet {
		plans, err := s.store.VpsPlansList(uc.TenantID)
		if err != nil {
			jsonErr(w, 500, err.Error())
			return
		}
		jsonOK(w, map[string]any{"plans": plans})
		return
	}
	if !s.csrfCheck(r) {
		jsonErr(w, http.StatusForbidden, "CSRF vereist")
		return
	}
	var in struct {
		Action   string  `json:"action"`
		ID       int64   `json:"id"`
		Name     string  `json:"name"`
		Cores    int     `json:"cores"`
		MemoryMB int     `json:"memory_mb"`
		DiskGB   int     `json:"disk_gb"`
		PriceEUR float64 `json:"price_eur"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "ongeldige JSON")
		return
	}
	switch in.Action {
	case "add":
		if in.Name == "" || in.Cores < 1 || in.MemoryMB < 128 || in.DiskGB < 5 {
			jsonErr(w, http.StatusBadRequest, "naam/cores/ram/disk verplicht")
			return
		}
		id, err := s.store.VpsPlanAdd(uc.TenantID, in.Name, in.Cores, in.MemoryMB, in.DiskGB, in.PriceEUR)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "id": id})
	case "delete":
		if err := s.store.VpsPlanDelete(uc.TenantID, in.ID); err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	default:
		jsonErr(w, http.StatusBadRequest, "onbekende actie "+strconv.Quote(in.Action))
	}
}
