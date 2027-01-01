// Package proxy provides an opt-in loopback proxy for provider API traffic.
// It forwards only explicitly configured routes and never logs request bodies.
package proxy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"

	"github.com/pelletier/go-toml/v2"
)

const (
	// DefaultBind is the loopback address used when no bind is configured.
	DefaultBind = "127.0.0.1:8766"
	// DefaultMaxRequestBytes caps a proxied request body at 64 MiB.
	DefaultMaxRequestBytes int64 = 64 << 20
	maxConfigBytes               = 1 << 20
)

var upstreamName = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Config is the user-only proxy configuration.
type Config struct {
	Bind            string              `toml:"bind"`
	MaxRequestBytes int64               `toml:"max_request_bytes"`
	Upstreams       map[string]Upstream `toml:"upstreams"`
}

// Upstream describes one explicitly allowed provider endpoint.
type Upstream struct {
	Provider     string   `toml:"provider"`
	BaseURL      string   `toml:"base_url"`
	AllowedPaths []string `toml:"allowed_paths"`
	Methods      []string `toml:"methods"`
	Normalize    bool     `toml:"normalize"`
	// ModelOverride is set only for an isolated per-session proxy. It is not
	// accepted from user TOML configuration.
	ModelOverride string `toml:"-"`
}

// DefaultConfig returns a fresh configuration with the standard provider routes.
func DefaultConfig() Config {
	return Config{
		Bind:            DefaultBind,
		MaxRequestBytes: DefaultMaxRequestBytes,
		Upstreams: map[string]Upstream{
			"anthropic": {
				Provider:     "anthropic",
				BaseURL:      "https://api.anthropic.com",
				AllowedPaths: []string{"/v1/messages", "/v1/messages/"},
				Methods:      []string{http.MethodGet, http.MethodPost},
			},
			"openai": {
				Provider:     "openai",
				BaseURL:      "https://api.openai.com",
				AllowedPaths: []string{"/v1/chat/completions", "/v1/responses"},
				Methods:      []string{http.MethodGet, http.MethodPost},
			},
		},
	}
}

// ConfigPath returns the user configuration file path.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tokensaver", "proxy.toml"), nil
}

// LoadConfig reads strict TOML configuration. Only a missing implicit default file uses defaults.
func LoadConfig(path string) (Config, error) {
	implicit := path == ""
	if path == "" {
		var err error
		path, err = ConfigPath()
		if err != nil {
			return Config{}, err
		}
	}
	f, err := os.Open(path)
	if implicit && errors.Is(err, os.ErrNotExist) {
		cfg := DefaultConfig()
		return cfg, cfg.Validate()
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
		return Config{}, fmt.Errorf("proxy config is not a regular file: %s", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return Config{}, err
	}
	if len(data) > maxConfigBytes {
		return Config{}, fmt.Errorf("proxy config exceeds %d bytes", maxConfigBytes)
	}
	var file Config
	decoder := toml.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return Config{}, fmt.Errorf("invalid proxy config: %w", err)
	}
	cfg := DefaultConfig()
	if file.Bind != "" {
		cfg.Bind = file.Bind
	}
	if file.MaxRequestBytes != 0 {
		cfg.MaxRequestBytes = file.MaxRequestBytes
	}
	if file.Upstreams != nil {
		cfg.Upstreams = file.Upstreams
	}
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) withDefaults() Config {
	if c.Bind == "" {
		c.Bind = DefaultBind
	}
	if c.MaxRequestBytes == 0 {
		c.MaxRequestBytes = DefaultMaxRequestBytes
	}
	for name, upstream := range c.Upstreams {
		if len(upstream.Methods) == 0 {
			upstream.Methods = []string{http.MethodPost}
			c.Upstreams[name] = upstream
		}
	}
	return c
}

// Validate rejects ambiguous or unsafe proxy configuration.
func (c Config) Validate() error {
	c = c.withDefaults()
	if err := validateBind(c.Bind); err != nil {
		return err
	}
	if c.MaxRequestBytes <= 0 || c.MaxRequestBytes > DefaultMaxRequestBytes {
		return fmt.Errorf("max_request_bytes must be between 1 and %d", DefaultMaxRequestBytes)
	}
	if len(c.Upstreams) == 0 {
		return errors.New("at least one upstream is required")
	}
	names := make([]string, 0, len(c.Upstreams))
	for name := range c.Upstreams {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !upstreamName.MatchString(name) {
			return fmt.Errorf("invalid upstream name %q", name)
		}
		upstream := c.Upstreams[name]
		if upstream.Provider != "anthropic" && upstream.Provider != "openai" {
			return fmt.Errorf("upstream %q has unsupported provider %q", name, upstream.Provider)
		}
		if _, err := parseBaseURL(upstream.BaseURL); err != nil {
			return fmt.Errorf("upstream %q: %w", name, err)
		}
		if len(upstream.AllowedPaths) == 0 {
			return fmt.Errorf("upstream %q has no allowed paths", name)
		}
		for _, path := range upstream.AllowedPaths {
			if err := validateAllowedPath(path); err != nil {
				return fmt.Errorf("upstream %q: %w", name, err)
			}
			if adminPathCollision(path) {
				return fmt.Errorf("upstream %q allowed path %q collides with the local admin namespace", name, path)
			}
		}
		seen := make(map[string]bool)
		for _, method := range upstream.Methods {
			if method != http.MethodGet && method != http.MethodPost {
				return fmt.Errorf("upstream %q has unsupported method %q", name, method)
			}
			if seen[method] {
				return fmt.Errorf("upstream %q repeats method %q", name, method)
			}
			seen[method] = true
		}
	}
	for i, left := range names {
		for _, right := range names[i+1:] {
			a, b := c.Upstreams[left], c.Upstreams[right]
			if !methodsOverlap(a.Methods, b.Methods) {
				continue
			}
			for _, aPath := range a.AllowedPaths {
				for _, bPath := range b.AllowedPaths {
					if pathsOverlap(aPath, bPath) {
						return fmt.Errorf("upstreams %q and %q have ambiguous routes for %s", left, right, aPath)
					}
				}
			}
		}
	}
	return nil
}

func validateBind(bind string) error {
	host, port, err := net.SplitHostPort(bind)
	if err != nil {
		return fmt.Errorf("bind must be a literal loopback host and port: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("bind must use a literal loopback IP address")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return errors.New("bind port must be between 0 and 65535")
	}
	return nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid upstream base URL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("upstream base URL must be an origin without credentials, query, or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return nil, errors.New("upstream base URL must not contain a path")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("upstream base URL must use HTTPS, or HTTP only for loopback tests")
	}
	if u.Scheme == "http" {
		ip := net.ParseIP(u.Hostname())
		if ip == nil || !ip.IsLoopback() {
			return nil, errors.New("HTTP upstreams are allowed only on literal loopback addresses")
		}
	}
	return u, nil
}

func validateAllowedPath(path string) error {
	if path == "" || path[0] != '/' || strings.ContainsAny(path, "?#%\\") || strings.Contains(path, "//") {
		return fmt.Errorf("invalid allowed path %q", path)
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return fmt.Errorf("allowed path contains a dot segment: %q", path)
		}
	}
	return nil
}

// adminPaths are served locally before route matching, so an upstream route
// that covers one of them could never receive traffic.
var adminPaths = []string{"/health", "/stats", "/admin/shutdown"}

func adminPathCollision(path string) bool {
	for _, admin := range adminPaths {
		if path == admin {
			return true
		}
		if strings.HasSuffix(path, "/") && strings.HasPrefix(admin, path) {
			return true
		}
	}
	return false
}

func methodsOverlap(a, b []string) bool {
	for _, left := range a {
		for _, right := range b {
			if left == right {
				return true
			}
		}
	}
	return false
}

func pathsOverlap(a, b string) bool {
	aPrefix, bPrefix := strings.HasSuffix(a, "/"), strings.HasSuffix(b, "/")
	switch {
	case aPrefix && bPrefix:
		return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
	case aPrefix:
		return strings.HasPrefix(b, a)
	case bPrefix:
		return strings.HasPrefix(a, b)
	default:
		return a == b
	}
}
