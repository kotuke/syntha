//go:build live

package core_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/engines/splash"
)

// Exercise the real catalog, supervisor, start flags and reported window.
// An explicit native window lets Splash trade expert slots for KV space.
func TestLiveMemoryLimit(t *testing.T) {
	const model = "ISTA-DASLab/NemoChonk-Nano-95B-A7B-Preview-GSQ-RCO-GGUF:IQ3_XXS"
	const port = 18247
	l := &live{t: t, eng: splash.New(), start: time.Now()}
	models, err := l.eng.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(models, func(m engine.Model) bool { return m.ID == model }) {
		t.Skip("requires Mistral 5 Nano IQ3_XXS")
	}
	l.requireFree(t, port)
	st := settingsFor(model, port)
	st.Options = map[core.ModelKey]engine.ModelOptions{
		{Engine: "splash", Model: model}: {MemoryLimitGiB: 20, MaximizeContext: true, NoVision: true},
	}
	sup, _ := l.newSup(t, st)
	waitPhase(l, t, sup, 15*time.Second, core.PhaseStopped)
	sup.Start()
	v := l.waitView(t, sup, loadTimeout, "reported context", func(v core.View) bool {
		return v.Phase == core.PhaseError || v.Phase == core.PhaseReady && v.Snapshot.ContextTokens > 0
	})
	if v.Phase == core.PhaseError {
		t.Fatalf("%+v", v.Failure)
	}
	pid := l.track(port)
	resp, err := chatClient.Get(fmt.Sprintf("http://127.0.0.1:%d/status", port))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var status struct {
		Plan struct {
			Budget struct {
				Limit int64 `json:"configured_memory_limit_bytes"`
			} `json:"budget"`
		} `json:"memory_plan"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&status) != nil {
		t.Fatal("cannot read memory plan")
	}
	t.Logf("pid %d, budget %d GiB, native %d, served %d", pid, status.Plan.Budget.Limit>>30, v.Model.ContextLength, v.Snapshot.ContextTokens)
	if status.Plan.Budget.Limit != 20<<30 || v.Snapshot.ContextTokens != 1<<20 || v.PendingRestart {
		t.Fatal("wrong budget or context")
	}
	if r := chat(port, "Count from 1 to 10.", 64); r.err != nil || r.tokens == 0 {
		t.Fatalf("generation: %d tokens, %v", r.tokens, r.err)
	}
	sup.Stop()
	waitPhase(l, t, sup, stopTimeout, core.PhaseStopped)
}
