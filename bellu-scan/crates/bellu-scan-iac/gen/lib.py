"""Shared helpers for the Rule_Pack generator (task 12.3).

The rules are authored by the Bellu Code team from vendor and CIS
documentation. Nothing here is derived from any third-party rule set.
Run `python3 gen/generate.py` from the crate directory to rewrite
`bellu-scan/rules/iac/{dockerfile,kubernetes,terraform}`.
"""
import json
import os
import compliance

RULES = os.path.normpath(os.path.join(os.path.dirname(__file__), "../../../rules/iac"))
AUTHOR = "bellu-scan-maintainers"
SOURCE = "bellu-code-team"
SEVS = {"critical", "high", "medium", "low", "info"}
SEEN_IDS = set()


def q(s):
    """YAML double-quoted scalar."""
    return json.dumps(s, ensure_ascii=False)


def header(rid, title, sev, desc, res, inputs, kind="misconfiguration"):
    assert sev in SEVS, (rid, sev)
    assert rid not in SEEN_IDS, rid
    SEEN_IDS.add(rid)
    comp = compliance.controls(rid)
    comp_line = f"#   compliance: [{', '.join(q(c) for c in comp)}]\n" if comp else ""
    pkg = "bellu." + ".".join(seg.replace("-", "_") for seg in rid.split("."))
    return (
        "# METADATA\n"
        f"# title: {q(title)}\n"
        "# custom:\n"
        f"#   id: {rid}\n"
        f"#   severity: {sev}\n"
        f"#   description: {q(desc)}\n"
        f"#   resolution: {q(res)}\n"
        f"#   author: {AUTHOR}\n"
        f"#   source: {SOURCE}\n"
        f"#   kind: {kind}\n"
        f"#   inputs: [{', '.join(inputs)}]\n"
        + comp_line +
        f"package {pkg}\n"
        "import rego.v1\n"
    )


def write(rel, text):
    path = os.path.join(RULES, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(text if text.endswith("\n") else text + "\n")


def write_rule(rel_dir, slug, rid, title, sev, desc, res, inputs, body, fail, passing, ext, kind="misconfiguration"):
    text = header(rid, title, sev, desc, res, inputs, kind) + "\n" + body.strip("\n") + "\n"
    write(f"{rel_dir}/{slug}.rego", text)
    write(f"{rel_dir}/{slug}.fail.{ext}", fail)
    write(f"{rel_dir}/{slug}.pass.{ext}", passing)


# ---- HCL emitter -----------------------------------------------------------

def hcl_val(v):
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, (int, float)):
        return str(v)
    if isinstance(v, str):
        if v.startswith("$raw:"):
            return v[5:]
        return json.dumps(v)
    if isinstance(v, list):
        return "[" + ", ".join(hcl_val(x) for x in v) + "]"
    if isinstance(v, dict):
        return "{ " + ", ".join(f"{k} = {hcl_val(x)}" for k, x in v.items()) + " }"
    raise TypeError(v)


def hcl_body(d, indent):
    pad = "  " * indent
    out = []
    for k, v in d.items():
        if isinstance(v, Block):
            for item in v.items:
                out.append(f"{pad}{k} {{")
                out.extend(hcl_body(item, indent + 1))
                out.append(f"{pad}}}")
        else:
            out.append(f"{pad}{k} = {hcl_val(v)}")
    return out


class Block:
    """One or more nested blocks under the same name."""

    def __init__(self, *items):
        self.items = list(items) if items else [{}]


def hcl_resource(rtype, attrs, name="main"):
    lines = [f'resource "{rtype}" "{name}" {{']
    lines.extend(hcl_body(attrs, 1))
    lines.append("}")
    return "\n".join(lines) + "\n"


def set_path(d, path, value):
    """Set `a[].b.c` in a nested dict; `[]` segments become Blocks."""
    segs = path.split(".")
    cur = d
    for i, seg in enumerate(segs):
        last = i == len(segs) - 1
        is_block = seg.endswith("[]")
        is_list = seg.endswith("[*]")
        key = seg[:-2] if is_block else (seg[:-3] if is_list else seg)
        if is_list:
            assert last, path
            cur[key] = value if isinstance(value, list) else [value]
            return
        if is_block:
            blk = cur.get(key)
            if blk is None:
                blk = Block({})
                cur[key] = blk
            if last:
                if isinstance(value, dict):
                    blk.items[0].update(value)
                return
            cur = blk.items[0]
        else:
            if last:
                cur[key] = value
            else:
                cur = cur.setdefault(key, {})  # plain object attribute
    return


# ---- Rego path expression ---------------------------------------------------

def vals_expr(path, root="input.attributes"):
    """Rego comprehension that collects every non-null value at `path`."""
    segs = path.split(".")
    lines = []
    cur = root
    n = 0
    for seg in segs:
        is_arr = seg.endswith("[]") or seg.endswith("[*]")
        key = seg.replace("[*]", "").replace("[]", "")
        n += 1
        lines.append(f'c{n} := {cur}["{key}"]')
        cur = f"c{n}"
        if is_arr:
            lines.append(f"is_array({cur})")
            n += 1
            lines.append(f"some e{n} in {cur}")
            cur = f"e{n}"
    lines.append(f"v := {cur}")
    lines.append("v != null")
    return "[v |\n\t\t" + "\n\t\t".join(lines) + "\n\t]"
