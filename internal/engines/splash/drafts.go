package splash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/kotuke/syntha/internal/engine"
)

// draftSources lists the DFlash2 drafts already in the Hugging Face caches
// as repositories --draft-model can name: the current snapshot of each
// models--OWNER--REPO holds a complete BF16 draft (config.json naming
// DFlash2DraftModel and non-empty model.safetensors weights). Splash fetches
// a draft named by repository, not by snapshot path, and checks it against
// the target when the model is prepared or served.
func (s *Splash) draftSources() []engine.DraftSource {
	var out []engine.DraftSource
	seen := map[string]bool{}
	for _, root := range s.hubDirs {
		root, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		repos, _ := os.ReadDir(root)
		for _, repo := range repos {
			owner, name, ok := hubRepo(repo)
			if !ok || seen[repo.Name()] {
				continue
			}
			snap := latestSnapshot(filepath.Join(root, repo.Name()))
			if snap == "" || !isDFlash2Draft(snap) {
				continue
			}
			seen[repo.Name()] = true
			id := owner + "/" + name
			out = append(out, engine.DraftSource{ID: id, Name: id, ShortName: "DFlash2"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// isDFlash2Draft reports whether dir is a whole DFlash2 draft: its
// config.json names that architecture and its weights are present. Broken
// links (a snapshot still downloading, or deleted from the blob store) are
// not a draft Splash can load.
func isDFlash2Draft(dir string) bool {
	config := filepath.Join(dir, "config.json")
	info, err := os.Stat(config)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return false
	}
	var cfg struct {
		Architectures []string `json:"architectures"`
	}
	data, err := os.ReadFile(config)
	if err != nil || json.Unmarshal(data, &cfg) != nil || !slices.Contains(cfg.Architectures, "DFlash2DraftModel") {
		return false
	}
	weights, err := os.Stat(filepath.Join(dir, "model.safetensors"))
	return err == nil && weights.Mode().IsRegular() && weights.Size() > 0
}
