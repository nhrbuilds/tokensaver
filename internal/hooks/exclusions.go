package hooks

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// LoadExclusions reads exclude_commands from the user's config file,
// $XDG_CONFIG_HOME/tokensaver/config.toml or ~/.config/tokensaver/config.toml.
// Entries are subcommand prefixes ("git push" also covers "git push origin
// main") or ^-anchored regular expressions. An unreadable or invalid file
// excludes nothing.
func LoadExclusions() []string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		dir = filepath.Join(home, ".config")
	}
	data, err := os.ReadFile(filepath.Join(dir, "tokensaver", "config.toml"))
	if err != nil {
		return nil
	}
	var cfg struct {
		ExcludeCommands []string `toml:"exclude_commands"`
	}
	if toml.Unmarshal(data, &cfg) != nil {
		return nil
	}
	return cfg.ExcludeCommands
}

// MutatingEnabled reports whether the user opted into rewriting mutating
// commands (git add, commit, push, ...) for agents whose permission rules
// cannot be read.
func MutatingEnabled() bool {
	switch strings.ToLower(os.Getenv("TOKENSAVER_HOOK_MUTATING")) {
	case "on", "true", "1", "yes":
		return true
	}
	return false
}
