package cli

import (
	"context"
	"errors"
	"flag"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

// Forward newline-framed stdio to the tray JSON endpoint. Never follow
// redirects or consult proxy environment variables for local credentials.
func bridgeCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver bridge", flag.ContinueOnError)
	port := f.Int("port", registry.DefaultPort, "tray port")
	auto := f.Bool("auto", false, "register the client working directory automatically")
	workspace := f.Bool("workspace", false, "require an MCP workspace root instead of the launch directory")
	root := f.String("root", "", "registered project directory (default current directory)")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected bridge argument")
	}
	r, err := registry.ProjectRegistry(*port)
	if err != nil {
		return err
	}
	if *auto && *root != "" {
		return errors.New("choose --auto or --root")
	}
	if *workspace && !*auto {
		return errors.New("--workspace requires --auto")
	}
	if *workspace {
		return workspaceBridge(r)
	}
	e, err := r.BridgeProject(*root, *auto)
	if *auto && errors.Is(err, registry.ErrBroadRoot) {
		return workspaceBridge(r)
	}
	if err != nil {
		return err
	}
	p := &workspaceProxy{registry: r}
	defer p.shutdown()
	return p.fixedServer(e.Root).Run(context.Background(), &server.StdioTransport{})
}

// Keep stdio alive across tray restarts. The SDK handles framing, cancellation
// and concurrent requests independently on each side of the bridge.
func (p *workspaceProxy) fixedServer(root string) *mcp.Server {
	s := (server.Config{InspectTools: true, NoCache: true, NoMeasure: true}).Server()
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			p.noteClient(req)
			switch method {
			case "notifications/initialized", "tools/list":
				// Discovery-based clients such as Kiro can list tools without
				// sending the legacy initialized notification. Keep one real
				// tray session per bridge, but never make discovery wait on it.
				result, err := next(ctx, method, req)
				if err == nil {
					p.warm(root)
				}
				return result, err
			case "tools/call":
				call, ok := req.(*mcp.CallToolRequest)
				if !ok || call.Params == nil {
					return nil, errors.New("invalid tool request")
				}
				return p.forward(ctx, root, false, &mcp.CallToolParams{Name: call.Params.Name, Arguments: call.Params.Arguments})
			}
			return next(ctx, method, req)
		}
	})
	return s
}
