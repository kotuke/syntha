package opencode

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStandaloneUpgrade(t *testing.T) {
	config := t.TempDir()
	dir := filepath.Join(config, "plugins", "splash")
	previous := filepath.Join(config, "plugins", "syntha")
	legacy := map[string][]byte{"init.js": []byte("legacy")}
	if err := Install(config, legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, stamp), filepath.Join(dir, ".syntha")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, previous); err != nil {
		t.Fatal(err)
	}
	files, err := Bundle(config, make([]byte, 3<<20))
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(dir, "splash-control")
	var configData struct {
		Brands map[string][2]string
	}
	_, embedded, ok := bytes.Cut(files["init.js"], []byte("const config = "))
	line, _, _ := bytes.Cut(embedded, []byte("\n"))
	if !ok || json.Unmarshal(line, &configData) != nil || len(configData.Brands) != 6 {
		t.Fatal("missing embedded brand icons")
	}
	for brand, pair := range configData.Brands {
		if !bytes.Contains([]byte(pair[0]), []byte("<svg")) || !bytes.Contains([]byte(pair[1]), []byte("#ffffff")) {
			t.Fatalf("missing color or white icon for %s", brand)
		}
	}
	if !bytes.Contains(files["init.js"], []byte(helper)) ||
		!bytes.Contains(files["server.mjs"], []byte(filepath.Join(config, ".splash-run", "control.sock"))) {
		t.Fatal("missing standalone helper or provider address")
	}
	for _, file := range []string{"init.js", "server.mjs"} {
		for _, forbidden := range []string{"ru.kotuke.syntha", "SYNTHA_API_KEY", "llamacpp", "/usr/bin/nc"} {
			if bytes.Contains(files[file], []byte(forbidden)) {
				t.Fatalf("%s includes %s", file, forbidden)
			}
		}
	}
	for range 2 {
		if err := Install(config, files); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(previous); !os.IsNotExist(err) {
			t.Fatal("old plugin still installed")
		}
	}
	if info, err := os.Stat(helper); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("expected private executable: %v %v", info, err)
	}
	if err := Install(config, nil); err != nil {
		t.Fatal(err)
	}
}
