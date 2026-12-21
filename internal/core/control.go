package core

import (
	"context"
	"errors"
	"slices"

	"github.com/kotuke/syntha/internal/engine"
)

// ServerState omits logs, credentials and model inventories. Active always
// describes our process, even when the panel has selected its successor.
type ServerState struct {
	Active, Selected ModelKey
	Phase            Phase
	LoadStage        engine.LoadStage
	Busy             bool
	Failure          engine.FailureKind
	// Endpoint describes only a server we own and can serve requests on.
	Endpoint *Endpoint
}

type Endpoint struct {
	Generation, Port int
	Name, Variant    string
	RequiresKey      bool
}

func (s *Supervisor) ServerState() ServerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.eng.Info().ID
	state := ServerState{
		Selected:  ModelKey{id, s.settings.Model},
		Phase:     s.phase,
		LoadStage: s.loadStage,
		Busy:      s.closed || s.busyLocked() || s.dl != "",
		Failure:   s.failure.Kind,
	}
	if s.proc != nil {
		state.Active = ModelKey{id, s.runCfg.Model}
		if s.phase.Served() && s.phase != PhaseExternal && !s.stopReq && !s.closed && s.dl == "" {
			end := &Endpoint{Generation: s.gen, Port: s.runCfg.Port, RequiresKey: s.runCfg.APIKey != ""}
			for _, m := range s.models {
				if m.ID == s.runCfg.Model {
					end.Name, end.Variant = m.Name, m.Variant
					break
				}
			}
			state.Endpoint = end
		}
	}
	return state
}

var errServerBusy = errors.New("Syntha is busy or another server is running")

// StopLocal checks ownership and identity on the worker, in the same
// critical section as the signal. Never cancel a pending panel restart.
func (s *Supervisor) StopLocal(key ModelKey) error {
	var stopped bool
	if !s.doWait(func() {
		s.mu.Lock()
		if !s.closed && !s.busyLocked() && s.proc != nil && !s.stopReq && !s.restartAfter &&
			s.dl == "" && key.Model != "" && key.Engine == s.eng.Info().ID && key.Model == s.runCfg.Model {
			s.stopLocked(false)
			stopped = true
		}
		s.mu.Unlock()
		s.notify()
	}) || !stopped {
		return errors.New("Syntha is not running this model or is busy")
	}
	return nil
}

func (s *Supervisor) canSelectLocked() bool {
	if s.closed || s.busyLocked() || s.proc != nil || s.dl != "" || s.external != nil {
		return false
	}
	switch s.phase {
	case PhaseStopped, PhaseError, PhaseNotInstalled, PhaseNoInstaller, PhaseInstallFailed:
		return true
	}
	return false
}

// StartLocal selects an installed model without restarting any process.
// selected runs on the worker after selection, including on spawn failure.
func (s *Supervisor) StartLocal(key ModelKey, selected func()) error {
	var err error
	if !s.doWait(func() { err = s.startLocal(key, selected) }) {
		return errServerBusy
	}
	return err
}

func (s *Supervisor) startLocal(key ModelKey, selected func()) error {
	s.mu.Lock()
	ok := s.canSelectLocked()
	seq := s.modelsSeq
	s.mu.Unlock()
	if !ok {
		return errServerBusy
	}
	unavailable := errors.New("local model unavailable; refresh the model list")
	i := slices.IndexFunc(s.all, func(e engine.Engine) bool { return e.Info().ID == key.Engine })
	if i < 0 || key.Model == "" {
		return unavailable
	}
	// A list entry may have gone away. In particular never let pickModelLocked
	// substitute a different model when switching engines.
	next := s.all[i]
	ctx, cancel := context.WithTimeout(s.ctx, detectTimeout)
	defer cancel()
	inst := next.Installer().Detect(ctx)
	if !inst.Installed {
		return unavailable
	}
	models, err := next.Models(ctx)
	if err != nil || !slices.ContainsFunc(models, func(m engine.Model) bool { return m.ID == key.Model }) {
		return unavailable
	}
	if rs, err := next.FindRunning(); err != nil || len(rs) != 0 {
		return errServerBusy
	}

	s.startMu.Lock()
	defer s.startMu.Unlock()
	s.mu.Lock()
	if !s.canSelectLocked() || seq != s.modelsSeq {
		s.mu.Unlock()
		return errServerBusy
	}
	switched := s.eng != next
	if switched {
		s.swapEngineLocked(next, key.Model)
	}
	s.inst = inst
	// Only the panel needs adoptable (uninstalled) models. A switch cleared
	// that list; Watch will refresh it without delaying this launch.
	s.setModelsLocked(models, s.adoptable)
	s.settings.Model = key.Model
	if s.nextCheck.IsZero() {
		s.nextCheck = s.d.clock.Now().Add(firstUpdateCheck)
	}
	s.setStoppedLocked()
	cfg := s.resolvedLocked()
	s.mu.Unlock()
	if switched {
		s.saveJobs()
	}
	if selected != nil {
		selected()
	}
	s.startUnderLock(&cfg, false)
	s.mu.Lock()
	started := s.proc != nil && s.phase != PhaseError
	s.mu.Unlock()
	if !started {
		return errors.New("could not start the model; check Syntha")
	}
	return nil
}
