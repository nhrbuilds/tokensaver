#!/bin/bash
# Black-box probes of guarantees tokensaver claims. $1 is the bench dir.
B=$(cd "${1:?usage: $0 B}" && pwd) || exit 1
export HOME="$B/home" PATH="$B/bin:$PATH" RTK_TELEMETRY_DISABLED=1 NO_COLOR=1
export GOCACHE="$B/gocache" GOFLAGS=-buildvcs=false
P="$B/probe"; mkdir -p "$P/bin"; cd "$P" || exit 1

say() { printf '\n===== %s\n' "$1"; }

say "permission rules: is a denied command rewritten?"
mkdir -p "$HOME/.claude"
printf '{"permissions":{"deny":["Bash(git log * --all)","Bash(* --no-verify)","Bash(git -C * push)","Bash(git push:*)","Bash(git diff:*)"]}}' > "$HOME/.claude/settings.json"
for c in "git log --oneline-x --all" "git log -5 --all" "make test --no-verify" "git diff" "cd src && git diff HEAD" "timeout 5 git diff"; do
  out=$(printf '{"tool_name":"Bash","tool_input":{"command":"%s"}}' "$c" | tokensaver hook claude)
  printf '  %-32s -> %s\n' "$c" "${out:-not rewritten}"
done
rm -f "$HOME/.claude/settings.json"

say "stderr stays separable for rewritten commands"
mkdir -p r && cd r && git init -q 2>/dev/null
tokensaver rewrite -- "git log 2>/dev/null" || echo "  not rewritten (redirect)"
cd "$P" || exit 1

say "Recall redaction: which secrets reach disk"
cat > secrets.sh <<'EOF'
for i in $(seq 1 80); do echo "compiling $i"; done
echo "PASSWORD=hunter2MARK"
echo "AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMIMARKbPxRfiCYEXAMPLEKEY"
echo "Authorization: Basic dXNlcjpNQVJLcGFzcw=="
echo "Authorization: Bearer opaqueMARKtoken123456789"
echo "-----BEGIN PRIVATE KEY-----"
echo "MIIEvQIBADANBgkqMARKkeymaterial"
echo "DATABASE_URL=postgres://u:urlMARK@db/x"
EOF
printf 'all:\n\t@sh ../secrets.sh\n' > /dev/null
mkdir -p mk && printf 'all:\n\t@sh %s/secrets.sh\n' "$P" > mk/Makefile
(cd mk && tokensaver run make >/dev/null)
id=$(tokensaver recall --list | grep -m1 -oE '\b[0-9a-f]{12}\b')
if [ -n "$id" ]; then tokensaver recall "$id" | grep -E 'MARK' ; else echo "  nothing stored"; fi

say "never-worse on small real commands (raw bytes vs tokensaver bytes)"
for c in "go test ./..." ; do
  for d in gopass gofail gopanic; do
    raw=$(cd "$B/proj/$d" && go test ./... 2>&1 | wc -c)
    ts=$(cd "$B/proj/$d" && tokensaver run go test ./... | wc -c)
    printf '  %-8s %-14s raw=%-6s ts=%s\n' "$d" "$c" "$raw" "$ts"
  done
done

say "injected flag leaks machine output"
(cd "$B/proj/lint" && echo "  ruff raw=$(ruff check a.py | wc -c) ts=$(tokensaver run ruff check a.py | wc -c)"; tokensaver run ruff check a.py | head -3)

say "exit status after a signal"
tokensaver run sh -c 'echo MARK_BEFORE_ABORT; kill -ABRT $$'; echo "  status=$?"

say "long-running output before a kill (agent timeout)"
timeout 3 tokensaver run sh -c 'echo MARK_EARLY; sleep 30' > killed.out 2>&1; echo "  status=$? bytes=$(wc -c < killed.out) content=$(cat killed.out)"
timeout -s KILL 3 tokensaver run sh -c 'echo MARK_EARLY; sleep 30' > killed9.out 2>&1; echo "  SIGKILL bytes=$(wc -c < killed9.out)"
timeout 3 rtk proxy sh -c 'echo MARK_EARLY; sleep 30' > rk.out 2>&1; echo "  rtk proxy bytes=$(wc -c < rk.out)"
