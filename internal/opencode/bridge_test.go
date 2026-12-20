package opencode

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBridge(t *testing.T) {
	// A test runner's TempDir may already exceed the Unix socket path limit.
	dir, err := os.MkdirTemp(".", "bridge-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "control.sock")
	stop, err := Listen(path, func(action, key string) (any, error) {
		switch action {
		case "status":
			return "ready", nil
		case "start":
			return nil, errors.New("unavailable")
		}
		return "unexpected", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	out := json.NewEncoder(c)
	in := bufio.NewReader(c)
	for _, tc := range []struct{ action, want string }{
		{"status", `{"action":"status","data":"ready"}`},
		{"start", `{"action":"start","error":"unavailable"}`},
		{"install", ""},
	} {
		if err := out.Encode(request{Action: tc.action}); err != nil {
			t.Fatal(err)
		}
		line, err := in.ReadString('\n')
		if tc.want == "" {
			if err == nil || line != "" {
				t.Fatal("accepted an unsupported operation")
			}
		} else if err != nil || line != tc.want+"\n" {
			t.Fatalf("%q: %v", line, err)
		}
	}
	c2, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	stop()
	c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c2.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
		t.Fatal("connection survived disable")
	}
}

func TestInstall(t *testing.T) {
	config := t.TempDir()
	files := map[string][]byte{"init.js": []byte("original"), "icons/test.svg": []byte("icon")}
	path := filepath.Join(config, "plugins", "syntha", "init.js")
	for _, version := range []string{"first", "first", "next"} {
		files["init.js"] = []byte(version)
		if err := Install(config, files); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != version {
			t.Fatalf("%s: %v", got, err)
		}
	}
	if err := Install(config, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("plugin left behind")
	}
	if err := Install(config, files); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("custom"), 0600); err != nil {
		t.Fatal(err)
	}
	if Install(config, files) == nil || Install(config, nil) == nil {
		t.Fatal("accepted edited plugin")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "custom" {
		t.Fatal("lost user file")
	}
}
