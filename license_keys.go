package main

import (
	"crypto/rand"
	"database/sql"
	"fmt"
	"log"
	"net"
)

// mkLicenseKeys creates N license keys and prints them once.
func (s *Store) mkLicenseKeys(n int) error {
	for i := 0; i < n; i++ {
		key, err := newLicenseKey()
		if err != nil {
			return err
		}
		var id int64
		if err := s.db.QueryRow(`INSERT INTO license_keys (key) VALUES ($1) RETURNING id`, "nl_lic_"+key).Scan(&id); err != nil {
			return err
		}
		fmt.Printf("nl_lic_%s\n", key)
		_ = id
	}
	log.Printf("%d licenties aangemaakt", n)
	return nil
}

func newLicenseKey() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hexy(b), nil
}

// primaryMAC returns the MAC of the first non-loopback interface (for instance fingerprints).
func primaryMAC() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		if len(iface.HardwareAddr) > 0 {
			return iface.HardwareAddr.String(), nil
		}
	}
	return "", sql.ErrNoRows
}
