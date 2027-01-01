//go:build (linux && !android) || windows

package tray

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"tokensaver/internal/presence"
	"tokensaver/internal/registry"
)

const (
	agentsPath    = "/_tokensaver/agents"
	maxAgentsBody = 16 << 10
	maxAgents     = 64
	maxCount      = 1 << 20
)

var errUnverifiedAgents = fmt.Errorf("%w: agent report", ErrUnverified)

// The agents exchange has its own domain, so no status proof is valid here.
// tail is the literal "request" or the hex SHA-256 of the response body.
func agentsMAC(key []byte, address, challenge, tail string) []byte {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "tokensaver/tray/agents/v1\n%s\n%s\n%s", address, challenge, tail)
	return mac.Sum(nil)
}

func agentsProof(key []byte, address, challenge string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return agentsMAC(key, address, challenge, hex.EncodeToString(sum[:]))
}

// agentBook holds the latest summary from the tray loop for the handler.
type agentBook struct {
	mu       sync.Mutex
	address  string
	summary  presence.Summary
	sessions int
}

func (b *agentBook) set(s presence.Summary, sessions int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.summary = s
	b.summary.Details = slices.Clone(s.Details)
	b.summary.Recent = nil
	b.sessions = sessions
}

// count keeps a local total within the range a client will accept.
func count(n int) int { return min(max(n, 0), maxCount) }

// validLabel accepts only canonical product names.
func validLabel(label string) bool {
	return label != "" && presence.Label(label) == label
}

// body serves sanitized, sorted and capped JSON. Records from other local
// processes pass through presence.Label again before they leave the tray.
func (b *agentBook) body() []byte {
	b.mu.Lock()
	sum := b.summary
	report := AgentsReport{
		Address: b.address, ReadOnly: true, Sessions: count(b.sessions),
		MCP: count(max(sum.Sessions, b.sessions)), Proxy: count(sum.Connections),
		UnidentifiedMCP: count(sum.UnknownMCP), UnidentifiedProxy: count(sum.UnknownProxy),
		Agents: []AgentInfo{},
	}
	seen := map[string]bool{}
	for _, a := range sum.Details {
		if !validLabel(a.Label) || seen[a.Label] || a.MCP < 0 || a.Proxy < 0 || a.MCP+a.Proxy < 1 {
			continue
		}
		seen[a.Label] = true
		report.Agents = append(report.Agents, AgentInfo{Label: a.Label, MCP: a.MCP, Proxy: a.Proxy, Since: a.Since.UTC()})
	}
	b.mu.Unlock()
	slices.SortFunc(report.Agents, func(x, y AgentInfo) int { return strings.Compare(x.Label, y.Label) })
	report.Agents = report.Agents[:min(len(report.Agents), maxAgents)]
	for {
		data, err := json.Marshal(report)
		if err == nil && len(data) <= maxAgentsBody {
			return data
		}
		if len(report.Agents) == 0 {
			return []byte(`{"address":"","read_only":true,"sessions":0,"agents":[]}`)
		}
		report.Agents = report.Agents[:len(report.Agents)-1]
	}
}

// serveAgents answers only authenticated GET requests. Everything else gets
// the same 404 as an unknown path.
func serveAgents(w http.ResponseWriter, req *http.Request, key []byte, address string, book *agentBook) {
	challenge := req.Header.Get("Tokensaver-Challenge")
	if req.Method != http.MethodGet || len(challenge) != 64 {
		http.NotFound(w, req)
		return
	}
	proof, err := hex.DecodeString(req.Header.Get("Tokensaver-Request"))
	if err != nil || !hmac.Equal(proof, agentsMAC(key, address, challenge, "request")) {
		http.NotFound(w, req)
		return
	}
	body := book.body()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Tokensaver-Proof", hex.EncodeToString(agentsProof(key, address, challenge, body)))
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

// Agents returns the connected products reported by the running tray. The
// body is trusted only after its proof verifies over the exact bytes read.
func Agents(r registry.Registry) (AgentsReport, error) {
	path, err := identityPath(r, false)
	if err != nil {
		return AgentsReport{}, err
	}
	key, err := readPrivate(path)
	if err != nil {
		return AgentsReport{}, err
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	challenge := hex.EncodeToString(nonce[:])
	req, err := http.NewRequest(http.MethodGet, "http://"+r.Address()+agentsPath, nil)
	if err != nil {
		return AgentsReport{}, err
	}
	req.Header.Set("Tokensaver-Challenge", challenge)
	req.Header.Set("Tokensaver-Request", hex.EncodeToString(agentsMAC(key, r.Address(), challenge, "request")))
	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 4096},
		Timeout:       400 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return AgentsReport{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return AgentsReport{}, ErrAgentsUnsupported
	}
	if res.StatusCode != http.StatusOK {
		return AgentsReport{}, errUnverifiedAgents
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxAgentsBody+1))
	if err != nil {
		return AgentsReport{}, err
	}
	proof, decodeErr := hex.DecodeString(res.Header.Get("Tokensaver-Proof"))
	if len(body) > maxAgentsBody || decodeErr != nil || !hmac.Equal(proof, agentsProof(key, r.Address(), challenge, body)) {
		return AgentsReport{}, errUnverifiedAgents
	}
	var report AgentsReport
	if err := json.Unmarshal(body, &report); err != nil || len(report.Agents) > maxAgents {
		return AgentsReport{}, errUnverifiedAgents
	}
	for _, n := range []int{report.Sessions, report.MCP, report.Proxy, report.UnidentifiedMCP, report.UnidentifiedProxy} {
		if n < 0 || n > maxCount {
			return AgentsReport{}, errUnverifiedAgents
		}
	}
	seen := map[string]bool{}
	for _, a := range report.Agents {
		if !validLabel(a.Label) || seen[a.Label] || a.MCP < 0 || a.Proxy < 0 || a.MCP > maxCount || a.Proxy > maxCount {
			return AgentsReport{}, errUnverifiedAgents
		}
		seen[a.Label] = true
	}
	return report, nil
}
