#!/usr/bin/env node
// Merges the latest-mac.yml files that the x64 and arm64 macOS builds write on separate runners
// into one feed, so electron-updater can pick the file for its architecture.
//   node script/merge-mac-yml.mjs <out> <in>...
// The first input supplies version, path, sha512 and releaseDate; every input adds its `files` entries.
// electron-builder writes a fixed layout: top-level `key: value` lines and a `files:` list of
// `  - url:` entries with indented fields. Anything else is an error rather than a guess.
import { readFileSync, writeFileSync } from "node:fs"

const [out, ...inputs] = process.argv.slice(2)
if (!out || inputs.length === 0) {
  console.error("usage: merge-mac-yml.mjs <out> <in>...")
  process.exit(2)
}

/** Splits a feed into the lines before `files:`, the file entries, and the lines after. */
export function split(text, name) {
  const lines = text.replace(/\r\n/g, "\n").split("\n")
  const start = lines.indexOf("files:")
  if (start < 0) throw new Error(`${name}: no files: list`)
  let end = start + 1
  while (end < lines.length && lines[end].startsWith("  ")) end++
  const entries = lines.slice(start + 1, end)
  if (entries.length === 0 || !entries[0].startsWith("  - url: ")) throw new Error(`${name}: unexpected files: layout`)
  return { head: lines.slice(0, start), entries, tail: lines.slice(end) }
}

const version = (head, name) => {
  const line = head.find((l) => l.startsWith("version: "))
  if (!line) throw new Error(`${name}: no version`)
  return line.slice("version: ".length).trim()
}

try {
  const parts = inputs.map((f) => ({ f, ...split(readFileSync(f, "utf8"), f) }))
  const v = version(parts[0].head, parts[0].f)
  for (const p of parts) {
    if (version(p.head, p.f) !== v) throw new Error(`${p.f}: version differs from ${parts[0].f}`)
  }
  const seen = new Set()
  const entries = []
  for (const p of parts) {
    // Group each `  - url:` line with the field lines under it.
    for (const line of p.entries) {
      if (line.startsWith("  - url: ")) {
        const url = line.slice("  - url: ".length).trim()
        if (seen.has(url)) throw new Error(`${p.f}: duplicate file ${url}`)
        seen.add(url)
      }
      entries.push(line)
    }
  }
  const merged = [...parts[0].head, "files:", ...entries, ...parts[0].tail].join("\n")
  writeFileSync(out, merged.endsWith("\n") ? merged : merged + "\n")
  console.log(`wrote ${out}: ${seen.size} files from ${inputs.length} feeds`)
} catch (e) {
  console.error(`merge-mac-yml: ${e instanceof Error ? e.message : e}`)
  process.exit(1)
}
