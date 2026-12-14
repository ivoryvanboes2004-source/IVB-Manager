package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func randToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto rand: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func hashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hmacHex(secret, s string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(s))
	return hex.EncodeToString(mac.Sum(nil))
}

var sealKey = []byte(envDef("NODELANE_SEAL_KEY", "nodelane-dev-seal-key"))

func seal(plain string) string {
	return "s1$" + hmacHex(string(sealKey), plain) + "$" + hex.EncodeToString([]byte(plain))
}

func unseal(s string) string {
	parts := strings.SplitN(s, "$", 3)
	if len(parts) != 3 || parts[0] != "s1" {
		return ""
	}
	b, err := hex.DecodeString(parts[2])
	if err != nil {
		return ""
	}
	return string(b)
}

func runCmd(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return out, fmt.Errorf("%s: timeout na %s", name, timeout)
	}
	return out, err
}

func validHost(h string) bool {
	h = strings.TrimSpace(h)
	if h == "" || len(h) > 253 {
		return false
	}
	if strings.ContainsAny(h, "/ ") {
		return false
	}
	host := h
	if i := strings.LastIndex(h, ":"); i > 0 {
		host = h[:i]
		for _, r := range h[i+1:] {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	if host == "localhost" || host == "127.0.0.1" {
		return false
	}
	return validDomainStr(host) || looksLikeIP(host)
}

func validDomainStr(d string) bool {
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

func looksLikeIP(h string) bool {
	parts := strings.Split(h, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 3 {
			return false
		}
		n := 0
		for _, r := range p {
			if r < '0' || r > '9' {
				return false
			}
			n = n*10 + int(r-'0')
		}
		if n > 255 {
			return false
		}
	}
	return true
}

func isPrivateIP(ip string) bool {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return false
	}
	n := make([]int, 4)
	for i, p := range parts {
		n[i] = 0
		for _, r := range p {
			n[i] = n[i]*10 + int(r-'0')
		}
	}
	a, b := n[0], n[1]
	return a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168)
}
