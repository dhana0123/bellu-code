#!/usr/bin/env node
// Runs the Bellu Code binary that install.js unpacked into vendor/.
"use strict";
const fs = require("fs");
const path = require("path");
const { spawnSync } = require("child_process");

const exe = path.join(__dirname, "..", "vendor", process.platform === "win32" ? "bellu.exe" : "bellu");
if (!fs.existsSync(exe)) {
  process.stderr.write(
    "bellu: the Bellu Code binary is missing. Reinstall with scripts enabled:\n" +
      "  npm install -g @belluai/cli\n" +
      "  bun install -g --trust @belluai/cli\n",
  );
  process.exit(1);
}
const r = spawnSync(exe, process.argv.slice(2), { stdio: "inherit" });
if (r.error) {
  process.stderr.write(`bellu: ${r.error.message}\n`);
  process.exit(1);
}
process.exit(r.status === null ? 1 : r.status);
