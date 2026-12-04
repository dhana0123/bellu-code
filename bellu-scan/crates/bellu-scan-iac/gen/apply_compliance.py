#!/usr/bin/env python3
"""Writes the `compliance:` line into every Rego rule of rules/iac from
`compliance.controls` (task 21.21). Rules written by the generators get the
line from `lib.header` and `ci.py`; this script brings the rules that are
already on disk, and the hand-written ones, to the same state. Run again after
changing `compliance.py`: it replaces an existing line.
Usage: python3 gen/apply_compliance.py
"""
import json
import os
import re
import sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import compliance  # noqa: E402
ROOT = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "../../../rules/iac"))
def main():
    changed = mapped = total = 0
    for d, _, files in os.walk(ROOT):
        for n in sorted(files):
            if not n.endswith(".rego"):
                continue
            path = os.path.join(d, n)
            text = open(path).read()
            m = re.search(r"^#   id: (\S+)$", text, re.M)
            if not m:
                continue
            total += 1
            text2 = re.sub(r"^#   compliance: .*\n", "", text, flags=re.M)
            ctl = compliance.controls(m.group(1))
            if ctl:
                mapped += 1
                line = "#   compliance: [" + ", ".join(json.dumps(c) for c in ctl) + "]\n"
                text2 = re.sub(r"^(#   inputs: .*\n)", lambda mm: mm.group(1) + line, text2, count=1, flags=re.M)
                assert line in text2, path
            if text2 != text:
                open(path, "w").write(text2)
                changed += 1
    print(f"{mapped} of {total} rules mapped, {changed} files changed")
main()
