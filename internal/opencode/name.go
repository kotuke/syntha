// Package opencode implements the standalone Splash plugin for OpenCode Desktop.
package opencode

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/gguf"
)

var (
	// Splash calls this Mistral 5 Nano family NemoChonk in install/families.py.
	// Only trim known release suffixes, not names of unrelated fine-tunes.
	mistralNano = regexp.MustCompile(`(?i)^NemoChonk Nano 95B-A7B(?: Preview)?(?: GSQ RCO)?$`)
	family      = regexp.MustCompile(`(?i)\b(qwen|llama|gemma|mistral|phi|deepseek)(\d)`)
	size        = regexp.MustCompile(`(?i)^\d+(\.\d+)?[bm]$`)
	active      = regexp.MustCompile(`(?i)^a\d+(\.\d+)?[bm]$`)
	bitSuffix   = regexp.MustCompile(`(?i)[-_ ]((?:AD[-_ ])?\d+(?:\.\d+)?[-_ ]?bits?)$`)
)

// ModelLabel returns the display name and the right-hand quantization tag.
// Fine-tunes and their bases may share a label but keep distinct IDs.
func ModelLabel(m engine.Model) (string, string) {
	name := m.Name
	if name == "" {
		name, _, _ = strings.Cut(filepath.Base(m.ID), ":")
		name = gguf.Stem(name)
	}
	variant := gguf.Tag(m.Variant, gguf.RepoBase(name))
	if m.Variant != "" {
		name = strings.TrimSuffix(name, "-"+m.Variant)
	} else if loc := bitSuffix.FindStringSubmatchIndex(name); loc != nil && loc[0] > 0 {
		// MLX repositories often encode the bit width in the repository
		// name instead of supplying a separate GGUF-style variant.
		variant = name[loc[2]:loc[3]]
		name = name[:loc[0]]
	}
	name = gguf.RepoLabel(name)
	var words []string
	for _, word := range strings.Fields(family.ReplaceAllString(strings.NewReplacer("-", " ", "_", " ").Replace(name), "$1 $2")) {
		switch strings.ToLower(word) {
		case "uncensored", "gguf", "mlx", "abliterated":
			continue
		}
		if n := len(words); n > 0 && size.MatchString(words[n-1]) && active.MatchString(word) {
			words[n-1] += "-" + word
		} else {
			words = append(words, word)
		}
	}
	if len(words) == 0 {
		return "Local model", variant
	}
	label := strings.Join(words, " ")
	if mistralNano.MatchString(label) {
		label = "Mistral 5 Nano"
	}
	return label, variant
}
