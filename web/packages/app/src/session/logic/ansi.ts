// Hand-written SGR parser for shell output. Supports 8 + 8 foreground and
// background colours, bold, dim, italic, underline and reset. Every other
// escape sequence is removed and ignored. Never throws.

const NAMES = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"] as const

export type AnsiColor =
  | (typeof NAMES)[number]
  | `bright-${(typeof NAMES)[number]}`

export type AnsiRun = {
  text: string
  fg?: AnsiColor
  bg?: AnsiColor
  bold?: boolean
  dim?: boolean
  italic?: boolean
  underline?: boolean
}

type Style = Omit<AnsiRun, "text">

const ESC = "\x1b"

function apply(style: Style, params: number[]): Style {
  let s: Style = { ...style }
  for (let i = 0; i < params.length; i++) {
    const p = params[i]
    if (p === 0) s = {}
    else if (p === 1) s.bold = true
    else if (p === 2) s.dim = true
    else if (p === 3) s.italic = true
    else if (p === 4) s.underline = true
    else if (p === 22) {
      delete s.bold
      delete s.dim
    } else if (p === 23) delete s.italic
    else if (p === 24) delete s.underline
    else if (p >= 30 && p <= 37) s.fg = NAMES[p - 30]
    else if (p === 39) delete s.fg
    else if (p >= 40 && p <= 47) s.bg = NAMES[p - 40]
    else if (p === 49) delete s.bg
    else if (p >= 90 && p <= 97) s.fg = `bright-${NAMES[p - 90]}`
    else if (p >= 100 && p <= 107) s.bg = `bright-${NAMES[p - 100]}`
    else if (p === 38 || p === 48) {
      // Extended colours are unsupported; skip their arguments.
      i += params[i + 1] === 2 ? 4 : params[i + 1] === 5 ? 2 : 0
    }
  }
  return s
}

function sameStyle(a: Style, b: Style): boolean {
  return (
    a.fg === b.fg &&
    a.bg === b.bg &&
    !!a.bold === !!b.bold &&
    !!a.dim === !!b.dim &&
    !!a.italic === !!b.italic &&
    !!a.underline === !!b.underline
  )
}

export function parseAnsi(input: string): AnsiRun[] {
  const runs: AnsiRun[] = []
  let style: Style = {}
  let buf = ""
  const flush = () => {
    if (!buf) return
    const last = runs[runs.length - 1]
    if (last && sameStyle(last, style)) last.text += buf
    else runs.push({ ...style, text: buf })
    buf = ""
  }

  let i = 0
  const n = input.length
  while (i < n) {
    const ch = input[i]
    if (ch !== ESC) {
      buf += ch
      i++
      continue
    }
    const next = input[i + 1]
    if (next === "[") {
      // CSI: parameter/intermediate bytes 0x20-0x3f, final byte 0x40-0x7e.
      let j = i + 2
      while (j < n && input.charCodeAt(j) >= 0x20 && input.charCodeAt(j) <= 0x3f) j++
      if (j < n && input.charCodeAt(j) >= 0x40 && input.charCodeAt(j) <= 0x7e) {
        if (input[j] === "m") {
          const raw = input.slice(i + 2, j)
          if (/^[0-9;]*$/.test(raw)) {
            const params = raw === "" ? [0] : raw.split(";").map((x) => (x === "" ? 0 : Number(x)))
            flush()
            style = apply(style, params)
          }
        }
        i = j + 1
      } else {
        i = j // unterminated: drop what was consumed
      }
    } else if (next === "]") {
      // OSC: terminated by BEL or ST (ESC \).
      let j = i + 2
      while (j < n && input[j] !== "\x07" && !(input[j] === ESC && input[j + 1] === "\\")) j++
      i = j >= n ? n : input[j] === "\x07" ? j + 1 : j + 2
    } else if (next === undefined) {
      i++
    } else {
      // Two-character escape (e.g. ESC c, ESC 7).
      i += 2
    }
  }
  flush()
  return runs
}

export function stripAnsi(input: string): string {
  return parseAnsi(input)
    .map((r) => r.text)
    .join("")
}
