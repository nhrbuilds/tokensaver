"""Compare a mixed release check. Only --run sends synthetic material to clients."""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path

import diff_sessions
import focus_sessions
import repairs
import sessions
import settings_sessions
import standalone

CLIENTS = ("claude", "codex")
MODES = ("native", "focus", "ask", "compare", "review", "direct")
SELECTORS = [
    "package.json#/dependencies/@sample~1queue",
    "Cargo.toml#/dependencies/queue/version",
    "ci.yaml#/jobs/integration/steps/1/env/QUEUE_VERSION",
    "release.ini#/integration/approved",
    "package.json#/devDependencies/@sample~1queue",
    "ci.yaml#/jobs/staging/steps/1/env/QUEUE_VERSION",
    "release.ini#/staging/approved",
]
EXPECTED = ["3.7.5", "3.7.6", "3.7.4", "3.7.4", "3.7.8", "3.7.2", "3.7.3"]
QUESTION = (
    "Check these settings in order: "
    + ", ".join(SELECTORS)
    + ". After # use JSON Pointer syntax, ~1 means slash, arrays start at zero. "
    "Give the runtime npm, Cargo and development npm versions in that order. "
    "Then list CI environments whose configured version differs from the approved "
    "version in release.ini as environment:configured->approved, in listed order. "
    "Separate fields with | and give no spaces or extra text."
)
ANSWER = "3.7.5|3.7.6|3.7.8|staging:3.7.2->3.7.3"
HINT = " Use TokenSaver condense op=select name=values args=[file#/key,...] for all settings in one call. Values are returned in selector order."

PAIRS = [*SELECTORS[:3], "vs", *SELECTORS[3:6], "vs", SELECTORS[6]]
PAIRED = QUESTION.replace(
    ", ".join(SELECTORS), json.dumps(PAIRS, separators=(",", ":"))
) + (
    " Use TokenSaver condense op=select name=values with that array as args. "
    "Each vs compares its adjacent values. Only include comparisons where equal is false. "
    "Output format: runtime|Cargo|development followed by |environment:configured->approved for each difference."
)


REVIEW = (
    "Give the runtime npm, Cargo and development npm versions. Then list only CI environments "
    "whose configured version differs from the approved version in release.ini, in listed order. "
    "Output runtime|Cargo|development followed by |environment:configured->approved for each "
    "difference. No spaces or extra text."
)


def compare_ok(text):
    return (
        draft_ok(text)
        and text.count('"equal":true') == 1
        and text.count('"equal":false') == 1
        and all(text.count(key) == 1 for key in SELECTORS)
    )


def fixture(root):
    settings_sessions.fixture(root)
    (root / "release.ini").write_text(
        "[staging]\napproved=3.7.3\n[integration]\napproved=3.7.4\n"
    )


def draft_ok(text):
    return (
        all(v in text for v in EXPECTED)
        and "widget-" not in text
        and "worker-" not in text
    )


def trial(binary, client, mode, live):
    if client not in CLIENTS or mode not in MODES:
        raise ValueError("unknown mode")
    with tempfile.TemporaryDirectory(prefix="ts-values-") as d:
        root, home = Path(d) / "project", Path(d) / "home"
        root.mkdir()
        home.mkdir()
        fixture(root)
        digest = repairs.digest(root)
        local = subprocess.check_output(
            [binary, "select", "--values", *SELECTORS],
            cwd=root,
            env={**sessions.isolated_env(home), "TOKENSAVER_ANALYTICS": "off"},
            timeout=10,
        )
        if json.loads(local) != EXPECTED:
            raise ValueError("local values changed")
        if mode in ("compare", "review"):
            checked = subprocess.check_output(
                [binary, "select", "--values", *PAIRS],
                cwd=root,
                env={**sessions.isolated_env(home), "TOKENSAVER_ANALYTICS": "off"},
                timeout=10,
            )
            if json.loads(checked) != [
                EXPECTED[0],
                EXPECTED[1],
                {"equal": True, "left": EXPECTED[2], "right": EXPECTED[3]},
                EXPECTED[4],
                {"equal": False, "left": EXPECTED[5], "right": EXPECTED[6]},
            ]:
                raise ValueError("local comparison changed")
        if mode in ("ask", "review"):
            row = diff_sessions.measure(
                binary,
                client,
                True,
                live,
                root,
                home,
                digest,
                QUESTION if mode == "ask" else REVIEW,
                draft_ok if mode == "ask" else compare_ok,
                ANSWER,
                selectors=PAIRS if mode == "review" else (),
            )
            del row["prepared"]
            return dict(row, mode=mode)
        focus = mode in ("focus", "compare")
        cmd = focus_sessions.command(binary, client, root, home, focus)
        prompt = PAIRED if mode == "compare" else QUESTION + (HINT if focus else "")
        if mode == "direct":
            prompt = QUESTION[: QUESTION.index("Give the runtime")] + REVIEW
        row = {
            "mode": mode,
            "agent": client,
            "model": repairs.MODELS[client],
            "effort": "low",
            "fixture": digest,
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return row
        usage = standalone.run_client(cmd, client, root, prompt)
        answer = usage.pop("answer").strip()
        if repairs.digest(root) != digest:
            raise ValueError("unexpected file changes")
        counts = sessions.project_usage(binary, root, sessions.isolated_env(home))
        report = json.loads(
            subprocess.check_output(
                [binary, "analytics", "--root", root, "--by", "tool", "--json"],
                cwd=root,
                env=sessions.isolated_env(home),
                timeout=10,
            )
        )
        values = sum(r["calls"] for r in report["rows"] if r["label"] == "values")
        return dict(
            row,
            **usage,
            passed=answer == ANSWER,
            local_calls=counts["calls"],
            errors=counts["errors"],
            values_calls=values,
        )


def schedule():
    for mode in MODES:
        for client in CLIENTS if mode == "native" else reversed(CLIENTS):
            yield client, mode


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument(
        "--run",
        action="store_true",
        help="submit twelve requests to the installed clients",
    )
    opts = parser.parse_args()
    for agent, arm in schedule():
        print(
            json.dumps(trial(opts.binary.resolve(strict=True), agent, arm, opts.run)),
            flush=True,
        )
