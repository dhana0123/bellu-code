import type { ProjectUpdateRequest } from "@bellucode/client";

export interface ProjectForm {
  name: string;
  color: NonNullable<ProjectUpdateRequest["color"]>;
}

/** The fields of the edit form whose trimmed value differs from the stored project. */
export function diffProject(original: ProjectForm, edited: ProjectForm): ProjectUpdateRequest {
  const patch: ProjectUpdateRequest = {};
  const name = edited.name.trim();
  if (name !== original.name) patch.name = name;
  if (edited.color !== original.color) patch.color = edited.color;
  return patch;
}
