#!/usr/bin/env node
// Downloads the Bellu Code CLI archive of this package's version from the GitHub release, checks
// it against SHA256SUMS and unpacks bellu and bellu-scan into vendor/. Nothing is unpacked when
// the checksum does not match.
//
// Environment:
//   BELLU_RELEASE_URL  Release base URL (default https://github.com/dhana0123/bellu-code/releases).
//   BELLU_SKIP_DOWNLOAD=1  Skip the download (the bellu command then explains how to fix it).
"use strict";
const crypto = require("crypto");
const fs = require("fs");
const https = require("https");
const os = require("os");
const path = require("path");
const { execFileSync } = require("child_process");

const pkg = require("./package.json");
const base = (process.env.BELLU_RELEASE_URL || "https://github.com/dhana0123/bellu-code/releases").replace(/\/$/, "");
const vendor = path.join(__dirname, "vendor");

function target() {
  const osName = { darwin: "darwin", linux: "linux", win32: "windows" }[process.platform];
  const arch = { x64: "x64", arm64: "arm64" }[process.arch];
  const t = osName && arch ? `${osName}-${arch}` : "";
  const supported = ["linux-x64", "linux-arm64", "darwin-x64", "darwin-arm64", "windows-x64"];
  if (!supported.includes(t)) {
    throw new Error(`unsupported system ${process.platform}-${process.arch} (supported: ${supported.join(", ")})`);
  }
  return t;
}

function get(url, redirects = 0) {
  return new Promise((resolve, reject) => {
    const lib = url.startsWith("http:") ? require("http") : https;
    lib.get(url, { headers: { "User-Agent": "bellu-npm-installer" } }, (res) => {
      if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
        res.resume();
        if (redirects > 5) return reject(new Error(`too many redirects for ${url}`));
        return resolve(get(new URL(res.headers.location, url).toString(), redirects + 1));
      }
      if (res.statusCode !== 200) {
        res.resume();
        return reject(new Error(`GET ${url}: HTTP ${res.statusCode}`));
      }
      const chunks = [];
      res.on("data", (c) => chunks.push(c));
      res.on("end", () => resolve(Buffer.concat(chunks)));
      res.on("error", reject);
    }).on("error", reject);
  });
}

// banner prints the Bellu Code logo ("bellu" in gray, "code" in the brand orange). npm hides the
// output of install scripts, so it is written to the terminal itself; without a terminal (CI) it
// goes to stderr.
function banner(version) {
  const logo = [
    ["█           █ █      ", "                █      "],
    ["█▀▀▀█ █▀▀▀█ █ █ █   █", "█▀▀▀▀ █▀▀▀█ █▀▀▀█ █▀▀▀█"],
    ["█   █ █▀▀▀▀ █ █ █   █", "█     █   █ █   █ █▀▀▀▀"],
    ["█▄▄▄█ █▄▄▄▄ █ █ █▄▄▄█", "█▄▄▄▄ █▄▄▄█ █▄▄▄█ █▄▄▄▄"],
  ];
  const color = !process.env.NO_COLOR && (process.platform !== "win32" || process.env.WT_SESSION || process.env.TERM_PROGRAM);
  const c = (code, s) => (color ? `\x1b[${code}m${s}\x1b[0m` : s);
  let text = "\n";
  for (const [a, b] of logo) text += `  ${c("38;2;140;140;140", a)}   ${c("38;2;255;74;35", b)}\n`;
  text += `\n  Bellu Code ${version} is installed.\n  Type ${c("1", "bellu")} in a project folder to get started.\n\n`;
  try {
    const fd = fs.openSync(process.platform === "win32" ? "\\\\.\\CON" : "/dev/tty", "w");
    fs.writeSync(fd, text);
    fs.closeSync(fd);
  } catch {
    process.stderr.write(text);
  }
}

async function main() {
  if (process.env.BELLU_SKIP_DOWNLOAD === "1") return;
  const version = pkg.version;
  const t = target();
  const name = `bellu-${version}-${t}${t.startsWith("windows") ? ".zip" : ".tar.gz"}`;
  const dir = `${base}/download/v${version}`;
  process.stderr.write(`bellu: downloading ${name}\n`);
  const [sums, archive] = await Promise.all([get(`${dir}/SHA256SUMS`), get(`${dir}/${name}`)]);
  const line = sums.toString("utf8").split("\n").find((l) => l.trim().split(/\s+/)[1] === name);
  if (!line) throw new Error(`${name} is not listed in SHA256SUMS`);
  const want = line.trim().split(/\s+/)[0].toLowerCase();
  const got = crypto.createHash("sha256").update(archive).digest("hex");
  if (got !== want) throw new Error(`checksum mismatch for ${name}: got ${got}, want ${want}`);
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "bellu-"));
  try {
    const file = path.join(tmp, name);
    fs.writeFileSync(file, archive);
    const out = path.join(tmp, "out");
    fs.mkdirSync(out);
    // tar unpacks .tar.gz everywhere and .zip on Windows 10 and later (bsdtar).
    execFileSync("tar", ["-xf", file, "-C", out], { stdio: "inherit" });
    fs.rmSync(vendor, { recursive: true, force: true });
    fs.mkdirSync(vendor, { recursive: true });
    for (const f of fs.readdirSync(out)) {
      fs.copyFileSync(path.join(out, f), path.join(vendor, f));
      if (process.platform !== "win32") fs.chmodSync(path.join(vendor, f), 0o755);
    }
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
  banner(version);
}

main().catch((err) => {
  process.stderr.write(`bellu: install failed: ${err.message}\n`);
  process.exit(1);
});
