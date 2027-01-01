# MCP replay fixtures

`mcp-replay.json` contains 64 synthetic examples authored for this repository.
The inspect profile covers all 64 and the focus profile covers 52 applicable
examples. The variant tests compare canonical and alternate requests, including
expected refusals. The preservation tests check responses and error categories.

`v1-preservation.json` records 31 separate replies from the pre-stabilization
working tree for default, inspect and focus configurations. These fixtures are
offline regression checks. They do not measure live model behavior.

Run `go test ./internal/server -run 'TestReplay|TestV1Preservation'` from the
repository root. Review any changed reply before updating a fixture.
