"""Independent checks for opt-in console reports. No shell or provider calls."""

import re

import measure

FILES = "[same findings for each file"
ROWS = ", substitute columns left to right and advance ranges together]"


def expand_files(body):
    sections = []
    for chunk in body.removeprefix("\n").split("\n\n"):
        if not chunk.startswith(FILES):
            sections.append(chunk)
            continue
        header, _, rest = chunk.partition("\n")
        numbered = header == FILES + ", replace ⟦N⟧ before expanding ranges]"
        files, sep, template = rest.partition("\n[findings]\n")
        if (
            (not numbered and header != FILES + "]")
            or not sep
            or ("⟦N⟧" in template) != numbered
        ):
            raise ValueError("ambiguous file group")
        names = files.split("\n")
        if not 3 <= len(names) <= 128:
            raise ValueError("invalid file count")
        compiler = "⟦file⟧" in template
        rendered = []
        for name in names:
            text = template
            if numbered:
                m = re.fullmatch(r"N=([0-9]{1,9}) (.+)", name)
                if not m:
                    raise ValueError("invalid file number")
                name = m[2]
                text = text.replace("⟦N⟧", m[1])
            if compiler:
                rendered.append(text.replace("⟦file⟧", name))
            else:
                rendered.append(name + "\n" + text)
        sections.append(("" if compiler else "\n\n").join(rendered))
    return ("\n" if body.startswith("\n") else "") + "\n\n".join(sections)


def expand_columns(body):
    lines = iter(body.split("\n"))
    for line in lines:
        if not line.startswith("[rows ") or not line.endswith(ROWS):
            yield line
            continue
        count = int(line[6 : -len(ROWS)])
        template = next(lines)
        markers = re.findall(r"⟨([^⟨⟩]+)⟩", template)
        cols = [m for m in markers if m.isdecimal()]
        if (
            not 6 <= count <= 20000
            or not 1 <= len(cols) < len(markers) <= 8
            or cols != [str(i + 1) for i in range(len(cols))]
        ):
            raise ValueError("bad row template")
        counters = {}
        for key in set(markers) - set(cols):
            m = re.fullmatch(
                r"([0-9]{1,9})\.\.([0-9]{1,9}) step ([+-][1-9][0-9]{0,8})", key
            )
            if not m:
                raise ValueError("invalid counter")
            start, end, step = m.groups()
            width = len(start) if start.startswith("0") else 0
            if str(int(start) + (count - 1) * int(step)).zfill(width) != end:
                raise ValueError("bad endpoint")
            counters[key] = (int(start), int(step), width)
        for i in range(count):
            fields = next(lines, "").split(" ")
            if len(fields) != len(cols) or not all(
                re.fullmatch("[a-zA-Z0-9_]+", v) for v in fields
            ):
                raise ValueError("invalid literal fields")
            text = template
            for spec, (start, step, width) in counters.items():
                text = text.replace(
                    "⟨" + spec + "⟩", str(start + i * step).zfill(width)
                )
            for key, value in zip(cols, fields, strict=True):
                text = text.replace("⟨" + key + "⟩", value)
            yield text


def expand_commits(body):
    names, marker, shared = body.partition("\n[shared text]\n")
    header, *headers = names.splitlines()
    numbered = "⟦N⟧" in header
    if not marker or not 4 <= len(headers) <= 128 or numbered != ("⟦N⟧" in shared):
        raise ValueError("invalid shared body")
    entries = []
    for line in headers:
        text = shared
        if numbered:
            found = re.fullmatch(r"N=([0-9]{1,9}) (commit .+)", line)
            if not found:
                raise ValueError("missing commit")
            text = text.replace("⟦N⟧", found[1])
            line = found[2]
        entries.append(line + "\n" + text)
    return "\n".join(entries)


def expand(body):
    if body.startswith("[same text after each commit"):
        return expand_commits(body).splitlines()
    if "[cycles " in body:
        return measure.expand_cycles(body)
    if FILES in body:
        body = expand_files(body)
    if ROWS in body:
        body = "\n".join(expand_columns(body))
    return measure.expand(body, tables=True)
