// Package version holds the tokensaver release version shared by the CLI,
// the MCP server and the bridge clients.
package version

// Version is the current release. Release builds override it with
// -ldflags "-X tokensaver/internal/version.Version=<tag>"; the constant
// here is the development fallback and must match the next release tag.
var Version = "1.0.0"
