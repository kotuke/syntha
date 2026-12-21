package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/kotuke/syntha/internal/opencode"
)

// The installer is also the executable shipped with the plugin. No Go
// toolchain or source checkout is needed at runtime.
func install(args []string) {
	if len(args) != 1 || (args[0] != "install" && args[0] != "uninstall") {
		log.Fatal("usage: splash-control [install|uninstall]")
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal(err)
		}
		base = filepath.Join(home, ".config")
	}
	config := filepath.Join(base, "opencode")
	var files map[string][]byte
	if args[0] == "install" {
		// The provider connects by absolute path from a shared Node process;
		// unlike the native helper it cannot change its working directory.
		if len(opencode.SocketPath(filepath.Join(config, "plugins", "splash", "splash-control"))) >= 104 {
			log.Fatal("OpenCode config path too long for a macOS socket; use a shorter XDG_CONFIG_HOME")
		}
		exe, err := os.Executable()
		if err != nil {
			log.Fatal(err)
		}
		binary, err := os.ReadFile(exe)
		if err != nil {
			log.Fatal(err)
		}
		files, err = opencode.Bundle(config, binary)
		if err != nil {
			log.Fatal(err)
		}
	}
	if err := opencode.Install(config, files); err != nil {
		log.Fatal(err)
	}
}
