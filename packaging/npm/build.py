#!/usr/bin/env python3
"""Builds the npm packages of a Bellu Code release from its CLI archives.

    python3 packaging/npm/build.py <version> <archive-dir> <out-dir> [--only TARGET ...]

Reads bellu-<version>-<target>.tar.gz (.zip on Windows) from <archive-dir> and writes, under
<out-dir>, one package per system (@belluai/cli-<target>, holding bellu and bellu-scan) and the
launcher @belluai/cli, whose optionalDependencies pin those packages to <version>. npm installs
only the package whose os and cpu match the machine, so no install script is needed.
"""
import json
import os
import shutil
import sys
import tarfile
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
TARGETS = {
    "linux-x64": ("linux", "x64"),
    "linux-arm64": ("linux", "arm64"),
    "darwin-x64": ("darwin", "x64"),
    "darwin-arm64": ("darwin", "arm64"),
    "windows-x64": ("win32", "x64"),
}


def unpack(archive, dest):
    os.makedirs(dest, exist_ok=True)
    if archive.endswith(".zip"):
        with zipfile.ZipFile(archive) as z:
            for m in z.infolist():
                name = os.path.basename(m.filename)
                if name in ("bellu.exe", "bellu-scan.exe"):
                    with z.open(m) as src, open(os.path.join(dest, name), "wb") as out:
                        shutil.copyfileobj(src, out)
    else:
        with tarfile.open(archive) as t:
            for m in t.getmembers():
                name = os.path.basename(m.name)
                if m.isfile() and name in ("bellu", "bellu-scan"):
                    with t.extractfile(m) as src, open(os.path.join(dest, name), "wb") as out:
                        shutil.copyfileobj(src, out)
                    os.chmod(os.path.join(dest, name), 0o755)


def main():
    args = sys.argv[1:]
    only = []
    if "--only" in args:
        i = args.index("--only")
        only, args = args[i + 1 :], args[:i]
    if len(args) != 3:
        sys.exit(__doc__)
    version, arch_dir, out = args
    base = json.load(open(os.path.join(HERE, "package.json")))
    targets = [t for t in TARGETS if not only or t in only]
    shutil.rmtree(out, ignore_errors=True)
    for t in targets:
        osname, cpu = TARGETS[t]
        ext = ".zip" if osname == "win32" else ".tar.gz"
        archive = os.path.join(arch_dir, f"bellu-{version}-{t}{ext}")
        if not os.path.exists(archive):
            sys.exit(f"build: missing {archive}")
        d = os.path.join(out, f"cli-{t}")
        unpack(archive, os.path.join(d, "bin"))
        exe = ".exe" if osname == "win32" else ""
        for f in ("bellu", "bellu-scan"):
            if not os.path.exists(os.path.join(d, "bin", f + exe)):
                sys.exit(f"build: {archive} has no {f}{exe}")
        pkg = {
            "name": f"@belluai/cli-{t}",
            "version": version,
            "description": f"The Bellu Code binaries for {t}. Install @belluai/cli instead.",
            "homepage": base["homepage"],
            "repository": base["repository"],
            "license": base["license"],
            "os": [osname],
            "cpu": [cpu],
            "files": ["bin"],
        }
        json.dump(pkg, open(os.path.join(d, "package.json"), "w"), indent=2)
        print(f"built @belluai/cli-{t}")
    main_dir = os.path.join(out, "cli")
    os.makedirs(os.path.join(main_dir, "bin"))
    shutil.copy(os.path.join(HERE, "bin", "bellu.js"), os.path.join(main_dir, "bin", "bellu.js"))
    os.chmod(os.path.join(main_dir, "bin", "bellu.js"), 0o755)
    shutil.copy(os.path.join(HERE, "README.md"), main_dir)
    base["version"] = version
    # Every system is listed even when only some were built, so the launcher always names all.
    base["optionalDependencies"] = {f"@belluai/cli-{t}": version for t in TARGETS}
    json.dump(base, open(os.path.join(main_dir, "package.json"), "w"), indent=2)
    print("built @belluai/cli")


if __name__ == "__main__":
    main()
