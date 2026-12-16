#!/usr/bin/env python3
"""Rewrites the generated part of the IaC Rule_Pack (bellu-scan/rules/iac).

Usage (from this crate): python3 gen/generate.py [dockerfile] [kubernetes] [aws] [azure] [gcp] [cfn]
Hand-written rules (rules/iac/kubernetes/privileged-container) are kept.
"""
import os
import shutil
import sys

sys.path.insert(0, os.path.dirname(__file__))
import lib  # noqa: E402

HAND_WRITTEN = {"iac.k8s.privileged-container"}


def main():
    want = set(sys.argv[1:]) or {"dockerfile", "kubernetes", "aws", "azure", "gcp", "cfn"}
    lib.SEEN_IDS.update(HAND_WRITTEN)
    for part in ["aws", "azure", "gcp"]:
        if part in want:
            d = os.path.join(lib.RULES, "terraform", part)
            shutil.rmtree(d, ignore_errors=True)
            mod = __import__(part)
            mod.run()
    if "cfn" in want:
        shutil.rmtree(os.path.join(lib.RULES, "cloudformation"), ignore_errors=True)
        __import__("cfn").run()
    if "dockerfile" in want:
        d = os.path.join(lib.RULES, "dockerfile")
        shutil.rmtree(d, ignore_errors=True)
        __import__("docker").run()
    if "kubernetes" in want:
        d = os.path.join(lib.RULES, "kubernetes")
        keep = {}
        for n in os.listdir(d):
            if n.startswith("privileged-container."):
                keep[n] = open(os.path.join(d, n)).read()
        shutil.rmtree(d, ignore_errors=True)
        os.makedirs(d)
        for n, t in keep.items():
            open(os.path.join(d, n), "w").write(t)
        __import__("k8s").run()


main()
