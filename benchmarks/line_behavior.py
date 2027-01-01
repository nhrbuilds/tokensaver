"""Behavior checks run only in edits.verify's read-only Linux sandbox."""

import edits

TESTS = {
    "delay-units": """from settings import make_job
from queue import enqueue
from wire import encode, decode
from screen import label
from metrics import pending
for options in ({}, {"delay_s": None}):
    # invariant: DELAY_OPTIONS_DEFAULT
    assert make_job("test", options) == {"name": "test", "delay_ms": 2000}
# invariant: DELAY_OPTIONS_ZERO
assert make_job("test", {"delay_s": 0}) == {"name": "test", "delay_ms": 0}
try:
    make_job("test", {"delay_s": -1})
except ValueError:
    pass
else:
    # invariant: DELAY_NEGATIVE_OPTION
    raise AssertionError("negative delay accepted")
for invalid in (None, True, False, 0.5, -1):
    try:
        decode({"name": "job", "delay_s": invalid})
    except ValueError:
        continue
    # invariant: DELAY_WIRE_TYPE
    raise AssertionError("invalid wire delay accepted")
for n in (0, 1, 2, 13, 9007199254740993):
    wire = {"name": "sample", "delay_s": n}
    internal = {"name": "sample", "delay_ms": 1000*n}
    for actual in (make_job("sample", {"delay_s": n}), decode(wire)):
        # invariant: DELAY_WIRE_CONVERSION
        assert actual == internal and type(actual["delay_ms"]) is int
    # invariant: DELAY_WIRE_ROUNDTRIP
    assert encode(internal) == wire and type(encode(internal)["delay_s"]) is int
    # invariant: DELAY_DISPLAY_SECONDS
    assert label(internal) == f"sample:{n}s"
    # invariant: DELAY_ZERO_PENDING
    assert pending(internal) is bool(n)
    # invariant: DELAY_SCHEDULER_MILLISECONDS
    assert enqueue(internal, lambda *args: args) == ("sample", 1000*n)
""",
    "label-identity": """from normalize import key
from collect import unique
from lookup import contains
from cache import by_key
from report import display_key
values = ["  Straße ", "STRASSE", " ", "", "A  B", " a b ", "a  b"]
expected = {"strasse": values[0], "a  b": values[4], "a b": values[5]}
for data in ([], ["", " "], values):
    want = expected if data == values else {}
    # invariant: LABEL_COLLECTION_FIRST_SPELLING
    assert unique(data) == list(want.values())
    # invariant: LABEL_CACHE_FIRST_SPELLING
    assert list(by_key(data).items()) == list(want.items())
    for q in (" STRASSE ", "straße", "A B", "A  b", "A   B", " ", "", "absent"):
        normal = q.strip().casefold()
        # invariant: LABEL_SHARED_NORMALIZATION
        assert key(q) == display_key(q) == normal
        # invariant: LABEL_LOOKUP
        assert contains(data, q) is (normal in want)
""",
    "pagination-contract": """from request import parse_page
from query import offset_for
from count import page_count
from links import page_links
from response import metadata
# invariant: PAGE_DEFAULTS
assert parse_page({}) == (1, 20)
# invariant: PAGE_PARSE
assert parse_page({"page": "3", "size": "9"}) == (3, 9)
for invalid in ({"page": 0}, {"page": -1}, {"page": "x"}, {"size": 0}):
    try:
        parse_page(invalid)
    except ValueError:
        continue
    # invariant: PAGE_INVALID_INPUT
    raise AssertionError("invalid page accepted")
for total in (0, 1, 9, 10, 11, 39, 40, 41, 9007199254740993):
    for size in (1, 5, 10, 20):
        pages = -(-total // size)
        # invariant: PAGE_COUNT_CEILING
        assert type(page_count(total, size)) is int and page_count(total, size) == pages
        for page in (1, max(1, pages-1), max(1, pages)):
            # invariant: PAGE_OFFSET
            assert offset_for(page, size) == (page-1)*size
            prev = None if page == 1 else page-1
            nxt = page+1 if page < pages else None
            # invariant: PAGE_LINKS
            assert page_links(page, pages) == (prev, nxt)
            # invariant: PAGE_METADATA
            assert metadata(page, size, total) == dict(page=page, size=size, pages=pages, next=nxt)
""",
}


def fixture_case(case):
    return edits.Case(
        case.name,
        case.client,
        case.first,
        case.goal,
        tuple(edits.Edit(name, text, "", "") for name, text in case.sources.items()),
        TESTS[case.name],
    )


def verify(root, case):
    return edits.verify(root, fixture_case(case))


def diagnostic_labels(case):
    result = {}
    lines = TESTS[case.name].splitlines()
    for index, line in enumerate(lines):
        marker = line.strip()
        if not marker.startswith("# invariant: "):
            continue
        label = marker.removeprefix("# invariant: ")
        for next_index in range(index + 1, len(lines)):
            code = lines[next_index].strip()
            if code and not code.startswith("#"):
                result[next_index + 1] = label
                break
    return result


def diagnose(root, case):
    fixture = fixture_case(case)
    if edits.verify(root, fixture):
        return None
    return (
        edits.verify_diagnostic(root, fixture, diagnostic_labels(case)) or "TEST_FAILED"
    )
