/** Routes listed inside the Security_Group. Findings has its own top-level link, so it is not one of them. */
export const SECURITY_GROUP_ROUTES = ["/security/scanners", "/security/bom"] as const;

/** The Security_Group is open on the routes it lists, otherwise it follows the stored flag. */
export function securityOpen(stored: boolean, pathname: string): boolean {
  return SECURITY_GROUP_ROUTES.some((route) => pathname === route || pathname.startsWith(`${route}/`)) || stored;
}
