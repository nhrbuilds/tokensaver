"""Preview locally. --run opts into a native and a prepared synthetic session."""

import argparse
import json
import tempfile
from pathlib import Path

import diff_sessions
import repairs

QUESTION = (
    "What queue versions are pinned at package.json#/dependencies/@sample~1queue "
    "and Cargo.toml#/dependencies/queue/version "
    "and ci.yaml#/jobs/integration/steps/1/env/QUEUE_VERSION? "
    "Use the part after # as a JSON Pointer, with zero-based indices and ~1 for slash. "
    "Return the three exact versions in that order, separated by commas, no spaces."
)


def fixture(root):
    deps = {f"widget-{i}": f"2.{i}.0" for i in range(65)}
    deps["@sample/queue"] = "3.7.5"
    package = {
        "name": "atlas",
        "dependencies": deps,
        "devDependencies": {"@sample/queue": "3.7.8"},
    }
    (root / "package.json").write_text(json.dumps(package, indent=2) + "\n")
    cargo = "[package]\nname='atlas'\nversion='1.0.0'\n\n[dependencies]\n"
    cargo += "".join(f"worker-{i} = '0.{i}.1'\n" for i in range(40))
    cargo += "[dependencies.queue]\nversion = '3.7.6'\n[dev-dependencies.queue]\nversion = '3.7.9'\n"
    (root / "Cargo.toml").write_text(cargo)
    ci = "jobs:\n"
    for name, version in (
        ("unit", "3.7.3"),
        ("integration", "3.7.4"),
        ("staging", "3.7.2"),
    ):
        ci += f"  {name}:\n    steps:\n      - run: check\n        env:\n          QUEUE_VERSION: '3.7.1'\n      - run: verify\n        env:\n          QUEUE_VERSION: '{version}'\n"
    (root / "ci.yaml").write_text(ci)


def verify(prompt):
    return all(f"3.7.{i}" in prompt for i in (4, 5, 6)) and not any(
        f"3.7.{i}" in prompt for i in (1, 2, 3, 8, 9)
    )


def trial(binary, agent, prepared, live):
    with tempfile.TemporaryDirectory(prefix="ts-manifest-session-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        fixture(root)
        return diff_sessions.measure(
            binary,
            agent,
            prepared,
            live,
            root,
            home,
            repairs.digest(root),
            QUESTION,
            verify,
            "3.7.5,3.7.6,3.7.4",
        )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--run", choices=["codex", "claude"])
    args = parser.parse_args()
    for agent in ("codex", "claude"):
        if args.run and args.run != agent:
            continue
        for prepared in (agent == "codex", agent != "codex"):
            print(
                json.dumps(
                    trial(
                        args.binary.resolve(strict=True),
                        agent,
                        prepared,
                        bool(args.run),
                    )
                ),
                flush=True,
            )
