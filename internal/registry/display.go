package registry

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"tokensaver/internal/cache"
)

// RegisteredPaths joins analytics IDs to existing local registrations.
// Do not create registries, probe project contents or export endpoint tokens.
func RegisteredPaths(ids []string) map[string]string {
	out := map[string]string{}
	home, err := os.UserHomeDir()
	if err != nil || len(ids) == 0 {
		return out
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	for _, namespace := range []string{"projects", "endpoints"} {
		base := filepath.Join(home, ".tokensaver", namespace)
		ports, _ := os.ReadDir(base)
		for _, port := range ports {
			n, err := strconv.Atoi(port.Name())
			if err != nil || n < 1 || n > 65535 || !port.IsDir() {
				continue
			}
			r := Registry{dir: filepath.Join(base, port.Name())}
			if (cache.Store{Dir: r.dir}).Check(false) != nil {
				continue
			}
			entries, _ := os.ReadDir(r.dir)
			for _, entry := range entries {
				key, ok := strings.CutSuffix(entry.Name(), ".project")
				if !ok || len(key) != 64 || !wanted[key[:16]] {
					continue
				}
				if endpoint, err := r.Read(key); err == nil && filepath.IsAbs(endpoint.Root) {
					out[key[:16]] = endpoint.Root
				}
			}
		}
	}
	return out
}
