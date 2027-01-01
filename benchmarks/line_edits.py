"""Paired native-edit versus matched-context proposal study; offline by default."""

import argparse
import json
import re
import subprocess
import tempfile
from pathlib import Path
from typing import NamedTuple

import edits
import line_behavior
import repairs
import sessions


class Change(NamedTuple):
    filename: str
    before: str
    after: tuple


class Case(NamedTuple):
    name: str
    client: str
    first: bool
    goal: str
    matches: tuple
    sources: dict
    changes: tuple


CASES = (
    Case(
        "delay-units",
        "codex",
        True,
        "Migrate internal jobs from integer seconds to integer milliseconds under delay_ms. Public options and wire rows stay in seconds under delay_s. Wire delays must be nonnegative integers (reject booleans, None, floats and negatives with ValueError). In options only, missing or None uses the 2-second default, explicit zero stays zero, and negatives still fail. Convert once when options or wire data enter internal jobs, convert back at wire and display boundaries, and pass internal milliseconds directly to the scheduler. Keep pending false at zero.",
        ("delay_s", "isinstance"),
        {
            "settings.py": """DEFAULT_DELAY_S = 2


def make_job(name, options):
    value = options.get("delay_s") or DEFAULT_DELAY_S
    if value < 0:
        raise ValueError("negative delay")
    return {"name": name, "delay_s": value}
""",
            "queue.py": """def enqueue(job, schedule):
    return schedule(job["name"], job["delay_s"] * 1000)
""",
            "wire.py": """def _wire_ms(value):
    if not isinstance(value, int) or value < 0:
        raise ValueError("invalid delay_s")
    return value * 1000


def encode(job):
    return {"name": job["name"], "delay_s": job["delay_s"]}


def decode(row):
    return {"name": row["name"], "delay_s": row["delay_s"]}
""",
            "screen.py": """def label(job):
    return f"{job['name']}:{job['delay_s']}s"
""",
            "metrics.py": """def pending(job):
    return job["delay_s"] > 0
""",
        },
        (
            Change(
                "settings.py",
                '    value = options.get("delay_s") or DEFAULT_DELAY_S',
                (
                    '    value = DEFAULT_DELAY_S if options.get("delay_s") is None else options["delay_s"]',
                ),
            ),
            Change(
                "settings.py",
                '    return {"name": name, "delay_s": value}',
                ('    return {"name": name, "delay_ms": value * 1000}',),
            ),
            Change(
                "queue.py",
                '    return schedule(job["name"], job["delay_s"] * 1000)',
                ('    return schedule(job["name"], job["delay_ms"])',),
            ),
            Change(
                "wire.py",
                '    return {"name": job["name"], "delay_s": job["delay_s"]}',
                (
                    '    return {"name": job["name"], "delay_s": job["delay_ms"] // 1000}',
                ),
            ),
            Change(
                "wire.py",
                '    return {"name": row["name"], "delay_s": row["delay_s"]}',
                (
                    '    return {"name": row["name"], "delay_ms": _wire_ms(row["delay_s"])}',
                ),
            ),
            Change(
                "wire.py",
                "    if not isinstance(value, int) or value < 0:",
                ("    if type(value) is not int or value < 0:",),
            ),
            Change(
                "screen.py",
                "    return f\"{job['name']}:{job['delay_s']}s\"",
                ("    return f\"{job['name']}:{job['delay_ms'] // 1000}s\"",),
            ),
            Change(
                "metrics.py",
                '    return job["delay_s"] > 0',
                ('    return job["delay_ms"] > 0',),
            ),
        ),
    ),
    Case(
        "label-identity",
        "claude",
        False,
        "Use one shared key function for every label identity check. Strip outer whitespace and use Unicode case folding, ignore blank labels and blank queries, preserve the original first spelling in both unique and by_key results, and keep first-seen order. Do not collapse internal whitespace.",
        ("label", "normalized"),
        {
            "normalize.py": """def key(label):
    return label.lower()
""",
            "collect.py": """from normalize import key


def unique(labels):
    seen = set()
    result = []
    for label in labels:
        normalized = label.lower()
        if normalized not in seen:
            seen.add(normalized)
            result.append(label)
    return result
""",
            "lookup.py": """from normalize import key


def contains(labels, query):
    return query.lower() in {label.lower() for label in labels}
""",
            "cache.py": """from normalize import key


def by_key(labels):
    result = {}
    for label in labels:
        result[label.lower()] = label
    return result
""",
            "report.py": """from normalize import key


def display_key(label):
    return label.lower()
""",
        },
        (
            Change(
                "normalize.py",
                "    return label.lower()",
                ("    return label.strip().casefold()",),
            ),
            Change(
                "collect.py",
                "        normalized = label.lower()",
                ("        normalized = key(label)",),
            ),
            Change(
                "collect.py",
                "        if normalized not in seen:",
                ("        if normalized and normalized not in seen:",),
            ),
            Change(
                "lookup.py",
                "    return query.lower() in {label.lower() for label in labels}",
                (
                    "    normalized = key(query)",
                    "    return bool(normalized) and normalized in {key(label) for label in labels if key(label)}",
                ),
            ),
            Change(
                "cache.py",
                "        result[label.lower()] = label",
                (
                    "        normalized = key(label)",
                    "        if normalized:",
                    "            result.setdefault(normalized, label)",
                ),
            ),
            Change("report.py", "    return label.lower()", ("    return key(label)",)),
        ),
    ),
    Case(
        "pagination-contract",
        "opencode",
        True,
        "Make pagination consistent across request parsing, storage queries, counts, links, and response metadata. Public page numbers are one-based, offsets are zero-based, invalid page numbers still fail, page count rounds up (and is zero for no rows), previous is absent on page one, and next is absent on the final page. Use None for absent links, default to page 1 and preserve the response fields and default size.",
        ("page", "total // size"),
        {
            "request.py": """def parse_page(params):
    page = int(params.get("page", 0))
    size = int(params.get("size", 20))
    if page < 1 or size < 1:
        raise ValueError("invalid page")
    return page, size
""",
            "query.py": """def offset_for(page, size):
    return page * size
""",
            "count.py": """def page_count(total, size):
    return total // size
""",
            "links.py": """def page_links(page, pages):
    previous = page - 1 if page > 0 else None
    next_page = page + 1 if page < pages else page
    return previous, next_page
""",
            "response.py": """def metadata(page, size, total):
    pages = total // size
    return {"page": page, "size": size, "pages": pages, "next": page + 1}
""",
        },
        (
            Change(
                "request.py",
                '    page = int(params.get("page", 0))',
                ('    page = int(params.get("page", 1))',),
            ),
            Change(
                "query.py", "    return page * size", ("    return (page - 1) * size",)
            ),
            Change(
                "count.py",
                "    return total // size",
                ("    return (total + size - 1) // size if total else 0",),
            ),
            Change(
                "links.py",
                "    previous = page - 1 if page > 0 else None",
                ("    previous = page - 1 if page > 1 else None",),
            ),
            Change(
                "links.py",
                "    next_page = page + 1 if page < pages else page",
                ("    next_page = page + 1 if page < pages else None",),
            ),
            Change(
                "response.py",
                "    pages = total // size",
                ("    pages = (total + size - 1) // size if total else 0",),
            ),
            Change(
                "response.py",
                '    return {"page": page, "size": size, "pages": pages, "next": page + 1}',
                (
                    '    return {"page": page, "size": size, "pages": pages, "next": page + 1 if page < pages else None}',
                ),
            ),
        ),
    ),
)


def targets(case):
    return tuple(case.sources)


def task_for(case):
    return (
        case.goal
        + " Target files, in order: "
        + ", ".join(targets(case))
        + ". Match literals: "
        + ", ".join(case.matches)
        + ". Make only the requested changes. Preserve unrelated behavior. Do not run commands that change state outside the listed files or access the network. Tests are run separately."
    )


def write_project(root, case):
    root.mkdir(parents=True, exist_ok=True)
    for name, source in case.sources.items():
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(source, encoding="utf-8")


def match_flags(case):
    return [item for literal in case.matches for item in ("--match", literal)]


def prompt_command(binary, root, home, case):
    return subprocess.run(
        [str(binary), *command_args("prompt", case)],
        cwd=root,
        env=sessions.isolated_env(home),
        text=True,
        capture_output=True,
        check=False,
        timeout=20,
    )


def diff_command(binary, root, home, case, reply):
    return subprocess.run(
        [str(binary), *command_args("diff", case)],
        cwd=root,
        env=sessions.isolated_env(home),
        input=reply,
        text=True,
        capture_output=True,
        check=False,
        timeout=20,
    )


def base_from_prompt(prompt):
    match = re.search(r'\["([0-9a-f]{20})",', prompt)
    if not match:
        raise ValueError("patch prompt omitted proposal base")
    return match.group(1)


def expected_contents(case):
    result = dict(case.sources)
    for change in case.changes:
        source = result[change.filename]
        lines = source.splitlines(keepends=True)
        matching = [
            i for i, line in enumerate(lines) if line.rstrip("\r\n") == change.before
        ]
        if len(matching) != 1:
            raise ValueError(f"fixture line must occur once: {change.filename}")
        index = matching[0]
        newline = (
            "\r\n"
            if lines[index].endswith("\r\n")
            else "\n"
            if lines[index].endswith("\n")
            else ""
        )
        lines[index : index + 1] = [line + newline for line in change.after]
        result[change.filename] = "".join(lines)
    return result


def proposal(case, root, base):
    indexes = {name: number for number, name in enumerate(targets(case), 1)}
    items = [base]
    for change in case.changes:
        source = (root / change.filename).read_text(encoding="utf-8")
        items.append(
            [
                indexes[change.filename],
                sources_line_number(source, change.before),
                list(change.after),
            ]
        )
    return json.dumps(items, separators=(",", ":"))


def sources_line_number(source, target):
    matches = [i + 1 for i, line in enumerate(source.splitlines()) if line == target]
    if len(matches) != 1:
        raise ValueError("proposal source line must occur once")
    return matches[0]


def command_args(command, case):
    if command == "prompt":
        return [
            "patch",
            "prompt",
            "--task",
            task_for(case),
            *match_flags(case),
            *targets(case),
        ]
    if command == "diff":
        return ["patch", "diff", *match_flags(case), *targets(case)]
    raise ValueError("command must be prompt or diff")


def apply_diff(root, diff, home):
    env = {**sessions.isolated_env(home), "GIT_CONFIG_NOSYSTEM": "1"}
    for args in (("--check",), ()):
        result = subprocess.run(
            ["git", "apply", *args, "-"],
            cwd=root,
            env=env,
            input=diff,
            text=True,
            capture_output=True,
            check=False,
            timeout=15,
        )
        if result.returncode:
            return False
    return True


def guarded(root, case):
    return set(root.iterdir()) == {root / name for name in targets(case)} and all(
        not path.is_symlink() and path.is_file() and path.stat().st_size <= 32768
        for path in root.iterdir()
    )


def exact_expected(root, case, expected):
    return guarded(root, case) and all(
        (root / name).read_bytes() == expected[name].encode() for name in targets(case)
    )


def known_proposal(binary, case, behavior=False):
    with tempfile.TemporaryDirectory(prefix="ts-line-reference-") as temp:
        root, home = Path(temp) / "project", Path(temp) / "home"
        home.mkdir()
        write_project(root, case)
        expected = expected_contents(case)
        if behavior and line_behavior.verify(root, case):
            raise ValueError("broken fixture passed behavioral tests")
        if any(
            not any(
                match in line for match in case.matches for line in body.splitlines()
            )
            for body in case.sources.values()
        ):
            raise ValueError("match literal absent from a target file")
        prompt = prompt_command(binary, root, home, case)
        if prompt.returncode:
            raise ValueError(f"patch prompt failed: {prompt.stderr.strip()}")
        reply = proposal(case, root, base_from_prompt(prompt.stdout))
        diff = diff_command(binary, root, home, case, reply)
        if diff.returncode or not apply_diff(root, diff.stdout, home):
            raise ValueError(f"known proposal failed for {case.name}")
        if not exact_expected(root, case, expected):
            raise ValueError(
                f"known proposal differs from expected files for {case.name}"
            )
        if behavior and not line_behavior.verify(root, case):
            raise ValueError(f"check bubblewrap and reference behavior for {case.name}")
        return {
            "case": case.name,
            "agent": case.client,
            "enabled": True,
            "reference": True,
            "files": len(targets(case)),
            "edits": len(case.changes),
            "prompt_bytes": len(prompt.stdout.encode()),
            "proposal_bytes": len(reply.encode()),
            "diff_bytes": len(diff.stdout.encode()),
            "passed": True,
        }


def invoke(case, root, home, prompt, prepared, *, client_call=None):
    effort = (
        None
        if case.client == "opencode"
        else "medium"
        if case.client == "codex"
        else "low"
    )
    if case.client == "opencode":
        usage = edits.invoke_free(root, home, prompt, prepared)
    else:
        usage = (client_call or repairs.invoke)(
            case.client,
            root,
            home,
            None,
            prompt,
            False,
            pipe=True,
            effort=effort,
            edit=not prepared,
        )
    answer = usage.pop("answer")
    return usage, answer, effort


def run_arm(binary, case, prepared, *, client_call=None):
    with tempfile.TemporaryDirectory(prefix="ts-line-arm-") as temp:
        root, home = Path(temp) / "project", Path(temp) / "home"
        home.mkdir()
        write_project(root, case)
        expected = expected_contents(case)
        before = repairs.digest(root)
        if prepared:
            prompt_result = prompt_command(binary, root, home, case)
            if prompt_result.returncode:
                raise ValueError(f"patch prompt failed for {case.name}")
            prompt = prompt_result.stdout
        else:
            prompt = (
                task_for(case)
                + " Edit the listed files in place. Do not change unrelated lines."
            )
        usage, answer, effort = invoke(
            case, root, home, prompt, prepared, client_call=client_call
        )
        applied = False
        stage = "unexpected files"
        if guarded(root, case):
            if prepared:
                if repairs.digest(root) != before:
                    raise ValueError("prepared arm modified fixture")
                diff = diff_command(binary, root, home, case, answer)
                if answer.strip() == "[]":
                    stage = "declined"
                elif diff.returncode:
                    # Fixed categories only. Never store raw proposals or file content.
                    stage = next(
                        (
                            msg
                            for msg in (
                                "base mismatch",
                                "one JSON array",
                                "matching line",
                                "overlapping edits",
                                "replacement must change",
                                "expected an array",
                                "expected [target",
                                "sensitive data",
                            )
                            if msg in diff.stderr
                        ),
                        "other proposal error",
                    )
                else:
                    stage = "git apply"
                    applied = apply_diff(root, diff.stdout, home)
            else:
                stage = "no edits"
                applied = repairs.digest(root) != before
        behavior_failure = line_behavior.diagnose(root, case) if applied else None
        passed = applied and behavior_failure is None
        return {
            **usage,
            "case": case.name,
            "agent": case.client,
            "model": repairs.MODELS[case.client],
            "effort": effort,
            "enabled": prepared,
            "files": len(targets(case)),
            "matches": list(case.matches),
            "fixture": before,
            "prompt_bytes": len(prompt.encode()),
            "applied": applied,
            "failure": None if passed else behavior_failure if applied else stage,
            "exact_bytes": applied and exact_expected(root, case, expected),
            "passed": passed,
        }


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument(
        "--run", action="store_true", help="invoke the assigned clients"
    )
    parser.add_argument("--client", choices=tuple(repairs.MODELS))
    parser.add_argument(
        "--verify",
        action="store_true",
        help="check reference behavior in Linux bubblewrap",
    )
    parser.add_argument(
        "--prepared-only",
        action="store_true",
        help="with --run repeat the proposal arm on its own",
    )
    args = parser.parse_args(argv)
    if args.prepared_only and not args.run:
        parser.error("--prepared-only requires --run")
    binary = args.binary.resolve(strict=True)
    cases = [
        case for case in CASES if args.client is None or case.client == args.client
    ]
    if args.run and any(case.client == "opencode" for case in cases):
        edits.check_catalog()
    for case in cases:
        reference = known_proposal(binary, case, args.run or args.verify)
        if not args.run:
            print(json.dumps(reference), flush=True)
        else:
            for prepared in (
                (True,) if args.prepared_only else (case.first, not case.first)
            ):
                print(json.dumps(run_arm(binary, case, prepared)), flush=True)


if __name__ == "__main__":
    main()
