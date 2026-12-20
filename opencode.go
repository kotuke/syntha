package main

import (
	"embed"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/opencode"
	"github.com/kotuke/syntha/internal/settings"
)

//go:embed internal/panel/icons/player-*-filled.svg internal/panel/icons/chevron-down.svg internal/panel/icons/check.svg internal/panel/icons/external-link.svg
var desktopIcons embed.FS

// Owned by the main thread. Only the command handler runs off-thread.
type desktopIntegration struct {
	config, socket string
	control        opencode.Control
	engines        []engine.Engine
	stop           func()
}

func (a *app) initDesktop(engines []engine.Engine) {
	home, err := os.UserHomeDir()
	if err != nil || a.path == "" {
		return
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(home, ".config")
	}
	handle := a.openCodeControl(engines)
	a.desktop = desktopIntegration{
		config:  filepath.Join(config, "opencode"),
		socket:  filepath.Join(filepath.Dir(a.path), "opencode", "control.sock"),
		engines: engines,
		control: func(action, key string) (any, error) {
			if action == "manage" {
				a.win.Update(func() {
					if !a.quitting.Load() {
						a.open()
					}
				})
				return nil, nil
			}
			return handle(action, key)
		},
	}
	if a.st.OpenCodePlugin {
		if err := a.desktop.enable(true); err != nil {
			a.pluginError(err)
			a.update(func(s *settings.Settings) { s.OpenCodePlugin = false })
			a.panel.SetPrefs(a.prefs())
		}
	}
}

func (a *app) pluginError(err error) {
	log.Printf("OpenCode: %v", err)
	go mygo.Dialog.Message(mygo.MessageOptions{Message: "Syntha · OpenCode Desktop", Detail: err.Error()})
}

func (d *desktopIntegration) close() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
}

func (d *desktopIntegration) enable(on bool) error {
	if d.config == "" {
		return errors.New("Syntha profile unavailable")
	}
	if !on {
		d.close()
		return opencode.Install(d.config, nil)
	}
	if d.stop != nil {
		return nil
	}
	icons, err := fs.Sub(desktopIcons, "internal/panel")
	if err != nil {
		return err
	}
	files, err := opencode.Bundle(d.socket, d.engines, icons)
	if err != nil {
		return err
	}
	stop, err := opencode.Listen(d.socket, d.control)
	if err != nil {
		return err
	}
	if err = opencode.Install(d.config, files); err != nil {
		stop()
		return err
	}
	d.stop = stop
	return nil
}
