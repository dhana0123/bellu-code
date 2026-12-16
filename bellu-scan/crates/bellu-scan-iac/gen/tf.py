"""Terraform rule rows: one row becomes one Rego rule plus fixtures."""
import copy
from lib import (Block, hcl_resource, set_path, vals_expr, write_rule, q)

HAS_UNKNOWN = ''


class C:
    """A condition. kind: eq notin lt gt re nottrue notfalse absent present falsy always."""

    def __init__(self, kind, path=None, **kw):
        self.kind, self.path = kind, path
        self.kw = kw


def Eq(path, bad, ok):
    return C("eq", path, bad=bad if isinstance(bad, list) else [bad], ok=ok)


def NotTrue(path):
    return C("nottrue", path)


def NotFalse(path):
    return C("notfalse", path)


def IsTrue(path):
    return C("eq", path, bad=[True], ok=False)


def Absent(path, ok):
    return C("absent", path, ok=ok)


def Present(path, fail, ok=None):
    return C("present", path, fail=fail, ok=ok)


def Falsy(path):
    """Fails only when the attribute is present and not true."""
    return C("falsy", path)


def NotIn(path, good, fail, absent_fails=False, ok=None):
    return C("notin", path, good=good, fail=fail, absent_fails=absent_fails, ok=ok if ok is not None else good[0])


def Lt(path, n, fail, ok=None):
    return C("lt", path, n=n, fail=fail, ok=n if ok is None else ok)


def Gt(path, n, fail, ok=None):
    return C("gt", path, n=n, fail=fail, ok=n if ok is None else ok)


def Re(path, regex, fail, ok):
    return C("re", path, regex=regex, fail=fail, ok=ok)


def Always(pass_type):
    return C("always", None, pass_type=pass_type)


def lit(v):
    """Rego literal for a python value."""
    import json
    return json.dumps(v)


def rego_set(vals):
    return "{" + ", ".join(lit(v) for v in vals) + "}"


def top_key(path):
    return path.split(".")[0].replace("[*]", "").replace("[]", "")


def clauses(row):
    gate = row["gate"]
    out = []
    msg = f'sprintf("%s: %s", [input.address, {lit(row["title"])}])'
    head = f'\tres := {{"msg": {msg}}}\n}}\n'
    whens = "".join(f'\tinput.attributes[{lit(a)}] in {rego_set(vs)}\n' for a, vs in row["when"])
    for c in row["conds"]:
        k, p = c.kind, c.path
        if k == "always":
            out.append(f"deny contains res if {{\n{gate}{whens}{head}")
            continue
        vexpr = vals_expr(p)
        base = f"deny contains res if {{\n{gate}{whens}\tvals := {vexpr}\n"
        guard = f'\tnot input.unknown_keys[{lit(top_key(p))}]\n'
        if k == "eq":
            out.append(base + f"\tsome v in vals\n\tv in {rego_set(c.kw['bad'])}\n" + head)
        elif k == "nottrue":
            out.append(base + guard + "\tcount(vals) == 0\n" + head)
            out.append(base + guard + '\tsome v in vals\n\tnot v in {true, "true", "TRUE", "True"}\n' + head)
        elif k == "notfalse":
            out.append(base + guard + "\tcount(vals) == 0\n" + head)
            out.append(base + guard + '\tsome v in vals\n\tnot v in {false, "false", "FALSE", "False"}\n' + head)
        elif k == "falsy":
            out.append(base + guard + '\tsome v in vals\n\tnot v in {true, "true", "TRUE", "True"}\n' + head)
        elif k == "absent":
            out.append(base + guard + "\tcount(vals) == 0\n" + head)
        elif k == "present":
            out.append(base + "\tcount(vals) > 0\n" + head)
        elif k == "notin":
            if c.kw["absent_fails"]:
                out.append(base + guard + "\tcount(vals) == 0\n" + head)
            out.append(base + f"\tsome v in vals\n\tis_string(v)\n\tnot v in {rego_set(c.kw['good'])}\n" + head)
        elif k == "lt":
            out.append(base + f"\tsome v in vals\n\tis_number(v)\n\tv < {c.kw['n']}\n" + head)
        elif k == "gt":
            out.append(base + f"\tsome v in vals\n\tis_number(v)\n\tv > {c.kw['n']}\n" + head)
        elif k == "re":
            out.append(base + f"\tsome v in vals\n\tis_string(v)\n\tregex.match(`{c.kw['regex']}`, v)\n" + head)
        else:
            raise ValueError(k)
    return "\n".join(out)


def needs_unknown_helper(row):
    return any(c.kind in ("nottrue", "notfalse", "falsy", "absent") or (c.kind == "notin" and c.kw["absent_fails"]) for c in row["conds"])


def fixtures(row):
    c = row["conds"][0]
    rtype = row["types"][0]
    base_fail, base_pass = {}, {}
    for a, vs in row["when"]:
        base_fail[a] = vs[0]
        base_pass[a] = vs[0]
    for k, v in row["extra"].items():
        base_fail[k] = copy.deepcopy(v)
        base_pass[k] = copy.deepcopy(v)
    k = c.kind
    if k == "always":
        return hcl_resource(rtype, base_fail), hcl_resource(c.kw["pass_type"], base_pass)
    f, o = base_fail, base_pass
    if k == "eq":
        set_path(f, c.path, c.kw["bad"][0]); set_path(o, c.path, c.kw["ok"])
    elif k in ("nottrue", "falsy"):
        set_path(f, c.path, False); set_path(o, c.path, True)
    elif k == "notfalse":
        set_path(f, c.path, True); set_path(o, c.path, False)
    elif k == "absent":
        set_path(o, c.path, c.kw["ok"])
    elif k == "present":
        set_path(f, c.path, c.kw["fail"])
        if c.kw["ok"] is not None:
            set_path(o, c.path, c.kw["ok"])
    elif k == "notin":
        set_path(f, c.path, c.kw["fail"]); set_path(o, c.path, c.kw["ok"])
    elif k in ("lt", "gt"):
        set_path(f, c.path, c.kw["fail"]); set_path(o, c.path, c.kw["ok"])
    elif k == "re":
        set_path(f, c.path, c.kw["fail"]); set_path(o, c.path, c.kw["ok"])
    return hcl_resource(rtype, f), hcl_resource(rtype, o)


def emit(cloud, slug, sev, rtype, title, why, fix, *conds, when=(), extra=None, kind="misconfiguration"):
    types = rtype if isinstance(rtype, list) else [rtype]
    gate = (f'\tinput.type == {lit(types[0])}\n' if len(types) == 1
            else f'\tinput.type in {rego_set(types)}\n')
    row = dict(types=types, gate=gate, title=title, conds=list(conds), when=list(when), extra=extra or {})
    body = clauses(row)
    fail, ok = fixtures(row)
    rid = f"iac.{cloud}.{slug}"
    write_rule(f"terraform/{cloud}", slug, rid, title, sev, f"{title}. {why}", fix, ["terraform"], body, fail, ok, "tf", kind)


def emit_custom(cloud, slug, sev, title, why, fix, body, fail, ok, kind="misconfiguration"):
    rid = f"iac.{cloud}.{slug}"
    write_rule(f"terraform/{cloud}", slug, rid, title, sev, f"{title}. {why}", fix, ["terraform"], body, fail, ok, "tf", kind)
