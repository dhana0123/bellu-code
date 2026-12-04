export const available = true

export async function resolveBinary() {
  return process.env.BELLUCODE_TERMINAL_BIN || "bellucode-terminal"
}
