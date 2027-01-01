"""One paired multi-name lookup per client; default validates offline only."""

import argparse
import ast
import json
import subprocess
import sys
import sysconfig
import tempfile
import tokenize
from pathlib import Path
from typing import NamedTuple

from cli_path import DEFAULT_BINARY
import edits
import multi_symbol_replay
import repairs
import sessions


class Case(NamedTuple):
    name: str
    client: str
    first: bool
    task: str
    expected: str
    names: tuple
    sources: dict
    runner: tuple


def library_cases():
    stdlib = Path(sysconfig.get_path("stdlib"))

    def source(relative):
        with tokenize.open(stdlib / relative) as stream:
            return stream.read()

    pathlib_files = sorted((stdlib / "pathlib").glob("*.py")) or [stdlib / "pathlib.py"]
    return (
        Case(
            "urlsplit-urlparse",
            "codex",
            True,
            "Compare `urlsplit` and `urlparse` on https://example.org/a;mode=fast?q=1#frag with allow_fragments=False. For each result give tuple length, path, params (none if absent), query and fragment (empty if absent), in that order. Separate fields with single spaces and results with one semicolon without spaces.",
            "5 /a;mode=fast none q=1#frag empty;6 /a mode=fast q=1#frag empty",
            ("urlsplit", "urlparse"),
            {
                "urllib/__init__.py": source("urllib/__init__.py"),
                "urllib/parse.py": source("urllib/parse.py"),
            },
            (
                sys.executable,
                "-S",
                "-c",
                "from urllib.parse import urlsplit,urlparse; u='https://example.org/a;mode=fast?q=1#frag'; a=urlsplit(u,allow_fragments=False); b=urlparse(u,allow_fragments=False); print(str(len(a))+' '+a.path+' '+getattr(a,'params','none')+' '+a.query+' '+(a.fragment or 'empty')+';'+str(len(b))+' '+b.path+' '+b.params+' '+b.query+' '+(b.fragment or 'empty'))",
            ),
        ),
        Case(
            "path-relative-check",
            "claude",
            False,
            "Compare `PurePosixPath.is_relative_to` and `PurePosixPath.relative_to` on a path with components srv, app and entry. For prefix srv give the containment boolean and relative path; for prefix tmp give the containment boolean and exception type from relative_to. Return those four values in order separated by spaces.",
            "True app/entry False ValueError",
            ("is_relative_to", "relative_to"),
            {
                path.relative_to(stdlib).as_posix(): source(
                    path.relative_to(stdlib).as_posix()
                )
                for path in pathlib_files
            },
            (
                sys.executable,
                "-S",
                "-c",
                """from pathlib import PurePosixPath
p = PurePosixPath('srv', 'app', 'entry')
inside = p.is_relative_to('srv')
relative = p.relative_to('srv')
outside = p.is_relative_to('tmp')
try:
    p.relative_to('tmp')
except ValueError as exc:
    error = type(exc).__name__
print(inside, relative, outside, error)
""",
            ),
        ),
        Case(
            "ntpath-drive-split",
            "opencode",
            True,
            "Compare `splitdrive` and `splitroot` on the Windows path C:\\folder\\file. Give each exact Python repr result in that order, separated by one semicolon without spaces around it.",
            "('C:', '\\\\folder\\\\file');('C:', '\\\\', 'folder\\\\file')",
            ("splitdrive", "splitroot"),
            {"ntpath.py": source("ntpath.py")},
            (
                sys.executable,
                "-S",
                "-c",
                "import ntpath; p=r'C:\\folder\\file'; print(repr(ntpath.splitdrive(p))+';'+repr(ntpath.splitroot(p)))",
            ),
        ),
    )


def implementation_cases():
    # Same fixtures, different tasks. These ask about actual implementation
    # identifiers rather than a prediction of runtime values.
    questions = (
        (
            "Compare the implementations of `urlsplit` and `urlparse`. Give the two exact constructor names they use to create their public tuples before coercion, in that order.",
            "SplitResult ParseResult",
        ),
        (
            "Compare the implementations of `PurePosixPath.is_relative_to` and `PurePosixPath.relative_to`. Name the self attribute checked by the final membership test in the first and the self method invoked by the last statement in the second, in order. Omit the receiver and parentheses.",
            "parents _from_parsed_parts",
        ),
        (
            "Compare the implementations of `splitdrive` and `splitroot`. Name the last two locals added together by the former in expression order, then the variable holding the separator-normalized path in the Python fallback of the latter.",
            "root tail normp",
        ),
    )
    for case, (task, expected) in zip(library_cases(), questions, strict=True):
        yield case._replace(
            name="source-" + case.name,
            task=task + " Separate names with one space.",
            expected=expected,
            runner=(),
        )


def write_project(root, case):
    root.mkdir(parents=True)
    for name, body in case.sources.items():
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(body, encoding="utf-8")


def verify(case, root):
    if not case.runner:
        definitions = {
            node.name: node
            for source in case.sources.values()
            for node in ast.walk(ast.parse(source))
            if isinstance(node, ast.FunctionDef) and node.name in case.names
        }
        a, b = (definitions[name] for name in case.names)
        if case.client == "codex":
            fields = [fn.body[-2].value.func.id for fn in (a, b)]
        elif case.client == "claude":
            fields = [
                a.body[-1].value.values[-1].comparators[0].attr,
                b.body[-1].value.func.attr,
            ]
        else:
            addition = a.body[-1].value.elts[-1]
            normalized = next(
                n
                for n in b.body
                if isinstance(n, ast.Assign)
                and isinstance(n.value, ast.Call)
                and getattr(n.value.func, "attr", "") == "replace"
            )
            fields = [addition.left.id, addition.right.id, normalized.targets[0].id]
        if " ".join(fields) != case.expected:
            raise ValueError(f"source version mismatch for {case.name}")
        return case.expected
    result = subprocess.run(
        [case.runner[0], "-I", "-B", *case.runner[1:]],
        cwd=root,
        text=True,
        capture_output=True,
        check=False,
        timeout=10,
    )
    if result.returncode or result.stdout.strip() != case.expected:
        raise ValueError(f"runtime oracle mismatch for {case.name}")
    return result.stdout.strip()


def grade(answer, expected):
    return sessions.clean_answer(answer) == expected


def prepared_prompt(binary, case, root, home, task):
    flags = ["--trace-inputs"] if case.runner else []
    prompt = subprocess.check_output(
        [
            str(binary),
            "brief",
            "--auto",
            *flags,
            "--agent",
            case.client,
            "--task",
            task,
        ],
        cwd=root,
        text=True,
        env=sessions.isolated_env(home),
        timeout=20,
    )
    if not prompt.endswith("\nTask\n" + task + "\n"):
        raise ValueError(f"incomplete prepared prompt for {case.name}")
    evidence = prompt.rsplit("\nTask\n", 1)[0]
    actual = multi_symbol_replay.decode_evidence(evidence)
    check_bodies(case, actual)
    return prompt


def check_bodies(case, actual):
    # Validate the precise source ranges independently of the CLI's parser.
    # A line mentioning both names may still omit the actual implementation.
    wanted = list(case.names)
    if case.name == "urlsplit-urlparse":
        wanted.extend(["_urlsplit", "_urlparse", "_splitparams"])
    for name in wanted:
        found = False
        for path, source in case.sources.items():
            lines = source.split("\n")
            for node in ast.walk(ast.parse(source)):
                if (
                    not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef))
                    or node.name != name
                ):
                    continue
                found = True
                start = min([node.lineno] + [d.lineno for d in node.decorator_list])
                for number in range(start, node.end_lineno + 1):
                    if actual.get((path, number)) != lines[number - 1]:
                        raise ValueError(f"missing {name} body at {path}:{number}")
        if not found:
            raise ValueError(f"no definition for {name} in {case.name}")
    if case.name == "urlsplit-urlparse":
        path = "urllib/parse.py"
        lines = case.sources[path].split("\n")
        binding = next(
            n
            for n in ast.parse(case.sources[path]).body
            if isinstance(n, ast.Assign)
            and any(getattr(t, "id", None) == "uses_params" for t in n.targets)
        )
        for number in range(binding.lineno, binding.end_lineno + 1):
            if actual.get((path, number)) != lines[number - 1]:
                raise ValueError("incomplete URL parameter scheme table")


def trial(binary, case, enabled, live=False, *, client_call=None):
    task = (
        case.task
        + " Return only the requested values, with no labels or explanation. Read project files only. Do not edit files or access the network."
    )
    with tempfile.TemporaryDirectory(prefix="ts-multi-lookup-") as temp:
        root, home = Path(temp) / "project", Path(temp) / "home"
        home.mkdir()
        write_project(root, case)
        verify(case, root)
        fixture = repairs.digest(root)
        prompt = prepared_prompt(binary, case, root, home, task) if enabled else task
        row = {
            "case": case.name,
            "agent": case.client,
            "model": repairs.MODELS[case.client],
            "enabled": enabled,
            "fixture": fixture,
            "prompt_bytes": len(prompt.encode()),
            "prepared": enabled,
        }
        if not live:
            return row
        if case.client == "opencode":
            usage = edits.invoke_free(root, home, prompt, True)
        else:
            row["effort"] = "medium" if case.client == "codex" else "low"
            usage = (client_call or repairs.invoke)(
                case.client,
                root,
                home,
                None,
                prompt,
                False,
                pipe=True,
                effort=row["effort"],
            )
        answer = usage.pop("answer")
        row.update(usage)
        row["passed"] = grade(answer, case.expected)
        if not row["passed"]:
            row["whitespace_only"] = "".join(
                sessions.clean_answer(answer).split()
            ) == "".join(case.expected.split())
        if repairs.digest(root) != fixture:
            raise ValueError("client modified public source fixture")
        return row


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument(
        "--run",
        action="store_true",
        help="run the paired clients; provider charges may apply",
    )
    parser.add_argument("--client", choices=repairs.MODELS)
    parser.add_argument(
        "--trace-inputs",
        action="store_true",
        help="run the experimental concrete-input comparison suite",
    )
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    for case in library_cases() if args.trace_inputs else implementation_cases():
        if args.client and args.client != case.client:
            continue
        if args.run and case.client == "opencode":
            edits.check_catalog()
        order = (case.first, not case.first)
        for enabled in order:
            print(json.dumps(trial(binary, case, enabled, live=args.run)), flush=True)


if __name__ == "__main__":
    main()
