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
	family = regexp.MustCompile(`(?i)\b(qwen|llama|gemma|mistral|phi|deepseek)(\d)`)
	size   = regexp.MustCompile(`(?i)^\d+(\.\d+)?[bm]$`)
	active = regexp.MustCompile(`(?i)^a\d+(\.\d+)?[bm]$`)
)

// ModelName is a label, never an identifier. In particular a fine-tune
// and its base may share the same label but must retain separate settings.
func ModelName(m engine.Model) string {
	name := m.Name
	if name == "" {
		name, _, _ = strings.Cut(filepath.Base(m.ID), ":")
		name = gguf.Stem(name)
	}
	name = strings.TrimSuffix(name, "-"+m.Variant)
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
		return "Local model"
	}
	return strings.Join(words, " ")
}
