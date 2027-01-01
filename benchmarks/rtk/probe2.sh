#!/bin/bash
B=$(cd "${1:?usage: $0 B}" && pwd) || exit 1
export HOME="$B/home2" PATH="$B/bin:$PATH" RTK_TELEMETRY_DISABLED=1
P="$B/probe"; mkdir -p "$HOME/.claude"; cd "$P" || exit 1
say() { printf '\n===== %s\n' "$1"; }

say "recall redaction: secrets still on disk"
(cd mk && tokensaver run make > ../mk.out)
tail -3 mk.out
id=$(tokensaver recall --list | tail -1 | awk '{print $1}')
tokensaver recall "$id" | grep -E 'MARK' || echo "  (no marker found, id=$id)"

say "permission rules: tokensaver vs rtk"
printf '{"permissions":{"deny":["Bash(git log * --all)","Bash(* --no-verify)","Bash(git push:*)","Bash(make deploy)"]}}' > "$HOME/.claude/settings.json"
for c in "git log -5 --all" "make test --no-verify" "make deploy" "timeout 5 make deploy"; do
  t=$(printf '{"tool_name":"Bash","tool_input":{"command":"%s"}}' "$c" | tokensaver hook claude | grep -q updatedInput && echo rewritten || echo as-typed)
  r=$(printf '{"tool_name":"Bash","tool_input":{"command":"%s"}}' "$c" | rtk hook claude 2>/dev/null)
  case "$r" in *'"allow"'*) r="rewritten+AUTO-ALLOW";; *updatedInput*) r=rewritten;; *) r=as-typed;; esac
  printf '  %-24s tokensaver=%-10s rtk=%s\n' "$c" "$t" "$r"
done
rm -f "$HOME/.claude/settings.json"

say "go test run recall footprint (one passing run)"
du -sh "$B/home/.tokensaver" 2>/dev/null
