# Performance measurements

Measured on the development machine (Linux amd64, Go 1.27.5) on 2026-12-30.
Every number names how to reproduce it; none is a claim about other hardware.

| Measurement | Value | How |
| --- | ---: | --- |
| Static binary size (`CGO_ENABLED=0`, `-trimpath -s -w`) | 30,032,032 bytes | `CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o ./build/ ./cmd/tokensaver && stat -c %s build/tokensaver` |
| CLI startup, warm (`version` and `--help`, 30 runs) | about 4 ms per run | `for i in $(seq 30); do ./build/tokensaver version >/dev/null; done` timed as a whole |
| `tools/list` reply, in-memory transport | 0.48 ms/op | `go test ./internal/server -run '^$' -bench BenchmarkToolsList -benchtime 200x` |
| `tools/list` definition size | 633 B default, 1425 B `--inspect`, 1499 B `--inspect --allow-shell`, 596 B focus, 966 B `--batch-only` | `go test ./internal/server -run TestToolsListSizesByProfile -v` |
| One `condense` read call, in-memory transport | 0.16 ms/op | `go test ./internal/server -run '^$' -bench BenchmarkCondenseRead -benchtime 2000x` |
| One `condense` read call, process spawn | CLI startup above plus one process (about 4 ms) | `time tokensaver run <cmd>` |

## Cargo diagnostic grouping

`reduceCargoBuild` looks up the variant of an error and deduplicates its
locations. Both used to scan a slice per diagnostic, which is quadratic in the
number of distinct locations or explanations:

| Input | Before | After | Growth for 8x input |
| --- | ---: | ---: | ---: |
| 1,500 -> 12,000 warnings at distinct locations | 11.8 -> 280.1 ms | 15.0 -> 72.8 ms | 23.8x -> 4.9x |
| 1,500 -> 12,000 distinct explanations of one error | 6.8 -> 330.4 ms | 6.5 -> 55.1 ms | 48.3x -> 8.5x |

Map indexes on the entry and the variant replace the scans; output order and
every location, note and suggestion are unchanged, and
`TestCargoGroupingScales` (internal/analyze/cargo_scale_test.go) fails when
growth exceeds linear. `BenchmarkCargoRepeatedLocations` (5,000 warnings,
23.5 ms/op), `BenchmarkCargoDistinctVariants` (5,000 explanations,
16.3 ms/op) and `BenchmarkCargoMixed` (3,000 diagnostics, 14.4 ms/op) keep
the workloads around.

## Bounds and long-running behaviour

- Regexes compile on first use (`internal/lazyre`).
- The per-process call log is bounded (4,096 call digests, 1,024 failure
  labels); no arguments or paths are kept.
- Recall keeps at most 200 entries, 30 days and 10 MiB each; analytics is
  append-only daily files.
- Cancellation and concurrency are covered by
  `internal/server/correctness_cancel_test.go`,
  `internal/server/correctness_concurrent_test.go`,
  `internal/run/correctness_cancel_test.go`,
  `internal/run/correctness_concurrency_test.go` and
  `internal/recall/roundtrip_correctness_test.go`.
- Tray start, badge, icon and quit behaviour are covered by the tests in
  `internal/tray`.
