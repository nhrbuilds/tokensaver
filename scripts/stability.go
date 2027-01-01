//go:build ignore

// Run from the repository root on Linux: go run scripts/stability.go ./build/tokensaver
// The optional second argument sets the run duration (default 10m).
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

type localAuth string

func (token localAuth) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+string(token))
	return http.DefaultTransport.RoundTrip(req)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func sample(label string, home string, sessions *server.TraySessions) {
	status, err := os.ReadFile("/proc/self/status")
	must(err)
	fds, err := os.ReadDir("/proc/self/fd")
	must(err)
	var rss string
	for _, line := range strings.Split(string(status), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			rss = strings.Fields(line)[1]
		}
	}
	fmt.Printf("%s sessions=%d rssKiB=%s goroutines=%d fds=%d", label, sessions.Count(), rss, runtime.NumGoroutine(), len(fds))
	for _, dir := range []string{"analytics", "cache"} {
		var size int64
		path := filepath.Join(home, ".tokensaver", dir)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			must(filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
				if err == nil && info.Mode().IsRegular() {
					size += info.Size()
				}
				return err
			}))
		}
		fmt.Printf(" %sBytes=%d", dir, size)
	}
	fmt.Println()
}

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: go run scripts/stability.go PATH_TO_TOKENSAVER [DURATION]")
		os.Exit(2)
	}
	duration := 10 * time.Minute
	if len(os.Args) > 2 {
		d, err := time.ParseDuration(os.Args[2])
		must(err)
		if d <= 0 || d > 24*time.Hour {
			fmt.Fprintln(os.Stderr, "duration must be positive and at most 24h")
			os.Exit(2)
		}
		duration = d
	}
	binary, err := filepath.Abs(os.Args[1])
	must(err)
	home, err := os.MkdirTemp("", "ts-soak-")
	must(err)
	defer os.RemoveAll(home)
	os.Clearenv()
	must(os.Setenv("HOME", home))
	must(os.Setenv("GOMAXPROCS", "4"))
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	must(err)
	registryStore, err := registry.ProjectRegistry(listener.Addr().(*net.TCPAddr).Port)
	must(err)
	var projects []registry.Endpoint
	for _, name := range []string{"blue", "gold"} {
		root := filepath.Join(home, name)
		must(os.Mkdir(root, 0700))
		must(os.WriteFile(filepath.Join(root, "fixture.txt"), []byte("marker-"+name+"\n"), 0600))
		endpoint, err := registryStore.Add(root)
		must(err)
		projects = append(projects, endpoint)
	}
	sessions := new(server.TraySessions)
	tray := server.HTTPServer(server.SessionHandler(registryStore, sessions))
	go tray.Serve(listener)
	defer tray.Close()
	// Measure the headless tray and its in-process client harness together.
	sample("before", home, sessions)
	start := time.Now()
	var startup, call [2][]time.Duration
	// Sixty-two full groups plus one half group give 250 clients of each kind.
	for round := 0; round < 63; round++ {
		count := 8
		if round == 62 {
			count = 4
		}
		type measurement struct {
			kind       int
			init, call time.Duration
			err        error
		}
		ready := make(chan measurement, count)
		release := make(chan struct{})
		done := make(chan error, count)
		for i := 0; i < count; i++ {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second+duration/63)
				defer cancel()
				kind := i % 2
				project := projects[(i/2+round)%2]
				var transport mcp.Transport
				if kind == 0 {
					cmd := exec.Command(binary, "serve", "--root", project.Root)
					cmd.Dir = project.Root
					cmd.Stderr = os.Stderr
					transport = &mcp.CommandTransport{Command: cmd}
				} else {
					transport = &mcp.StreamableClientTransport{
						Endpoint:             project.URL(),
						HTTPClient:           &http.Client{Transport: localAuth(project.Token)},
						DisableStandaloneSSE: true,
					}
				}
				client := mcp.NewClient(&mcp.Implementation{Name: "stability", Version: "1"}, nil)
				begin := time.Now()
				session, err := client.Connect(ctx, transport, nil)
				if err != nil {
					ready <- measurement{err: err}
					done <- nil
					return
				}
				connected := time.Now()
				result, err := session.CallTool(ctx, &mcp.CallToolParams{
					Name:      "condense",
					Arguments: map[string]any{"op": "read", "path": "fixture.txt"},
				})
				elapsed := time.Since(connected)
				if err == nil {
					marker := "marker-" + filepath.Base(project.Root)
					if result == nil || result.IsError || len(result.Content) != 1 {
						err = fmt.Errorf("expected one successful text result for %s", marker)
					} else if content, ok := result.Content[0].(*mcp.TextContent); !ok || strings.TrimSpace(content.Text) != marker {
						err = fmt.Errorf("incorrect project result for %s", marker)
					}
				}
				ready <- measurement{kind, connected.Sub(begin), elapsed, err}
				<-release
				done <- session.Close()
			}()
		}
		// Close all sessions before reporting failure so the temporary project
		// and stdio processes are also cleaned up on a bad marker or timeout.
		var failure error
		for range count {
			m := <-ready
			if m.err != nil {
				failure = m.err
				continue
			}
			startup[m.kind] = append(startup[m.kind], m.init)
			call[m.kind] = append(call[m.kind], m.call)
		}
		if round%10 == 0 || round == 62 {
			sample(fmt.Sprint(round+1), home, sessions)
		}
		if failure == nil {
			time.Sleep(time.Until(start.Add(duration * time.Duration(round+1) / 63)))
		}
		close(release)
		for range count {
			if err := <-done; err != nil && failure == nil {
				failure = err
			}
		}
		must(failure)
	}
	http.DefaultClient.CloseIdleConnections()
	time.Sleep(time.Second)
	sample("after", home, sessions)
	fmt.Println("elapsed", time.Since(start))
	for k, name := range []string{"stdio", "http"} {
		for j, values := range [][]time.Duration{startup[k], call[k]} {
			slices.Sort(values)
			fmt.Println(name, []string{"connect", "firstCall"}[j], len(values), "median", values[len(values)/2], "p95", values[len(values)*95/100])
		}
	}
}
