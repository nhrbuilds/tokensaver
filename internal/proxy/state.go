package proxy

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"tokensaver/internal/cache"
)

const stateFileName = "daemon.json"

// State is the private runtime record used by proxy status and stop.
type State struct {
	ConfigID  string `json:"config_id,omitempty"`
	Bind      string `json:"bind"`
	Token     string `json:"token"`
	StatePath string `json:"-"`
}

// ID covers the requested bind (including :0) and all effective routes.
func (c Config) ID() string { return cache.Key("proxy-config-v1", c) }

// StatePath returns the private daemon state file path.
func StatePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tokensaver", "proxy", stateFileName), nil
}

// NewToken returns a cryptographically random admin token.
func NewToken() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

// ReadState reads and validates the default daemon state file.
func ReadState() (State, error) {
	path, err := StatePath()
	if err != nil {
		return State{}, err
	}
	return ReadStateAt(path)
}

// ReadStateAt reads and validates a state file at path.
func ReadStateAt(path string) (State, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return State{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return State{}, errors.New("invalid proxy state file")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return State{}, errors.New("proxy state file must be private (0600)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, errors.New("invalid proxy state file")
	}
	if err := validateBind(state.Bind); err != nil || len(state.Token) < 32 {
		return State{}, errors.New("invalid proxy state file")
	}
	state.StatePath = path
	return state, nil
}

// WriteState atomically publishes a private daemon state file.
func WriteState(state State) error {
	if err := validateBind(state.Bind); err != nil {
		return err
	}
	if len(state.Token) < 32 {
		return errors.New("proxy admin token is too short")
	}
	path := state.StatePath
	if path == "" {
		var err error
		path, err = StatePath()
		if err != nil {
			return err
		}
	}
	dir := filepath.Dir(path)
	if err := (cache.Store{Dir: dir}).Check(true); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".proxy-state-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("publish proxy state: %w", err)
	}
	return nil
}

// RemoveState removes the default daemon state file if it exists.
func RemoveState() error {
	path, err := StatePath()
	if err != nil {
		return err
	}
	return RemoveStateAt(path)
}

// RemoveStateAt removes a state file at path if it exists.
func RemoveStateAt(path string) error {
	if path == "" {
		var err error
		path, err = StatePath()
		if err != nil {
			return err
		}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
