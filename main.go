package main

import (
	"crypto/rand" //nolint:gosec // session tokens only
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"

	"crypto/sha256"
	"golang.org/x/crypto/pbkdf2"
)

func pbkdf2Bytes(pw, salt []byte, iter, keyLen int) []byte {
	return pbkdf2.Key(pw, salt, iter, keyLen, sha256.New)
}

//go:embed schema.sql
var schemaEmbed embed.FS

var _ = schemaEmbed

func main() {
	var (
		addr       = flag.String("addr", envDef("NODELANE_ADDR", ":8080"), "listen address")
		dsn        = flag.String("dsn", envDef("NODELANE_DSN", ""), "postgres DSN (postgres://user:pass@host/db)")
		publicHost = flag.String("host", envDef("NODELANE_PUBLIC_HOST", ""), "public hostname (CSRF cookie host check)")
		licURL     = flag.String("license-server", envDef("NODELANE_LICENSE_SERVER", "https://lic.nodelane.dev"), "license server base URL")
		roleFlag   = flag.String("role", envDef("NODELANE_ROLE", "panel"), "panel|license")
		initSchema = flag.Bool("init-schema", false, "apply schema.sql and exit")
		mkLicense  = flag.Int("mk-license", 0, "create N pay-per-node license keys and print them (license role)")
	)
	flag.Parse()

	store, err := OpenStore(*dsn)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer func() { _ = store.Close() }()

	if *initSchema {
		b, err := schemaEmbed.ReadFile("schema.sql")
		if err != nil {
			log.Fatalf("schema embedded: %v", err)
		}
		if _, err := store.db.Exec(string(b)); err != nil {
			log.Fatalf("schema: %v", err)
		}
		fmt.Println("schema toegepast ✔")
		return
	}

	switch *roleFlag {
	case "license":
		if *mkLicense > 0 {
			if err := store.mkLicenseKeys(*mkLicense); err != nil {
				log.Fatalf("mk-license: %v", err)
			}
			return
		}
		srv := NewServer(store, *publicHost, *licURL)
		fmt.Printf("IVB Manager licentieserver op %s (v%s)\n", *addr, Version)
		log.Fatal(srv.Start(*addr))
	default: // panel
		srv := NewServer(store, *publicHost, *licURL)
		// optional auto-activate on boot
		if key := os.Getenv("NODELANE_LICENSE_KEY"); key != "" {
			lc := &LicenseClient{ServerURL: *licURL, http: clientHTTP}
			instance := hostFingerprint()
			if res, err := lc.Activate(key, instance); err == nil {
				if ik, _ := res["instance_key"].(string); ik != "" {
					_ = os.Setenv("NODELANE_INSTANCE_KEY", ik)
					fmt.Println("licentie geactiveerd ✔")
				}
			} else {
				fmt.Println("licentie-activering mislukt (doorstart in grace):", err)
			}
		}
		srv.startAutoSync()
		fmt.Printf("IVB Manager panel op %s (v%s)\n", *addr, Version)
		log.Fatal(srv.Start(*addr))
	}
}

func envDef(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func hostFingerprint() string {
	hn, _ := os.Hostname()
	if mac, err := primaryMAC(); err == nil && mac != "" {
		return hmacHex(licenseSecret(), hn+"|"+mac)
	}
	return hmacHex(licenseSecret(), hn)
}

func mkLicenseKeysOn(store *Store) {} // placeholder to keep imports tidy

var _ = fs.Sub
var _ = http.StatusOK
var _ = rand.Read
