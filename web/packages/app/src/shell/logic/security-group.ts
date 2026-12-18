/** The Security_Group is open on security routes, otherwise it follows the stored flag. */
export function securityOpen(stored: boolean, pathname: string): boolean {
  return pathname.startsWith("/security/") || stored;
}
