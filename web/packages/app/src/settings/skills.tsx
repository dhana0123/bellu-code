import { Badge, Card, CardDescription, CardHeader, CardTitle, Skeleton } from "@bellucode/ui";
import { For, Show } from "solid-js";
import { ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** Loaded skills as cards, and the warnings for skill files that were skipped. */
export function SkillsPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const skills = createLoader(() => api.skill.list());
  return (
    <section data-page="skills" aria-label="Skills" class="flex flex-col gap-4">
      <h2 class="text-lg font-semibold text-foreground">Skills</h2>
      <ScreenError error={skills.error()} onRetry={skills.reload}>
        <Show when={skills.data.loading && !skills.data()}>
          <Skeleton role="status" aria-label="Loading skills" class="h-16 w-full" />
        </Show>
        <Show when={(skills.data()?.warnings ?? []).length > 0}>
          <ul data-slot="skill-warnings" aria-label="Skill warnings" class="flex flex-col gap-1">
            <For each={skills.data()?.warnings ?? []}>
              {(warning) => (
                <li role="alert" class="text-sm text-warning">
                  {warning.path}: {warning.message}
                </li>
              )}
            </For>
          </ul>
        </Show>
        <div class="grid gap-4">
          <For each={skills.data()?.skills ?? []}>
            {(skill) => (
              <Card data-skill={skill.name}>
                <CardHeader class="flex-row items-start justify-between gap-4">
                  <div class="flex flex-col gap-1.5">
                    <CardTitle>{skill.name}</CardTitle>
                    <CardDescription>{skill.description}</CardDescription>
                  </div>
                  <Badge data-slot="status" variant="success">
                    Loaded
                  </Badge>
                </CardHeader>
              </Card>
            )}
          </For>
        </div>
      </ScreenError>
    </section>
  );
}
