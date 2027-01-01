"""Check ask previews against all read prompts in the standalone study offline."""

import argparse
import json
import re
import subprocess
from pathlib import Path

import repairs
import sessions
import standalone


def replay(binary, npm):
    controls = standalone.previous()
    expected = {k for k in controls if standalone.mode(k) == "read"}
    checked = {}
    for key, job in standalone.schedule(binary, npm):
        if key not in expected:
            continue

        def preview(
            agent,
            root,
            home,
            server,
            prompt,
            diagnostic,
            *,
            pipe,
            effort="low",
            edit=False,
            case=key,
        ):
            baseline = controls[case][0]
            if (
                server
                or diagnostic
                or edit
                or not pipe
                or agent != baseline["agent"]
                or repairs.digest(root) != baseline["fixture"]
                or "\nTask\n" not in prompt
                or case in checked
            ):
                raise ValueError(f"unexpected fixture for {case}")
            task = prompt.rsplit("\nTask\n", 1)[1].removesuffix("\n")
            cmd = [
                binary,
                "ask",
                agent,
                "--preview",
                "--task",
                task,
                "--effort",
                effort,
            ]
            if case.startswith("diagnosis/") and case != "diagnosis/settings":
                cmd.append("--follow-locations")
            run = subprocess.run(
                cmd,
                check=False,
                cwd=root,
                env=sessions.isolated_env(home),
                capture_output=True,
                timeout=30,
            )
            if (
                run.returncode
                or run.stdout != prompt.encode()
                or not re.search(rb"--send [0-9a-f]{32}\n$", run.stderr)
            ):
                raise ValueError(f"changed draft for {case}")
            if repairs.digest(root) != baseline["fixture"]:
                raise ValueError("project modified")
            checked[case] = len(run.stdout)
            raise standalone.Preview

        try:
            job(client_call=preview)
        except standalone.Preview:
            continue
        raise ValueError(f"did not reach preview for {key}")
    if checked.keys() != expected:
        raise ValueError("incomplete schedule")
    return {"identical_prompts": len(checked), "prompt_bytes": sum(checked.values())}


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--npm", type=Path, default=Path("/usr/lib/node_modules/npm"))
    args = p.parse_args()
    print(json.dumps(replay(args.binary.resolve(strict=True), args.npm)))
