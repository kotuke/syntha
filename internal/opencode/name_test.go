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
		"NemoChonk-Nano-95B-A7B":               "Mistral 5 Nano",
		"NemoChonk-Nano-95B-A7B-Coder":         "NemoChonk Nano 95B-A7B Coder",
		"NemoChonk-Nano-95B-A7B-DFlash2":       "NemoChonk Nano 95B-A7B DFlash2",
		"Unknown-Family-V2":                    "Unknown Family V2",
	} {
		if got, _ := ModelLabel(engine.Model{Name: input, Variant: "Q4_K_M"}); got != want {
			t.Errorf("%q: got %q, want %q", input, got, want)
		}
	}
}

func TestQuantizationColumn(t *testing.T) {
	for _, tc := range []struct{ repo, variant, label, tag string }{
		{"Muse-Glimmer-1.5-30B-GSQ-RCO-GGUF", "IQ3_XXS", "Muse Glimmer 1.5 30B", "IQ3_XXS"},
		{"Muse-Glimmer-1.5-30B-GSQ-RCO-Coder-GGUF", "IQ3_S", "Muse Glimmer 1.5 30B GSQ RCO Coder", "IQ3_S"},
		{"Muse-Glimmer-1.5-30B-Uncensored-MLX-4bit", "", "Muse Glimmer 1.5 30B", "4bit"},
		{"Qwen4-35B-A3B-Uncensored-MLX-AD-4bit", "", "Qwen 4 35B-A3B", "AD-4bit"},
		{"Qwen4-35B-A3B-MLX-8-bit", "", "Qwen 4 35B-A3B", "8-bit"},
		{"Qwen4-35B-A3B-Uncensored-GGUF", "AD-Q4_K_M", "Qwen 4 35B-A3B", "AD-Q4_K_M"},
		{"Qwen4-35B-A3B", "", "Qwen 4 35B-A3B", ""},
		{"NemoChonk-Nano-95B-A7B-Preview-GSQ-RCO-GGUF", "IQ3_XXS", "Mistral 5 Nano", "IQ3_XXS"},
		{"Model-4bit-Instruct", "", "Model 4bit Instruct", ""},
	} {
		name, tag := ModelLabel(engine.Model{Name: tc.repo, Variant: tc.variant})
		if name != tc.label || tag != tc.tag {
			t.Errorf("%s: got %q / %q, want %q / %q", tc.repo, name, tag, tc.label, tc.tag)
		}
	}
}
