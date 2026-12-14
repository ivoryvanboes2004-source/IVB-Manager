package main

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"strconv"
	"strings"

	"crypto/sha256"
	"golang.org/x/crypto/pbkdf2"
)

const (
	pbkdf2Iter   = 210000
	pbkdf2KeyLen = 32
)

func pbkdf2Key(pw, salt string) string { return pbkdf2KeyIter(pw, salt, pbkdf2Iter) }

func pbkdf2KeyIter(pw, salt string, iter int) string {
	return base64.RawStdEncoding.EncodeToString(pbkdf2.Key([]byte(pw), []byte(salt), iter, pbkdf2KeyLen, sha256.New))
}

func parseInt(s string) int { n, _ := strconv.Atoi(s); return n }

func getEnvDefault(k, d string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return d
}

func hexy(b []byte) string { return hex.EncodeToString(b) }
