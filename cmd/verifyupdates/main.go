// Command verifyupdates checks the merged release assets before publication.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

type asset struct {
	URL       string
	Size      int64
	Signature []byte
}

type manifest struct {
	asset
	Version string
	Notes   string
	Deltas  []asset
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: verifyupdates VERSION DIRECTORY")
	}
	var config struct {
		Updates struct {
			GitHub    string
			PublicKey []byte
		}
	}
	if err := readJSON("mygo.json", &config); err != nil {
		log.Fatal(err)
	}
	version, dir := os.Args[1], os.Args[2]
	base := "https://github.com/" + config.Updates.GitHub + "/releases/download/v" + version + "/"
	for _, target := range []string{"darwin-universal", "windows-amd64"} {
		if err := verify(dir, target, version, base, config.Updates.PublicKey); err != nil {
			log.Fatalf("%s: %v", target, err)
		}
	}
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func verify(dir, target, version, base string, key ed25519.PublicKey) error {
	var m manifest
	if err := readJSON(filepath.Join(dir, "update-"+target+".json"), &m); err != nil {
		return err
	}
	if len(key) != ed25519.PublicKeySize || m.Version != version || strings.TrimSpace(m.Notes) == "" {
		return fmt.Errorf("invalid public key, version or release notes")
	}
	if m.URL != base+"gearflow-"+version+"-"+target+".tar.gz" {
		return fmt.Errorf("unexpected archive URL %q", m.URL)
	}
	for i, a := range append([]asset{m.asset}, m.Deltas...) {
		name := filepath.Base(a.URL)
		if a.URL != base+name || (i > 0 && !strings.HasSuffix(name, "-"+target+".delta")) {
			return fmt.Errorf("unexpected asset URL %q", a.URL)
		}
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		if n == 0 || n != a.Size || !ed25519.Verify(key, h.Sum(nil), a.Signature) {
			return fmt.Errorf("invalid size or signature for %s", name)
		}
	}
	return nil
}
