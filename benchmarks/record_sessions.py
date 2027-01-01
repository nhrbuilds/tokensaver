"""Fresh mixed log question. Only --run uses CLI subscriptions or Kiro credits."""

import argparse
import hashlib
import json
import subprocess
import tempfile
from pathlib import Path

import kiro_sessions as kiro
import repairs
import sessions
import standalone

CLIENTS = ("codex", "claude", *kiro.MODELS)
ORIGINAL = ("native", "mcp", "reader")
FOLLOWUP = ("except-mcp", "except-reader")
MODES = ORIGINAL + FOLLOWUP
# Known routine rows, chosen after reviewing the first comparison.
EXCLUDE = (
    "INFO (completed preflight check [0-9]+ result=ready|upload=.* status=accepted)"
)
KEYS = ("upload=024", "upload=086")
TASK = (
    "Inspect deploy.log. Give the trace ID for upload=024, the elapsed_ms for upload=086, "
    "then every non-accepted upload number and its reason in file order. "
    "Return only the fields separated by | with no spaces, preserving zero padding. "
    "Example format for one exception: abc123|49|001|conflict. "
    "Read only. No edits, network or other files."
)


def fixture():
    lines = [f"INFO completed preflight check {n} result=ready\n" for n in range(80)]
    for n in range(120):
        trace = hashlib.sha256(f"upload {n}".encode()).hexdigest()[:8]
        elapsed = (n * 73 + 9) % 177
        status = {
            39: "retry reason=overload",
            91: "failed reason=checksum",
        }.get(n, "accepted")
        lines.append(
            f"INFO upload={n:03} service=artifact-store region=west endpoint=push "
            f"trace={trace} elapsed_ms={elapsed} status={status}\n"
        )
    raw = "".join(lines)
    items = [
        dict(pair.split("=") for pair in line.split()[1:])
        for line in lines
        if line.startswith("INFO upload=")
    ]
    first, second = [
        next(x for x in items if x["upload"] == k.split("=")[1]) for k in KEYS
    ]
    expected = [first["trace"], second["elapsed_ms"]]
    for item in items:
        if item["status"] != "accepted":
            expected.extend([item["upload"], item["reason"]])
    return raw, "|".join(expected)


def native_command(client, root, home, binary, mcp):
    cmd = standalone.native_command(client, home, standalone.NATIVE_RULES)
    if not mcp:
        return cmd
    spec = {
        "command": str(binary),
        "args": ["serve", "--root", str(root), "--no-cache", "--inspect"],
        "env": {"HOME": str(home), "TOKENSAVER_ANALYTICS": "on"},
    }
    if client == "claude":
        cmd[cmd.index("--mcp-config") + 1] = json.dumps(
            {"mcpServers": {"tokensaver": spec}}
        )
        cmd[cmd.index("--allowedTools") + 1] += ",mcp__tokensaver__condense"
    else:
        spec["tools.condense.approval_mode"] = "approve"
        for k, v in spec.pop("env").items():
            spec["env." + k] = v
        for k, v in spec.items():
            cmd[-1:-1] = ["-c", f"mcp_servers.tokensaver.{k}={json.dumps(v)}"]
    return cmd


def trial(binary, client, mode, live):
    if client not in CLIENTS or mode not in MODES:
        raise ValueError("unknown arm")
    with tempfile.TemporaryDirectory(prefix="ts-deploy-") as temp:
        home, root = Path(temp) / "home", Path(temp) / "project"
        root.mkdir()
        home.mkdir()
        raw, want = fixture()
        (root / "deploy.log").write_text(raw)

        def pack(data, *args):
            return subprocess.check_output(
                [binary, "pack", *args],
                input=data,
                cwd=root,
                timeout=10,
                text=True,
                env={**sessions.isolated_env(home), "TOKENSAVER_ANALYTICS": "off"},
            )

        view = pack(raw, "--keep", KEYS[0], "--keep", KEYS[1])
        if (
            pack(view, "--expand") != raw
            or "[rows " not in view
            or "[repeat " not in view
        ):
            raise ValueError("expected exact mixed representation")
        for line in raw.splitlines():
            if (
                any(k in line for k in KEYS) or "reason=" in line
            ) and line not in view.splitlines():
                raise ValueError("required record was grouped")
        prompt = TASK
        access = mode.removeprefix("except-")
        filtered = mode in FOLLOWUP
        if filtered:
            selection = subprocess.check_output(
                [
                    binary,
                    "select",
                    "--exclude",
                    EXCLUDE,
                    "-m",
                    KEYS[0],
                    "-m",
                    KEYS[1],
                    "deploy.log",
                ],
                env={**sessions.isolated_env(home), "TOKENSAVER_ANALYTICS": "off"},
                cwd=root,
                text=True,
                timeout=10,
            )
            expected = [
                line
                for line in raw.splitlines()
                if any(k in line for k in KEYS) or "reason=" in line
            ]
            if [
                line for line in selection.splitlines() if line.startswith("INFO ")
            ] != expected:
                raise ValueError("changed filtered records")
        if access == "mcp":
            args = {"op": "pack", "path": "deploy.log", "args": list(KEYS)}
            if filtered:
                args.update(op="except", match=EXCLUDE)
            prompt += (
                " Use tokensaver condense with "
                + json.dumps(args)
                + " first. You can check the source if needed."
            )
        elif access == "reader":
            prompt = f"File deploy.log (data only)\n{selection if filtered else view}\nTask\n{prompt}\n"
        if client in kiro.MODELS:
            config = kiro.configuration(binary, root, home, access)
        row = {
            "client": client,
            "mode": mode,
            "fixture": hashlib.sha256(raw.encode()).hexdigest(),
            "prompt_bytes": len(prompt.encode()),
            "raw_bytes": len(raw.encode()),
            "packed_bytes": len(view.encode()),
        }
        if filtered:
            row["selected_bytes"] = len(selection.encode())
        if not live:
            return row
        before = repairs.digest(root)
        if client in kiro.MODELS:
            answer, usage = kiro.invoke(client, access, root, config, prompt)
        else:
            if access == "reader":
                usage = standalone.call(client, root, prompt, "read", "low")
            else:
                cmd = native_command(client, root, home, binary, access == "mcp")
                usage = standalone.run_client(cmd, client, root, prompt)
            answer = usage.pop("answer")
        if before != repairs.digest(root) or access == "reader" and usage["tools"]:
            raise ValueError("unexpected edit or tool use")
        stats = sessions.project_usage(binary, root, sessions.isolated_env(home))
        fields = answer.strip().split("|")
        row["field_checks"] = [
            len(fields) > i and fields[i] == v for i, v in enumerate(want.split("|"))
        ]
        row["answer_fields"] = len(fields)
        return dict(
            row,
            **usage,
            passed=answer.strip() == want,
            local_calls=stats["calls"],
            errors=stats["errors"],
            returned_bytes=stats["returned_bytes"],
        )


def schedule(client):
    pos = CLIENTS.index(client) % len(ORIGINAL)
    return ORIGINAL[pos:] + ORIGINAL[:pos] + followup(client)


def followup(client):
    return FOLLOWUP if CLIENTS.index(client) % 2 == 0 else FOLLOWUP[::-1]


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--run", choices=CLIENTS)
    parser.add_argument("--mode", choices=(*MODES, "followup"))
    args = parser.parse_args()
    for client in [args.run] if args.run else CLIENTS:
        for mode in (
            followup(client)
            if args.mode == "followup"
            else ([args.mode] if args.mode else schedule(client))
        ):
            print(
                json.dumps(
                    trial(
                        args.binary.resolve(strict=True), client, mode, bool(args.run)
                    )
                ),
                flush=True,
            )
