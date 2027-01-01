"""Shared benchmark provenance: recording fields, digests and consistency checks.

New recordings carry a run identifier, the tested binary and benchmark digests,
per-task fixture and prompt digests, a sanitized configuration digest, the
client version and a UTC timestamp. Configuration hashes drop credentials and
private configuration content. Legacy recordings without these fields remain
readable, but cannot qualify for a new release claim.
"""

import hashlib
import json
import re
import subprocess
import uuid
from datetime import UTC, datetime, timedelta
from pathlib import Path

PROVENANCE_KEYS = (
    "run_id",
    "git_commit",
    "binary_sha256",
    "benchmark_sha256",
    "fixture_sha256",
    "prompt_sha256",
    "configuration_sha256",
    "client_version",
    "timestamp",
)
DIGEST_FIELDS = (
    "binary_sha256",
    "benchmark_sha256",
    "fixture_sha256",
    "prompt_sha256",
    "configuration_sha256",
)
SINGLE_FIELDS = (
    "run_id",
    "git_commit",
    "binary_sha256",
    "benchmark_sha256",
    "configuration_sha256",
    "client_version",
)

_RUN_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9._:-]{0,127}")
_COMMIT = re.compile(r"(?:[0-9a-f]{40}|[0-9a-f]{64})")
_DIGEST = re.compile(r"[0-9a-f]{64}")
_HEX_HASH = re.compile(r"[0-9a-f]{40}|[0-9a-f]{64}")
_SENSITIVE_KEY = re.compile(
    r"(?i)(?:^|[_-])(?:api[_-]?key|secret|password|passwd|tokens?|credentials?|"
    r"authorization|cookie|private[_-]?key|access[_-]?key|bearer|oauth|"
    r"session[_-]?id)(?:$|[_-])"
)
_BEARER = re.compile(r"(?i)\bBearer\s+\S+")
_URL_CREDENTIAL = re.compile(r"://[^/\s@]*:[^/\s@]*@")
_LONG_SECRET = re.compile(r"[A-Za-z0-9_+=-]{32,}")


def sha256_bytes(data):
    return hashlib.sha256(data).hexdigest()


def sha256_file(path):
    return sha256_bytes(Path(path).read_bytes())


def text_digest(text):
    return sha256_bytes(text.encode("utf-8"))


def canonical_json(value):
    return json.dumps(
        value, sort_keys=True, separators=(",", ":"), ensure_ascii=False
    )


def digest_value(value):
    return text_digest(canonical_json(value))


def benchmark_digest(paths):
    files = {}
    for path in sorted(Path(p).resolve() for p in paths):
        files[path.name] = sha256_file(path)
    return digest_value(files)


def sanitize_configuration(value):
    """Remove credential keys and redact secret-shaped values before hashing."""
    if isinstance(value, dict):
        clean = {}
        for key in sorted(value, key=str):
            if _SENSITIVE_KEY.search(str(key)):
                continue
            clean[str(key)] = sanitize_configuration(value[key])
        return clean
    if isinstance(value, (list, tuple)):
        return [sanitize_configuration(item) for item in value]
    if isinstance(value, str):
        text = _BEARER.sub("Bearer [redacted]", value)
        text = _URL_CREDENTIAL.sub("://[redacted]@", text)
        if _HEX_HASH.fullmatch(text):
            return text
        return _LONG_SECRET.sub("[redacted]", text)
    if value is None or isinstance(value, (bool, int, float)):
        return value
    return str(value)


def configuration_digest(configuration):
    return digest_value(sanitize_configuration(configuration))


def fixture_digest(root, prompt):
    """Digest generated task files and the base task prompt."""
    root = Path(root)
    files = []
    for path in sorted(p for p in root.rglob("*") if p.is_file()):
        relative = path.relative_to(root).as_posix()
        files.append([relative, sha256_file(path)])
    return digest_value({"files": files, "prompt": prompt})


def new_run_id():
    return uuid.uuid4().hex


def utc_timestamp():
    return datetime.now(UTC).isoformat().replace("+00:00", "Z")


def git_commit(root):
    result = subprocess.run(
        ["git", "rev-parse", "HEAD"],
        cwd=Path(root),
        check=True,
        capture_output=True,
        text=True,
        timeout=10,
    )
    commit = result.stdout.strip()
    if not _COMMIT.fullmatch(commit):
        raise ValueError("git commit is not a full hash")
    return commit


def study_provenance(
    *,
    run_id,
    git_commit,
    binary_sha256,
    benchmark_sha256,
    configuration_sha256,
    client_version,
):
    return {
        "run_id": run_id,
        "git_commit": git_commit,
        "binary_sha256": binary_sha256,
        "benchmark_sha256": benchmark_sha256,
        "configuration_sha256": configuration_sha256,
        "client_version": client_version,
    }


def collection_format(rows):
    """Classify a collection as legacy or modern and reject mixed formats."""
    kinds = set()
    for index, row in enumerate(rows):
        present = {key for key in PROVENANCE_KEYS if key in row}
        if not present:
            kinds.add("legacy")
        elif present == set(PROVENANCE_KEYS):
            kinds.add("modern")
        else:
            missing = sorted(set(PROVENANCE_KEYS) - present)
            raise ValueError(
                f"row {index}: incomplete benchmark provenance, missing "
                + ", ".join(missing)
            )
    if len(kinds) > 1:
        raise ValueError("mixed legacy and modern recording formats")
    return next(iter(kinds)) if kinds else "legacy"


def _parse_utc_timestamp(index, timestamp):
    if not isinstance(timestamp, str) or "T" not in timestamp:
        raise ValueError(f"row {index}: invalid timestamp")
    normalized = timestamp[:-1] + "+00:00" if timestamp.endswith("Z") else timestamp
    try:
        parsed = datetime.fromisoformat(normalized)
    except ValueError:
        raise ValueError(f"row {index}: invalid timestamp") from None
    if parsed.tzinfo is None or parsed.utcoffset() != timedelta(0):
        raise ValueError(f"row {index}: timestamp must be UTC")


def validate_modern(rows):
    """Validate one modern recording collection. Return its shared identity."""
    for index, row in enumerate(rows):
        run_id = row.get("run_id")
        if not isinstance(run_id, str) or not _RUN_ID.fullmatch(run_id):
            raise ValueError(f"row {index}: invalid run_id")
        commit = row.get("git_commit")
        if not isinstance(commit, str) or not _COMMIT.fullmatch(commit):
            raise ValueError(f"row {index}: invalid git_commit")
        for field in DIGEST_FIELDS:
            value = row.get(field)
            if not isinstance(value, str) or not _DIGEST.fullmatch(value):
                raise ValueError(f"row {index}: invalid {field}")
        version = row.get("client_version")
        if not isinstance(version, str) or not version.strip() or len(version) > 128:
            raise ValueError(f"row {index}: invalid client_version")
        _parse_utc_timestamp(index, row.get("timestamp"))
        model = row.get("model")
        if not isinstance(model, str) or not model:
            raise ValueError(f"row {index}: missing model")
        if "fixture_verified" in row and type(row["fixture_verified"]) is not bool:
            raise ValueError(f"row {index}: fixture_verified must be a boolean")
    for field in SINGLE_FIELDS:
        values = {row[field] for row in rows}
        if len(values) != 1:
            raise ValueError(
                f"rows do not share one {field}: {len(values)} distinct values"
            )
    fixtures = {}
    for row in rows:
        fixtures.setdefault(row["task"], set()).add(row["fixture_sha256"])
    changed = sorted(task for task, values in fixtures.items() if len(values) != 1)
    if changed:
        raise ValueError(f"mismatched fixture digests for tasks {changed}")
    prompts = {}
    for row in rows:
        prompts.setdefault((row["task"], row["enabled"]), set()).add(
            row["prompt_sha256"]
        )
    changed = sorted(key for key, values in prompts.items() if len(values) != 1)
    if changed:
        raise ValueError(f"mismatched task prompts for {changed}")
    return {field: rows[0][field] for field in SINGLE_FIELDS}
