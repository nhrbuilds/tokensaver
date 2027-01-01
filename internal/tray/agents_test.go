//go:build (linux && !android) || windows

package tray

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/quick"
	"time"

	"tokensaver/internal/presence"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

// Canonical product names accepted by presence.Label, written for these tests.
var testLabels = []string{"Claude Code", "Claude Desktop", "Codex", "Cursor", "Kiro", "OpenCode", "VS Code", "Zed"}

type agentsFixture struct {
	r       registry.Registry
	srv     *httptest.Server
	book    *agentBook
	key     []byte
	served  atomic.Int32
	current atomic.Value // holds handlerBox
	handler http.Handler // the identity handler, for direct calls
}

type handlerBox struct{ http.Handler }

func (f *agentsFixture) use(h http.Handler) { f.current.Store(handlerBox{h}) }

// newAgentsFixture starts a listener whose handler can be swapped by tests.
func newAgentsFixture(t *testing.T, wrap func(http.Handler) http.Handler) *agentsFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := &agentsFixture{}
	f.srv = httptest.NewUnstartedServer(nil)
	t.Cleanup(f.srv.Close)
	r, err := registry.ProjectRegistry(f.srv.Listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	f.r = r
	f.book = &agentBook{address: r.Address()}
	handler, cleanup, err := identifyWith(r, http.NotFoundHandler(), new(server.TraySessions), f.book)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	path, _ := identityPath(r, false)
	if f.key, err = os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	f.handler = handler
	f.use(handler)
	if wrap != nil {
		f.use(wrap(handler))
	}
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		f.served.Add(1)
		f.current.Load().(handlerBox).ServeHTTP(w, req)
	})
	f.srv.Start()
	return f
}

func randomDetails(rng *rand.Rand) []presence.Agent {
	var out []presence.Agent
	for _, label := range testLabels {
		if rng.Intn(2) == 0 {
			continue
		}
		mcp, proxy := rng.Intn(4), rng.Intn(3)
		if mcp+proxy == 0 {
			mcp = 1
		}
		since := time.Unix(1_900_000_000+rng.Int63n(1e6), 0).UTC()
		out = append(out, presence.Agent{Label: label, MCP: mcp, Proxy: proxy, Since: since})
	}
	return out
}

// Feature: folder-free-desktop, Property 1: Signed agent report round trip
func TestAgentsRoundTrip(t *testing.T) {
	f := newAgentsFixture(t, nil)
	prop := func(seed int64, sessions uint8) bool {
		details := randomDetails(rand.New(rand.NewSource(seed)))
		f.book.set(presence.Summary{Details: details}, int(sessions))
		got, err := Agents(f.r)
		if err != nil {
			t.Log(err)
			return false
		}
		want := AgentsReport{Address: f.r.Address(), ReadOnly: true, Sessions: int(sessions), MCP: int(sessions), Agents: []AgentInfo{}}
		for _, a := range details {
			want.Agents = append(want.Agents, AgentInfo{a.Label, a.MCP, a.Proxy, a.Since})
		}
		return reflect.DeepEqual(got, want)
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 100}); err != nil {
		t.Fatal(err)
	}
}

// Feature: folder-free-desktop, Property 2: Tampered or forged responses are rejected
func TestAgentsRejectsTamperedResponses(t *testing.T) {
	var mode atomic.Int32
	var index atomic.Int64
	var f *agentsFixture
	f = newAgentsFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, req)
			body, proof := rec.Body.Bytes(), rec.Header().Get("Tokensaver-Proof")
			i := int(index.Load())
			switch mode.Load() {
			case 0: // flip one body byte
				body[i%len(body)] ^= 1 << (i % 7)
			case 1: // flip one proof character
				p := []byte(proof)
				if p[i%len(p)] == 'a' {
					p[i%len(p)] = 'b'
				} else {
					p[i%len(p)] = 'a'
				}
				proof = string(p)
			case 2: // sign the body with a different key
				other := bytes.Repeat([]byte{byte(i) | 1}, 32)
				proof = hex.EncodeToString(agentsProof(other, f.r.Address(), req.Header.Get("Tokensaver-Challenge"), body))
			case 3: // sign for a different challenge
				proof = hex.EncodeToString(agentsProof(f.key, f.r.Address(), strings.Repeat("0", 64), body))
			}
			w.Header().Set("Tokensaver-Proof", proof)
			w.WriteHeader(rec.Code)
			w.Write(body)
		})
	})
	f.book.set(presence.Summary{Details: randomDetails(rand.New(rand.NewSource(1)))}, 2)
	prop := func(m uint8, i uint16) bool {
		mode.Store(int32(m % 4))
		index.Store(int64(i))
		report, err := Agents(f.r)
		return err != nil && reflect.DeepEqual(report, AgentsReport{})
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 200}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentsIdentityFailures(t *testing.T) {
	f := newAgentsFixture(t, nil)
	path, _ := identityPath(f.r, false)
	// A replacement tray rotated the key. The old listener cannot prove it.
	_, rotate, err := identify(f.r, http.NotFoundHandler(), new(server.TraySessions))
	if err != nil {
		t.Fatal(err)
	}
	defer rotate()
	if report, err := Agents(f.r); err == nil || len(report.Agents) != 0 {
		t.Fatal("accepted a listener holding a stale key")
	}
	before := f.served.Load()
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Agents(f.r); err == nil {
			t.Fatal("used a shared identity file")
		}
		os.Chmod(path, 0o600)
	}
	if err := os.WriteFile(path, make([]byte, 31), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Agents(f.r); err == nil {
		t.Fatal("used a truncated identity file")
	}
	os.Remove(path)
	if _, err := Agents(f.r); err == nil {
		t.Fatal("queried without an identity file")
	}
	if f.served.Load() != before {
		t.Fatal("sent a request without a valid local key")
	}
}

// Feature: folder-free-desktop, Property 3: Unauthenticated requests get 404
func TestAgentsRejectsUnauthenticatedRequests(t *testing.T) {
	f := newAgentsFixture(t, nil)
	f.book.set(presence.Summary{Details: []presence.Agent{{Label: "Codex", MCP: 1}}}, 1)
	methods := []string{http.MethodGet, http.MethodPost, http.MethodHead, http.MethodPut}
	prop := func(m uint8, challenge [32]byte, proof [32]byte, shortChallenge bool) bool {
		c := hex.EncodeToString(challenge[:])
		if shortChallenge {
			c = c[:63]
		}
		req := httptest.NewRequest(methods[int(m)%len(methods)], agentsPath, nil)
		req.Header.Set("Tokensaver-Challenge", c)
		req.Header.Set("Tokensaver-Request", hex.EncodeToString(proof[:]))
		if m%5 == 0 && !shortChallenge {
			// A genuine status request proof must not open the agents path.
			req.Method = http.MethodGet
			req.Header.Set("Tokensaver-Request", hex.EncodeToString(statusProof(f.key, f.r.Address(), c, "request")))
		}
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec.Code == http.StatusNotFound && rec.Header().Get("Tokensaver-Proof") == "" &&
			!strings.Contains(rec.Body.String(), "Codex")
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 200}); err != nil {
		t.Fatal(err)
	}
}

// Feature: folder-free-desktop, Property 4: Served bodies contain only sanitized labels within caps
func TestAgentsBodySanitizedAndCapped(t *testing.T) {
	prop := func(raw []string, counts []int8, seed int64) bool {
		rng := rand.New(rand.NewSource(seed))
		var details []presence.Agent
		for i := 0; i < 90; i++ {
			label := testLabels[rng.Intn(len(testLabels))]
			switch rng.Intn(3) {
			case 0:
				if len(raw) > 0 {
					label = raw[rng.Intn(len(raw))]
				}
			case 1:
				label = strings.ToLower(label) + strings.Repeat("x", rng.Intn(600))
			}
			mcp, proxy := 1, 0
			if len(counts) > 0 {
				mcp = int(counts[rng.Intn(len(counts))])
				proxy = int(counts[rng.Intn(len(counts))])
			}
			details = append(details, presence.Agent{Label: label, MCP: mcp, Proxy: proxy})
		}
		book := &agentBook{address: "127.0.0.1:1"}
		book.set(presence.Summary{Details: details}, -3)
		body := book.body()
		var report AgentsReport
		if len(body) > maxAgentsBody || json.Unmarshal(body, &report) != nil || len(report.Agents) > maxAgents || report.Sessions < 0 {
			return false
		}
		for i, a := range report.Agents {
			if !validLabel(a.Label) || a.MCP < 0 || a.Proxy < 0 || a.MCP+a.Proxy < 1 {
				return false
			}
			if i > 0 && report.Agents[i-1].Label >= a.Label {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 100}); err != nil {
		t.Fatal(err)
	}
}

// Feature: folder-free-desktop, Property 5: Client rejects oversize or malformed reports
func TestAgentsClientRejectsMalformedReports(t *testing.T) {
	var body atomic.Value
	f := newAgentsFixture(t, nil)
	// Replace the handler with one that signs arbitrary bodies correctly.
	f.use(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		data := body.Load().([]byte)
		w.Header().Set("Tokensaver-Proof", hex.EncodeToString(agentsProof(f.key, f.r.Address(), req.Header.Get("Tokensaver-Challenge"), data)))
		w.Write(data)
	}))
	many := make([]string, 0, maxAgents+1)
	for i := 0; i <= maxAgents; i++ {
		many = append(many, fmt.Sprintf(`{"label":"Codex","mcp":%d}`, i))
	}
	bad := []string{
		`{"sessions":0,"agents":[` + strings.Join(many, ",") + `]}`,
		`{"sessions":0,"agents":[{"label":"Codex","mcp":-1}]}`,
		`{"sessions":0,"agents":[{"label":"Codex","proxy":-2}]}`,
		`{"sessions":-1,"agents":[]}`,
		`{"sessions":0,"mcp":-1,"agents":[]}`,
		`{"sessions":0,"unidentified_mcp":-1,"agents":[]}`,
		`{"sessions":0,"unidentified_proxy":2000000,"agents":[]}`,
		`{"sessions":0,"agents":[{"label":"codex","mcp":1}]}`,
		`{"sessions":0,"agents":[{"label":"","mcp":1}]}`,
		`{"sessions":0,"agents":[{"label":"Codex","mcp":1},{"label":"Codex","mcp":1}]}`,
		`{"sessions":0,"agents":[]}` + strings.Repeat(" ", maxAgentsBody),
		`{"sessions":0,"agents":[`,
	}
	for _, b := range bad {
		body.Store([]byte(b))
		if _, err := Agents(f.r); err == nil {
			t.Errorf("accepted %.80q", b)
		}
	}
	body.Store([]byte(`{"address":"x","sessions":1,"agents":[{"label":"Kiro","mcp":1}]}`))
	if report, err := Agents(f.r); err != nil || len(report.Agents) != 1 {
		t.Fatalf("valid report rejected: %v", err)
	}
	// Signed random labels: accepted only when canonical.
	prop := func(label string) bool {
		data, _ := json.Marshal(AgentsReport{Agents: []AgentInfo{{Label: label, MCP: 1}}})
		body.Store(data)
		_, err := Agents(f.r)
		return (err == nil) == validLabel(label)
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 100}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentsOlderTrayAndRedirects(t *testing.T) {
	f := newAgentsFixture(t, nil)
	// An older tray has no agents branch and answers through the session handler.
	old, cleanup, err := identify(f.r, http.NotFoundHandler(), new(server.TraySessions))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	f.use(old)
	if _, err := Agents(f.r); !errors.Is(err, ErrAgentsUnsupported) {
		t.Fatalf("older tray: %v", err)
	}
	if n, err := Status(f.r); err != nil || n != 0 {
		t.Fatalf("status fallback = %d, %v", n, err)
	}
	var followed atomic.Bool
	f.use(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != agentsPath {
			followed.Store(true)
		}
		http.Redirect(w, req, "/elsewhere", http.StatusFound)
	}))
	if _, err := Agents(f.r); err == nil || followed.Load() {
		t.Fatal("redirect was followed or accepted")
	}
}

// Feature: folder-free-desktop, Property 6: Status v1 is unchanged
func TestStatusProofUnchanged(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	got := hex.EncodeToString(statusProof(key, "127.0.0.1:8765", strings.Repeat("ab", 32), "3"))
	if got != "036def24564d03b73de6be6e9f7e220008d7d2ada73f55af20e5a5b42599302f" {
		t.Fatalf("status v1 proof changed: %s", got)
	}
	prop := func(k [32]byte, address, challenge, count string) bool {
		mac := hmac.New(sha256.New, k[:])
		mac.Write([]byte("tokensaver/tray/v1\n" + address + "\n" + challenge + "\n" + count))
		return hmac.Equal(mac.Sum(nil), statusProof(k[:], address, challenge, count)) &&
			!hmac.Equal(agentsMAC(k[:], address, challenge, count), statusProof(k[:], address, challenge, count))
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 100}); err != nil {
		t.Fatal(err)
	}
}

// Unidentified clients and direct sessions are counted, never named.
func TestAgentsReportCountsUnidentifiedAndDirect(t *testing.T) {
	f := newAgentsFixture(t, nil)
	c := presence.New()
	c.AddMCP("codex")
	c.AddMCP("codex")
	c.AddMCP("my-private-client/1.0")
	c.AddProxy("codex")
	c.AddProxy("curl/8")
	var tracker presence.Tracker
	f.book.set(tracker.Update(c), 2)
	got, err := Agents(f.r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sessions != 2 || got.MCP != 3 || got.Proxy != 2 || got.UnidentifiedMCP != 1 || got.UnidentifiedProxy != 1 {
		t.Fatalf("counts = %+v", got)
	}
	if len(got.Agents) != 1 || got.Agents[0].Label != "Codex" || got.Agents[0].MCP != 2 || got.Agents[0].Proxy != 1 {
		t.Fatalf("agents = %+v", got.Agents)
	}
	body := string(f.book.body())
	if strings.Contains(body, "private") || strings.Contains(body, "curl") {
		t.Fatalf("raw client name leaked: %s", body)
	}
}

func TestConnectionLabels(t *testing.T) {
	for _, tc := range []struct {
		s      presence.Summary
		shared int
		want   [4]string
	}{
		{presence.Summary{}, 0, [4]string{"No agents connected", "0 MCP sessions", "0 proxy connections", "Recent · None yet"}},
		{presence.Summary{Sessions: 1, Unknown: 1, UnknownMCP: 1}, 1, [4]string{"No agents connected · 1 unidentified client", "1 MCP session (1 shared · 0 direct)", "0 proxy connections", "Recent · None yet"}},
		{presence.Summary{Agents: 2, Sessions: 3, Connections: 1, Recent: []string{"Codex", "Kiro"}}, 1, [4]string{"2 agents connected", "3 MCP sessions (1 shared · 2 direct)", "1 proxy connection", "Recent · Codex, Kiro"}},
	} {
		if got := connectionLabels(tc.s, tc.shared); got != tc.want {
			t.Errorf("connectionLabels(%+v, %d) = %q", tc.s, tc.shared, got)
		}
	}
}
