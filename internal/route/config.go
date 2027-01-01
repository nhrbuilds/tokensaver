// Package route implements explicit worker-model delegation.
package route

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"tokensaver/internal/lazyre"

	"github.com/pelletier/go-toml/v2"
)

const maxConfigBytes = 1 << 20

var (
	routeName = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	envName   = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Config is the user-only worker and task configuration.
type Config struct {
	Workers                  map[string]Worker      `toml:"workers"`
	Tasks                    map[string]Task        `toml:"tasks"`
	RouteTargets             map[string]RouteTarget `toml:"route_targets"`
	AllowCredentialBorrowing bool                   `toml:"allow_credential_borrowing"`
}

// RouteTarget describes a named same-provider upstream and model for an
// explicitly routed session.
type RouteTarget struct {
	Provider string `toml:"provider"`
	BaseURL  string `toml:"base_url"`
	Model    string `toml:"model"`
}

// Worker describes one explicitly configured model endpoint.
type Worker struct {
	Provider       string `toml:"provider"`
	BaseURL        string `toml:"base_url"`
	Model          string `toml:"model"`
	APIKeyEnv      string `toml:"api_key_env"`
	TimeoutSeconds int    `toml:"timeout_seconds"`
	MaxTokens      int    `toml:"max_tokens"`
}

// Task describes one explicit delegation interface.
type Task struct {
	Worker       string `toml:"worker"`
	Kind         string `toml:"kind"`
	Instructions string `toml:"instructions"`
}

// ConfigPath returns the user-only worker configuration path.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tokensaver", "routes.toml"), nil
}

// LoadConfig reads strict TOML worker configuration. A missing file is empty.
func LoadConfig(path string) (Config, error) {
	if path == "" {
		var err error
		path, err = ConfigPath()
		if err != nil {
			return Config{}, err
		}
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{Workers: make(map[string]Worker), Tasks: make(map[string]Task), RouteTargets: make(map[string]RouteTarget)}, nil
	}
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Config{}, err
	}
	if !info.Mode().IsRegular() {
		return Config{}, errors.New("route config is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return Config{}, err
	}
	if len(data) > maxConfigBytes {
		return Config{}, errors.New("route config is too large")
	}
	var cfg Config
	decoder := toml.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("invalid route config: %w", err)
	}
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) withDefaults() Config {
	if c.Workers == nil {
		c.Workers = make(map[string]Worker)
	}
	if c.Tasks == nil {
		c.Tasks = make(map[string]Task)
	}
	if c.RouteTargets == nil {
		c.RouteTargets = make(map[string]RouteTarget)
	}
	for name, worker := range c.Workers {
		if worker.TimeoutSeconds == 0 {
			worker.TimeoutSeconds = 30
		}
		if worker.MaxTokens == 0 {
			worker.MaxTokens = 1024
		}
		c.Workers[name] = worker
	}
	return c
}

// Validate rejects ambiguous tasks, unsafe endpoints, and missing credentials.
func (c Config) Validate() error {
	c = c.withDefaults()
	workerNames := make([]string, 0, len(c.Workers))
	for name := range c.Workers {
		workerNames = append(workerNames, name)
	}
	sort.Strings(workerNames)
	for _, name := range workerNames {
		if !routeName.MatchString(name) {
			return fmt.Errorf("invalid worker name %q", name)
		}
		worker := c.Workers[name]
		if worker.Provider != "anthropic" && worker.Provider != "openai" {
			return fmt.Errorf("worker %q has unsupported provider %q", name, worker.Provider)
		}
		if err := validateWorkerURL(worker.BaseURL); err != nil {
			return fmt.Errorf("worker %q: %w", name, err)
		}
		if worker.Model == "" || len(worker.Model) > 256 {
			return fmt.Errorf("worker %q has an invalid model", name)
		}
		if worker.APIKeyEnv != "" && !envName.MatchString(worker.APIKeyEnv) {
			return fmt.Errorf("worker %q has an invalid api_key_env", name)
		}
		if worker.APIKeyEnv == "" && !c.AllowCredentialBorrowing {
			return fmt.Errorf("worker %q needs api_key_env unless credential borrowing is enabled", name)
		}
		if worker.TimeoutSeconds < 1 || worker.TimeoutSeconds > 600 {
			return fmt.Errorf("worker %q timeout must be 1-600 seconds", name)
		}
		if worker.MaxTokens < 1 || worker.MaxTokens > 8192 {
			return fmt.Errorf("worker %q max_tokens must be 1-8192", name)
		}
	}
	targetNames := make([]string, 0, len(c.RouteTargets))
	for name := range c.RouteTargets {
		targetNames = append(targetNames, name)
	}
	sort.Strings(targetNames)
	for _, name := range targetNames {
		if !routeName.MatchString(name) {
			return fmt.Errorf("invalid route target name %q", name)
		}
		target := c.RouteTargets[name]
		if target.Provider != "anthropic" && target.Provider != "openai" {
			return fmt.Errorf("route target %q has unsupported provider %q", name, target.Provider)
		}
		if err := validateWorkerURL(target.BaseURL); err != nil {
			return fmt.Errorf("route target %q: %w", name, err)
		}
		if target.Model == "" || len(target.Model) > 256 {
			return fmt.Errorf("route target %q has an invalid model", name)
		}
	}
	taskNames := make([]string, 0, len(c.Tasks))
	for name := range c.Tasks {
		taskNames = append(taskNames, name)
	}
	sort.Strings(taskNames)
	for _, name := range taskNames {
		if !routeName.MatchString(name) {
			return fmt.Errorf("invalid task name %q", name)
		}
		task := c.Tasks[name]
		if _, ok := c.Workers[task.Worker]; !ok {
			return fmt.Errorf("task %q references unknown worker %q", name, task.Worker)
		}
		if task.Kind != "summarize" && task.Kind != "digest" {
			return fmt.Errorf("task %q has unsupported kind %q", name, task.Kind)
		}
		if len(task.Instructions) > 4096 {
			return fmt.Errorf("task %q instructions are too long", name)
		}
	}
	return nil
}

func validateWorkerURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid worker base URL")
	}
	if u.Scheme == "" || u.Host == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("worker base URL must be an origin without credentials, path, query, or fragment")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("worker base URL must use HTTPS, or HTTP only for loopback tests")
	}
	if u.Scheme == "http" {
		ip := net.ParseIP(u.Hostname())
		if ip == nil || !ip.IsLoopback() {
			return errors.New("HTTP workers are allowed only on literal loopback addresses")
		}
	}
	return nil
}
