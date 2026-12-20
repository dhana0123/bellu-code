import type { PermissionRule } from "@bellucode/client";

/** Tool and pattern of the saved approval that lets every call in a project run without asking. */
export const PROJECT_WIDE = { tool: "*", pattern: "*" } as const;

/** The project-wide approval among a project's rules, if saved. */
export function projectWideRule(rules: readonly PermissionRule[], projectId: string): PermissionRule | undefined {
  return rules.find((r) => r.project_id === projectId && r.tool === PROJECT_WIDE.tool && r.pattern === PROJECT_WIDE.pattern);
}

export interface RuleApi {
  list(query?: { project?: string }): Promise<{ data?: PermissionRule[] | null }>;
  create(body: { project_id: string; tool: string; pattern: string }): Promise<PermissionRule>;
  delete(id: string): Promise<unknown>;
}

/**
 * Turns project-wide auto-approve on or off. On saves the approval (the server also approves the project's pending
 * requests); off revokes it, after which calls ask again. Returns the new state.
 */
export async function setProjectAutoApprove(api: RuleApi, projectId: string, on: boolean): Promise<boolean> {
  if (on) {
    await api.create({ project_id: projectId, ...PROJECT_WIDE });
    return true;
  }
  const rules = (await api.list({ project: projectId })).data ?? [];
  const rule = projectWideRule(rules, projectId);
  if (rule) await api.delete(rule.id);
  return false;
}
