package main

import "testing"

func TestSealRoundtrip(t *testing.T) {
	if got := unseal(seal("abc123")); got != "abc123" {
		t.Fatalf("roundtrip faalde: %q", got)
	}
}
