package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSignedAssets(t *testing.T) {
	dir := t.TempDir()
	const base = "https://example.org/releases/download/v1.2.3/"
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	signed := func(name string) asset {
		data := []byte(name)
		write(name, data)
		sum := sha256.Sum256(data)
		return asset{URL: base + name, Size: int64(len(data)), Signature: ed25519.Sign(priv, sum[:])}
	}
	m := manifest{Version: "1.2.3", Notes: "Release", asset: signed("gearflow-1.2.3-windows-amd64.tar.gz"), Deltas: []asset{signed("from-1.1.0-windows-amd64.delta")}}
	check := func() error {
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		write("update-windows-amd64.json", data)
		return verify(dir, "windows-amd64", "1.2.3", base, pub)
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	m.Version = "1.2.4"
	if check() == nil {
		t.Fatal("accepted stale manifest")
	}
	m.Version = "1.2.3"
	m.Deltas[0].Signature[0] ^= 1
	if check() == nil {
		t.Fatal("accepted invalid delta signature")
	}
	m.Deltas = nil
	if err := check(); err != nil {
		t.Fatal(err)
	}
	m.Signature[0] ^= 1
	if check() == nil {
		t.Fatal("accepted invalid archive signature")
	}
}
