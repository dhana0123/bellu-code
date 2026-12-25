/**
 * Incremental block splitting for streamed markdown. Keeps the previous result between updates and re-scans
 * only the unsettled tail, so the cost of an update does not grow with the length of the message.
 *
 * Result equality: for any append split, `update(full)` equals `splitBlocks(full)`.
 *
 * Why the last two blocks stay unsettled: a block boundary is decided by the first line of the later block, and
 * the final line of the text may still be partial. A partial line can change class as it grows (`#` is a heading,
 * `#x` is not; a run of backticks opens a fence only until a backtick follows on the line), so the last block can
 * merge back into the one before it. Every line before the last block's first line is complete, so its
 * boundary cannot move and a lookback of one extra block is enough.
 */

export interface BlockStream {
  /** Blocks of `text`. Reuses scan state when `text` extends the previous text. */
  update(text: string): readonly string[]
  /** Number of leading blocks that are settled after the last update. */
  settled(): number
  reset(): void
}

import { splitBlocks } from "./md-blocks"

/** Blocks at the end of the list that may still change or merge. */
const UNSETTLED = 2

export function createBlockStream(): BlockStream {
  let prev = ""
  let blocks: string[] = []
  let settledCount = 0
  /** Length in characters of the settled prefix. */
  let settledChars = 0

  const reset = () => {
    prev = ""
    blocks = []
    settledCount = 0
    settledChars = 0
  }

  const update = (text: string): readonly string[] => {
    if (text === "") {
      reset()
      return blocks
    }
    if (prev !== "" && text.length >= prev.length && text.startsWith(prev)) {
      if (text === prev) return blocks
      const tail = splitBlocks(text.slice(settledChars))
      blocks = blocks.slice(0, settledCount).concat(tail)
    } else {
      blocks = splitBlocks(text)
    }
    prev = text
    settledCount = Math.max(0, blocks.length - UNSETTLED)
    settledChars = 0
    for (let i = 0; i < settledCount; i++) settledChars += blocks[i]!.length
    return blocks
  }

  return { update, settled: () => settledCount, reset }
}
