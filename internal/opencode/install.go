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

	"github.com/kotuke/syntha/internal/engines/splash"
	"github.com/kotuke/syntha/internal/panel/icons"
)

//go:embed gui/* server.mjs package.json brands/*
var gui embed.FS

const helperName = "splash-control"

func Bundle(configDir string, binary []byte) (map[string][]byte, error) {
	helper := filepath.Join(configDir, "plugins", "splash", helperName)
	logo := splash.New().Info().Logo
	url := func(b []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b) }
	logos := map[string][2]string{"splash": {url(logo.Light), url(logo.Dark)}}
	brands := make(map[string][2]string)
	for _, brand := range []string{"meta", "qwen", "gemma", "deepseek", "mistral", "microsoft"} {
		var pair [2]string
		for i, suffix := range []string{"-color", ""} {
			svg, err := gui.ReadFile("brands/" + brand + suffix + ".svg")
			if err != nil {
				return nil, err
			}
			// Standalone SVGs have no CSS font size or inherited text color.
			svg = bytes.ReplaceAll(svg, []byte(`"1em"`), []byte(`"72"`))
			pair[i] = string(bytes.ReplaceAll(svg, []byte("currentColor"), []byte("#ffffff")))
		}
		brands[brand] = pair
	}
	config, err := json.Marshal(map[string]any{"helper": helper, "logos": logos, "brands": brands})
	if err != nil {
		return nil, err
	}
	license, err := gui.ReadFile("brands/LICENSE")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{helperName: binary, "LICENSE-LobeHub.txt": license}
	for _, path := range []string{"gui/plugin.toml", "gui/init.js", "package.json", "server.mjs"} {
		b, err := gui.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if path == "server.mjs" {
			address, err := json.Marshal(SocketPath(helper))
			if err != nil {
				return nil, err
			}
			b = bytes.Replace(b, []byte("/*SOCKET*/null"), address, 1)
		}
		files[filepath.Base(path)] = bytes.Replace(b, []byte("/*CONFIG*/null"), config, 1)
	}
	for _, name := range []string{"player-play-filled", "player-stop-filled", "chevron-down", "check"} {
		b, err := icons.Plugin.ReadFile(name + ".svg")
		if err != nil {
			return nil, err
		}
		files["icons/"+name+".svg"] = b
	}
	return files, nil
}

// Older desktop builds must not overwrite a standalone installation.
const stamp = ".splash"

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
	dest := filepath.Join(parent, "splash")
	source := dest
	_, err := os.Lstat(source)
	// Upgrade the old package only after verifying its complete file digest.
	// Uninstall must never touch another plugin in the previous location.
	if files != nil && errors.Is(err, os.ErrNotExist) {
		source = filepath.Join(parent, "syntha")
		_, err = os.Lstat(source)
	}
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !exists && files == nil {
		return nil
	}
	if exists {
		conflict := fmt.Errorf("keep existing files: move %s aside first", source)
		old := map[string][]byte{}
		err := filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name, err := filepath.Rel(source, path)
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
			if err != nil || info.Size() > 64<<20 || (name != helperName && info.Size() > 2<<20) {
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
		if hash == "" && source != dest {
			hash = string(old[".syntha"])
			delete(old, ".syntha")
		}
		if hash != digest(old) {
			return conflict
		}
		if source == dest && files != nil && hash == digest(files) {
			return nil
		}
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(config, ".splash-")
	if err != nil {
		return err
	}
	defer func() {
		if tmp != "" {
			os.RemoveAll(tmp)
		}
	}()
	stage := filepath.Join(tmp, "new")
	if files != nil {
		if err := os.MkdirAll(filepath.Join(stage, "icons"), 0700); err != nil {
			return err
		}
		for name, b := range files {
			mode := fs.FileMode(0600)
			if name == helperName {
				mode = 0700
			}
			if err := os.WriteFile(filepath.Join(stage, name), b, mode); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(stage, stamp), []byte(digest(files)), 0600); err != nil {
			return err
		}
	}
	backup := filepath.Join(tmp, "old")
	if exists {
		if err := os.Rename(source, backup); err != nil {
			return err
		}
	}
	if files == nil {
		return nil
	}
	if err := os.Rename(stage, dest); err != nil {
		if exists {
			if restore := os.Rename(backup, source); restore != nil {
				tmp = "" // Preserve the backup if rollback failed.
				return errors.Join(err, fmt.Errorf("restore %s from %s: %w", source, backup, restore))
			}
		}
		return err
	}
	return nil
}
