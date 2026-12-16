import { For, Show } from "solid-js";
import { ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** Loaded skills with name and description, and the warnings for skill files that were skipped. */
export function SkillsPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const skills = createLoader(() => api.skill.list());
  return (
    <section data-page="skills" aria-label="Skills">
      <h2>Skills</h2>
      <ScreenError error={skills.error()} onRetry={skills.reload}>
        <Show when={skills.data.loading && !skills.data()}>
          <p role="status">Loading skills</p>
        </Show>
        <Show when={(skills.data()?.warnings ?? []).length > 0}>
          <ul data-slot="skill-warnings" aria-label="Skill warnings">
            <For each={skills.data()?.warnings ?? []}>
              {(warning) => (
                <li role="alert">
                  {warning.path}: {warning.message}
                </li>
              )}
            </For>
          </ul>
        </Show>
        <ul>
          <For each={skills.data()?.skills ?? []}>
            {(skill) => (
              <li data-skill={skill.name}>
                <strong>{skill.name}</strong> <span>{skill.description}</span>
              </li>
            )}
          </For>
        </ul>
      </ScreenError>
    </section>
  );
}
