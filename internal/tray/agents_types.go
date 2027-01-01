package tray

import (
	"errors"
	"time"
)

// ErrUnverified means a server answered on the tray address but could not
// prove it holds this computer's tray key. It may be another program or a
// tray started for a different user profile.
var ErrUnverified = errors.New("the server on the TokenSaver port could not be verified")

// ErrAgentsUnsupported means the tray answered, but predates agent reports.
var ErrAgentsUnsupported = errors.New("tray does not report agents")

// AgentInfo is one recognized product connected to the tray.
type AgentInfo struct {
	Label string    `json:"label"`
	MCP   int       `json:"mcp"`
	Proxy int       `json:"proxy"`
	Since time.Time `json:"since"`
}

// AgentsReport is the signed agent summary served by a running tray.
// Sessions counts MCP sessions served by the tray itself. MCP and Proxy
// also include other TokenSaver processes on this computer, such as
// agent-launched stdio servers. Unidentified connections are counted but
// never named, because their client names are untrusted.
type AgentsReport struct {
	Address           string      `json:"address"`
	ReadOnly          bool        `json:"read_only"`
	Sessions          int         `json:"sessions"`
	MCP               int         `json:"mcp"`
	Proxy             int         `json:"proxy"`
	UnidentifiedMCP   int         `json:"unidentified_mcp"`
	UnidentifiedProxy int         `json:"unidentified_proxy"`
	Agents            []AgentInfo `json:"agents"`
}
