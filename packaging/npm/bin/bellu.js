#!/usr/bin/env node
// Runs the Bellu Code binary of this system. npm installs it as the optional dependency
// @belluai/cli-<os>-<cpu>; there is no install script, so it works with any npm or bun settings.
"use strict";
const fs = require("fs");
const path = require("path");
const { spawnSync } = require("child_process");

const os = { darwin: "darwin", linux: "linux", win32: "windows" }[process.platform];
const cpu = { x64: "x64", arm64: "arm64" }[process.arch];
const name = `@belluai/cli-${os}-${cpu}`;
const exe = process.platform === "win32" ? "bellu.exe" : "bellu";

function find() {
  try {
    return path.join(path.dirname(require.resolve(`${name}/package.json`)), "bin", exe);
  } catch {
    return null;
  }
}

const bin = os && cpu ? find() : null;
if (!bin || !fs.existsSync(bin)) {
  process.stderr.write(
    os && cpu
      ? `bellu: ${name} is not installed. Reinstall without --omit=optional:\n  npm install -g @belluai/cli\n`
      : `bellu: ${process.platform}-${process.arch} is not supported (linux, macOS and Windows on x64 or arm64).\n`,
  );
  process.exit(1);
}
if (process.platform !== "win32") {
  // npm keeps the mode of the files it unpacks, but make sure the binaries can run.
  for (const f of [bin, path.join(path.dirname(bin), "bellu-scan")]) {
    try {
      if ((fs.statSync(f).mode & 0o111) === 0) fs.chmodSync(f, 0o755);
    } catch {}
  }
}
const r = spawnSync(bin, process.argv.slice(2), { stdio: "inherit" });
if (r.error) {
  process.stderr.write(`bellu: ${r.error.message}\n`);
  process.exit(1);
}
if (r.signal) process.kill(process.pid, r.signal);
process.exit(r.status === null ? 1 : r.status);
