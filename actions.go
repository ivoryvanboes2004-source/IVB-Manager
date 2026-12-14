package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const ProductName = "IVB Manager"
const Version = "0.1.0"

var _ = time.Now

// ---------- password hashing (PBKDF2 via stdlib pbkdf2 from x/crypto) ----------

func hashPassword(pw string) (string, error) {
	if len(pw) < 8 {
		return "", errors.New("wachtwoord te kort")
	}
	salt := randToken(16)
	enc := pbkdf2Key(pw, salt)
	return fmt.Sprintf("pbkdf2$%d$%s$%s", pbkdf2Iter, salt, enc), nil
}

func checkPassword(stored, pw string) bool {
	parts := splitN4(stored)
	if len(parts) != 4 || parts[0] != "pbkdf2" {
		return false
	}
	iter, salt, enc := parseInt(parts[1]), parts[2], parts[3]
	calc := pbkdf2KeyIter(pw, salt, iter)
	return ctEqual(calc, enc)
}

// ---------- server actions (proxmox-backed) ----------

func (s *Server) doServerAction(tenantID, serverID int64, action string) (map[string]any, error) {
	sv, err := s.store.ServerOfTenant(tenantID, serverID)
	if err != nil {
		return nil, errors.New("server niet gevonden")
	}
	name, host, tokenID, secret, err := s.store.NodeSecret(tenantID, sv.NodeID)
	if err != nil {
		return nil, errors.New("node niet gevonden (sync eerst)")
	}
	pve := NewProxmoxClient(host, tokenID, secret)

	member := sv.PveMember
	if member == "" {
		member = name
	}
	switch action {
	case "start":
		err = pve.VMStart(member, sv.VmID)
	case "stop":
		err = pve.VMStop(member, sv.VmID)
	case "shutdown":
		err = pve.VMShutdown(member, sv.VmID)
	case "reboot":
		err = pve.VMReboot(member, sv.VmID)
	default:
		return nil, errors.New("onbekende actie")
	}
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, fmt.Errorf("proxmox: %w", err)
	}
	// optimistic status update; next sync corrects if needed
	_ = s.store.ServerSetStatus(tenantID, serverID, mapStatus(action))
	return map[string]any{"ok": true, "action": action, "vmid": sv.VmID}, nil
}

func mapStatus(action string) string {
	switch action {
	case "start", "reboot":
		return "running"
	case "stop", "shutdown":
		return "stopped"
	}
	return "unknown"
}

func splitN4(s string) []string {
	parts := strings.Split(s, "$")
	return parts
}
