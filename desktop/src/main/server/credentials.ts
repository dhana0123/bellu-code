import { randomBytes } from "node:crypto"

/** The user name the bellu server expects with the password (HTTP Basic). */
export const SERVER_USER = "bellucode"

/** A new random password. It lives in memory only. */
export function generatePassword(): string {
  return randomBytes(32).toString("base64url")
}

export function basicAuthHeader(password: string): string {
  return `Basic ${Buffer.from(`${SERVER_USER}:${password}`).toString("base64")}`
}
