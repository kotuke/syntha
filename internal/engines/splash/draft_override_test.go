package splash

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kotuke/syntha/internal/engine"
)

const (
	museID   = "AtomicChat/Muse-Glimmer-1.5-30B-Uncensored-GGUF:Q4_K_M"
	museRepo = "ml-resources/Muse-Glimmer-1.5-30B-assistant"
)

// The hashed selection link of the Muse Glimmer installation made with
// "splash serve --model AtomicChat/Muse-Glimmer-1.5-30B-Uncensored-GGUF:Q4_K_M
// --draft-model ml-resources/Muse-Glimmer-1.5-30B-assistant" (Splash 1.9.0).
func TestDraftSelectionLink(t *testing.T) {
	root := t.TempDir()
	got := filepath.Base(draftLink(root, museID, museRepo))
	if want := "9ee3825ea6feb8337d8a3272df9d3d5be76629ddcd91522032306b1372c33669"; got != want {
		t.Fatalf("draftLink = %s, want %s", got, want)
	}
}

// Only current snapshots of complete DFlash2 checkpoints are draft sources:
// a repository with a partial snapshot, another architecture or missing
// weights is not offered, and a cache reached twice lists a draft once.
func TestDraftSources(t *testing.T) {
	root := t.TempDir()
	good := snapshot(t, root, museRepo, map[string][]byte{
		"config.json":       []byte(`{"architectures":["DFlash2DraftModel"]}`),
		"model.safetensors": []byte("draft weights"),
	})
	snapshot(t, root, "unsloth/Qwen3.8-27B-GGUF", map[string][]byte{
		"config.json":       []byte(`{"architectures":["Qwen3_5ForConditionalGeneration"]}`),
		"model.safetensors": []byte("not a draft"),
	})
	snapshot(t, root, "acme/Incomplete-DFlash2", map[string][]byte{
		"config.json": []byte(`{"architectures":["DFlash2DraftModel"]}`),
	})
	snapshot(t, root, "acme/Empty-DFlash2", map[string][]byte{
		"config.json":       []byte(`{"architectures":["DFlash2DraftModel"]}`),
		"model.safetensors": nil,
	})
	s := &Splash{hubDirs: []string{root, root}}
	want := []engine.DraftSource{{ID: museRepo, Name: museRepo, ShortName: "DFlash2"}}
	if got := s.draftSources(); !slices.Equal(got, want) {
		t.Fatalf("draftSources = %+v, want %+v", got, want)
	}
	if err := os.Remove(filepath.Join(good, "model.safetensors")); err != nil {
		t.Fatal(err)
	}
	if got := s.draftSources(); len(got) != 0 {
		t.Fatalf("broken draft still offered: %+v", got)
	}
}

// writeDraftAssembly publishes a Muse Glimmer assembly at link, recording
// the draft repository it was installed with.
func writeDraftAssembly(t *testing.T, root, link, model, draft string, vision bool) {
	t.Helper()
	dir := filepath.Join(root, ".resolved", strings.NewReplacer("/", "_", ":", "_").Replace(model))
	weights := filepath.Join(root, "hf", "weights.gguf")
	write(t, weights, "gguf", 0o644)
	files := map[string]any{
		"config.json":             map[string]any{"bytes": 30, "path": filepath.Join(dir, "config.json")},
		"target/weights.gguf":     map[string]any{"bytes": 15000, "path": weights},
		"draft/config.json":       map[string]any{"bytes": 40, "path": "/hf/draft/config.json"},
		"draft/model.safetensors": map[string]any{"bytes": 1000, "path": "/hf/draft/model.safetensors"},
	}
	if vision {
		files["vision/mmproj.gguf"] = map[string]any{"bytes": 900, "path": "/hf/mmproj.gguf"}
	}
	write(t, filepath.Join(dir, "config.json"), `{"text_config":{"max_position_embeddings":1048576}}`, 0o644)
	writeManifest(t, dir, map[string]any{
		"model": model, "family": "Muse-Glimmer-1.5-30B", "files": files,
		"sources": map[string]any{
			"draft":  map[string]any{"repo": draft, "revision": "1a747bb4a067254c8eb7a6c40b922025ef1ca033"},
			"target": map[string]any{"repo": "AtomicChat/Muse-Glimmer-1.5-30B-Uncensored-GGUF", "revision": "8ef2a4b676103e8541a885c86f28203a9b0e49d4"},
		},
	})
	linkPath := filepath.Join(root, filepath.FromSlash(link))
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, linkPath); err != nil {
		t.Fatal(err)
	}
}

func TestDraftOverrideSelection(t *testing.T) {
	root := t.TempDir()
	writeDraftAssembly(t, root, filepath.Join(".selections", filepath.Base(draftLink(root, museID, museRepo))), museID, museRepo, true)
	// A hashed selection for something else (a pinned revision, say) is not
	// listed: serving its model ID alone would select different sources.
	writeDraftAssembly(t, root, filepath.Join(".selections", "abc123"), "acme/Other-7B:Q4", museRepo, false)

	models, err := listModels(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != museID {
		t.Fatalf("models = %+v, want only %s", models, museID)
	}
	m := models[0]
	if m.SizeBytes != 15000 || !m.Features.Vision || m.Features.VisionBytes != 900 ||
		len(m.Features.Drafts) != 1 || m.Features.Drafts[0].Name != museRepo || !m.Features.Drafts[0].Always {
		t.Fatalf("model = %+v", m)
	}

	e := New()
	e.modelsDir = root
	argv, _ := e.ServeCommand(engine.Config{Model: museID, Port: 8000})
	line := strings.Join(argv, " ")
	if !strings.Contains(line, "--draft-model "+museRepo) || !strings.Contains(line, "--offline") {
		t.Fatalf("argv = %q", line)
	}
	// An explicit choice overrides the recorded draft, even with a plain
	// installation present.
	writeDraftAssembly(t, root, museID, museID, museRepo, false)
	if got := e.installedDraft(museID); got != "" {
		t.Fatalf("installedDraft with a plain link = %q, want none", got)
	}
	argv, _ = e.ServeCommand(engine.Config{Model: museID, Port: 8000, DraftModel: "ArchiveStudio/Muse-Glimmer-1.5-30B-assistant"})
	if line := strings.Join(argv, " "); !strings.Contains(line, "--draft-model ArchiveStudio/Muse-Glimmer-1.5-30B-assistant") {
		t.Fatalf("explicit override argv = %q", line)
	}
	argv, _ = e.ServeCommand(engine.Config{Model: "acme/Plain-7B:Q4", Port: 8000})
	if slices.Contains(argv, "--draft-model") {
		t.Fatalf("plain model got a draft override: %q", argv)
	}
}

// A model assembled with a draft source appears in Models with the cached
// sources the model settings offer.
func TestModelsOfferDraftSources(t *testing.T) {
	e := New()
	root, hub := t.TempDir(), t.TempDir()
	e.modelsDir, e.hubDirs = root, []string{hub}
	writeDraftAssembly(t, root, filepath.Join(".selections", filepath.Base(draftLink(root, museID, museRepo))), museID, museRepo, true)
	snapshot(t, hub, museRepo, map[string][]byte{
		"config.json":       []byte(`{"architectures":["DFlash2DraftModel"]}`),
		"model.safetensors": []byte("draft weights"),
	})
	models, err := e.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []engine.DraftSource{{ID: museRepo, Name: museRepo, ShortName: "DFlash2"}}
	if len(models) != 1 || !slices.Equal(models[0].Features.DraftSources, want) {
		t.Fatalf("models = %+v, want draft source %+v", models, want)
	}
}
