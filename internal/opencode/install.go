package opencode

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/kotuke/syntha/internal/engine"
)

//go:embed gui/* server.mjs package.json
var gui embed.FS

// Bundle uses the same logos and Tabler assets as the native panel.
func Bundle(socket string, engines []engine.Engine, icons fs.FS) (map[string][]byte, error) {
	logos := make(map[string][2]string)
	for _, e := range engines {
		info := e.Info()
		mime := "image/svg+xml"
		if info.Logo.Kind == engine.LogoPNG {
			mime = "image/png"
		}
		url := func(b []byte) string { return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b) }
		logos[info.ID] = [2]string{url(info.Logo.Light), url(info.Logo.Dark)}
	}
	config, err := json.Marshal(map[string]any{"socket": socket, "logos": logos})
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, path := range []string{"gui/plugin.toml", "gui/init.js", "package.json", "server.mjs"} {
		b, err := gui.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if path == "server.mjs" {
			address, err := json.Marshal(socket)
			if err != nil {
				return nil, err
			}
			b = bytes.Replace(b, []byte("/*SOCKET*/null"), address, 1)
		}
		files[filepath.Base(path)] = bytes.Replace(b, []byte("/*CONFIG*/null"), config, 1)
	}
	for _, name := range []string{"player-play-filled", "player-stop-filled", "chevron-down", "check", "external-link"} {
		path := "icons/" + name + ".svg"
		b, err := fs.ReadFile(icons, path)
		if err != nil {
			return nil, err
		}
		files[path] = b
	}
	return files, nil
}

const stamp = ".syntha"

func digest(files map[string][]byte) string {
	var paths []string
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, path := range paths {
		fmt.Fprintf(h, "%s\x00%x\n", path, sha256.Sum256(files[path]))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Install publishes the complete directory or removes our unmodified
// copy (files == nil). Never replace a user's own plugin or local edits.
func Install(config string, files map[string][]byte) error {
	parent := filepath.Join(config, "plugins")
	dest := filepath.Join(parent, "syntha")
	_, err := os.Lstat(dest)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !exists && files == nil {
		return nil
	}
	if exists {
		conflict := fmt.Errorf("keep existing files: move %s aside first", dest)
		old := map[string][]byte{}
		err := filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name, err := filepath.Rel(dest, path)
			if err != nil {
				return err
			}
			if d.IsDir() && (name == "." || name == "icons") {
				return nil
			}
			if !d.Type().IsRegular() {
				return conflict
			}
			info, err := d.Info()
			if err != nil || info.Size() > 2<<20 {
				return conflict
			}
			old[name], err = os.ReadFile(path)
			return err
		})
		if err != nil {
			return err
		}
		hash := string(old[stamp])
		delete(old, stamp)
		if hash != digest(old) {
			return conflict
		}
		if files != nil && hash == digest(files) {
			return nil
		}
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(config, ".syntha-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	stage := filepath.Join(tmp, "new")
	if files != nil {
		if err := os.MkdirAll(filepath.Join(stage, "icons"), 0700); err != nil {
			return err
		}
		for name, b := range files {
			if err := os.WriteFile(filepath.Join(stage, name), b, 0600); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(stage, stamp), []byte(digest(files)), 0600); err != nil {
			return err
		}
	}
	backup := filepath.Join(tmp, "old")
	if exists {
		if err := os.Rename(dest, backup); err != nil {
			return err
		}
	}
	if files == nil {
		return nil
	}
	if err := os.Rename(stage, dest); err != nil {
		if exists {
			return errors.Join(err, os.Rename(backup, dest))
		}
		return err
	}
	return nil
}
