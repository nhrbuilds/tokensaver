//go:build (linux && !android) || windows

package tray

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

const statusPath = "/_tokensaver/status"

func trayPath(r registry.Registry, name string, create bool) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	_, port, err := net.SplitHostPort(r.Address())
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".tokensaver", "tray", port)
	if err := (cache.Store{Dir: dir}).Check(create); err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

func identityPath(r registry.Registry, create bool) (string, error) {
	return trayPath(r, "identity", create)
}

// Replace stale records without following them or exposing partial writes.
func publishPrivate(path string, data []byte) (os.FileInfo, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tray-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	info, statErr := tmp.Stat()
	_, writeErr := tmp.Write(data)
	if err := errors.Join(statErr, writeErr, tmp.Close()); err != nil {
		return nil, err
	}
	return info, os.Rename(tmp.Name(), path)
}

func readPrivate(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != 32 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return nil, errors.New("invalid tray file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) != 32 {
		return nil, errors.New("invalid tray record")
	}
	return data, nil
}

// Keep v1 independent of the executable version so upgrades recognize a running tray.
func statusProof(key []byte, address, challenge, count string) []byte {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "tokensaver/tray/v1\n%s\n%s\n%s", address, challenge, count)
	return mac.Sum(nil)
}

// identify publishes a new key only after the caller has bound the port.
func identify(r registry.Registry, handler http.Handler, sessions *server.TraySessions) (http.Handler, func(), error) {
	return identifyWith(r, handler, sessions, nil)
}

// identifyWith also serves signed agent reports from book when it is set.
func identifyWith(r registry.Registry, handler http.Handler, sessions *server.TraySessions, book *agentBook) (http.Handler, func(), error) {
	path, err := identityPath(r, true)
	if err != nil {
		return nil, nil, err
	}
	var key [32]byte
	rand.Read(key[:])
	info, err := publishPrivate(path, key[:])
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		if current, err := os.Lstat(path); err == nil && os.SameFile(info, current) {
			os.Remove(path)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if book != nil && req.URL.Path == agentsPath {
			serveAgents(w, req, key[:], r.Address(), book)
			return
		}
		if req.URL.Path != statusPath {
			handler.ServeHTTP(w, req)
			return
		}
		challenge := req.Header.Get("Tokensaver-Challenge")
		if req.Method != http.MethodGet || len(challenge) != 64 {
			http.NotFound(w, req)
			return
		}
		proof, err := hex.DecodeString(req.Header.Get("Tokensaver-Request"))
		if err != nil || !hmac.Equal(proof, statusProof(key[:], r.Address(), challenge, "request")) {
			http.NotFound(w, req)
			return
		}
		count := strconv.Itoa(sessions.Count())
		w.Header().Set("Tokensaver-Sessions", count)
		w.Header().Set("Tokensaver-Proof", hex.EncodeToString(statusProof(key[:], r.Address(), challenge, count)))
		w.WriteHeader(http.StatusNoContent)
	}), cleanup, nil
}

// Status returns the session count only after the listener proves possession
// of the local key. A stale file alone cannot authenticate a replacement server.
func Status(r registry.Registry) (int, error) {
	path, err := identityPath(r, false)
	if err != nil {
		return 0, err
	}
	key, err := readPrivate(path)
	if err != nil {
		return 0, err
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	challenge := hex.EncodeToString(nonce[:])
	req, err := http.NewRequest(http.MethodGet, "http://"+r.Address()+statusPath, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Tokensaver-Challenge", challenge)
	req.Header.Set("Tokensaver-Request", hex.EncodeToString(statusProof(key, r.Address(), challenge, "request")))
	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 4096},
		Timeout:       400 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	count := res.Header.Get("Tokensaver-Sessions")
	n, err := strconv.Atoi(count)
	proof, decodeErr := hex.DecodeString(res.Header.Get("Tokensaver-Proof"))
	if res.StatusCode != http.StatusNoContent || err != nil || n < 0 || decodeErr != nil ||
		!hmac.Equal(proof, statusProof(key, r.Address(), challenge, count)) {
		return 0, ErrUnverified
	}
	return n, nil
}
