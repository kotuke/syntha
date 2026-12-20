package opencode

import (
	"testing"

	"github.com/kotuke/syntha/internal/engine"
)

func TestModelName(t *testing.T) {
	for input, want := range map[string]string{
		"Qwen4-35B-A3B-Uncensored-GGUF":        "Qwen 4 35B-A3B",
		"Qwen3.8-27B":                          "Qwen 3.8 27B",
		"Muse-Glimmer-1.5-30B-Uncensored-GGUF": "Muse Glimmer 1.5 30B",
		"Qwen3-Coder-30B-A3B-Instruct":         "Qwen 3 Coder 30B-A3B Instruct",
		"Gemma4-12B-Q4_K_M":                    "Gemma 4 12B",
		"Unknown-Family-V2":                    "Unknown Family V2",
	} {
		if got := ModelName(engine.Model{Name: input, Variant: "Q4_K_M"}); got != want {
			t.Errorf("%q: got %q, want %q", input, got, want)
		}
	}
}
