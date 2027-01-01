# Head-to-head with rtk

Black-box comparison of tokensaver and [rtk](https://github.com/rtk-ai/rtk).
Everything is written under a scratch directory `$B`.

## Setup

Run from the repository root. These commands fetch rtk 1.4.0 for Linux x86_64.

```sh
B=$(mktemp -d)
mkdir -p "$B/bin"
go build -o "$B/bin/tokensaver" ./cmd/tokensaver

url=https://github.com/rtk-ai/rtk/releases/download/v1.4.0
tar=rtk-x86_64-unknown-linux-musl.tar.gz
(cd "$B" &&
  curl -sSfLO "$url/$tar" &&
  curl -sSfLO "$url/checksums.txt" &&
  grep " $tar\$" checksums.txt | sha256sum -c - &&
  tar -xzf "$tar" -C bin)

sh benchmarks/rtk/setup.sh "$B"
```

Never run `rtk init`: it installs hooks into your agent configuration. The
scripts set `HOME` to a directory under `$B` for both tools. `bench.py` still
reads the Rust toolchain and Python user packages from your real home.

Use a fresh `$B` for each round, because `setup.sh` cannot run twice on one.

## Run

Run in this order: `probe2.sh` uses files that `probe.sh` creates.

```sh
python3 benchmarks/rtk/bench.py "$B"   # size and missing facts per scenario
bash benchmarks/rtk/probe.sh "$B"      # permissions, redaction, signals
bash benchmarks/rtk/probe2.sh "$B"     # recall redaction and deny rules
bash benchmarks/rtk/probe3.sh "$B"     # go test modes, linters, startup time
python3 benchmarks/rtk/probe4.py "$B"  # log folding
python3 benchmarks/rtk/perf.py "$B"    # latency, memory, rewrite coverage
```

`bench.py` writes raw outputs and `results.json` to `$B/out`. It takes scenario
names as extra arguments to run a subset.

The scenarios need git, Go, Python 3, pytest, cargo, tsc and ruff. The probes
also use eslint and mypy.
