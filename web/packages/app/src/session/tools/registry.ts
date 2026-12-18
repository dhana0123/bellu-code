import { ArtifactRenderer } from "./artifact-renderer";
import { CodemodeRenderer } from "./codemode-renderer";
import { SubagentRenderer } from "./subagent-renderer";
import { ActionResultRenderer } from "./action-result-renderer";
import { EditRenderer } from "./edit-renderer";
import { FetchRenderer } from "./fetch-renderer";
import { QuestionRenderer } from "./question-renderer";
import { ShellRenderer } from "./shell-renderer";
import { SkillRenderer } from "./skill-renderer";
import { TodoRenderer } from "./todo-renderer";
import { GenericRenderer } from "./generic-renderer";
import { ListRenderer } from "./list-renderer";
import { ReadRenderer } from "./read-renderer";
import type { ToolRenderer } from "./types";

export type { ToolRenderer, ToolRendererProps, ToolView } from "./types";

/** Tool name to renderer. Later renderers register here; unknown names use the generic one. */
export const TOOL_RENDERERS: Record<string, ToolRenderer> = {
  read: ReadRenderer,
  write: EditRenderer,
  edit: EditRenderer,
  patch: EditRenderer,
  shell: ShellRenderer,
  subagent: SubagentRenderer,
  task: SubagentRenderer,
  artifact: ArtifactRenderer,
  codemode: CodemodeRenderer,
  list: ListRenderer,
  glob: ListRenderer,
  grep: ListRenderer,
  webfetch: FetchRenderer,
  websearch: FetchRenderer,
  worktree: ActionResultRenderer,
  schedule: ActionResultRenderer,
  skill: SkillRenderer,
  question: QuestionRenderer,
  todo: TodoRenderer,
};

export function rendererFor(toolName: string): ToolRenderer {
  return Object.prototype.hasOwnProperty.call(TOOL_RENDERERS, toolName) ? TOOL_RENDERERS[toolName]! : GenericRenderer;
}
