import { Alert, Badge, Button, Card, CardDescription, CardHeader, CardTitle, Input, Skeleton, Switch } from "@bellucode/ui";
import { createResource, createSignal, For, Show } from "solid-js";
import { describeError, ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";
import { applyEnabled, type EnabledState, isHttpsUrl, shownEnabled } from "./skills-logic";

export const SKILL_INDEX_KEY = "bellu.skills.index";

function readStoredIndex(): string {
  try {
    return globalThis.localStorage?.getItem(SKILL_INDEX_KEY) ?? "";
  } catch {
    return "";
  }
}

/** Skills as cards with a source badge and enable switch, a link to the skill index, and its installable entries. */
export function SkillsPage(props: { api?: SettingsApi; indexUrl?: string }) {
  const api = props.api ?? defaultSettingsApi();
  const skills = createLoader(() => api.skill.list());
  const [overrides, setOverrides] = createSignal<EnabledState>({});
  const [alert, setAlert] = createSignal<string | null>(null);
  const [draft, setDraft] = createSignal(props.indexUrl ?? readStoredIndex());
  const [indexUrl, setIndexUrl] = createSignal(props.indexUrl ?? readStoredIndex());
  const [pending, setPending] = createSignal<ReadonlySet<string>>(new Set());
  const validIndex = () => (isHttpsUrl(indexUrl()) ? indexUrl() : "");
  const [entries, { refetch: refetchIndex }] = createResource(validIndex, (url) => (url ? api.skill.index({ url }) : undefined));

  const toggle = async (name: string, value: boolean) => {
    const before = overrides()[name] ?? null;
    setOverrides((s) => applyEnabled(s, name, value));
    try {
      await api.skill.update(name, { enabled: value });
      setAlert(null);
    } catch (e) {
      setOverrides((s) => applyEnabled(s, name, before));
      setAlert(describeError(e));
    }
  };
  const install = async (name: string) => {
    const url = validIndex();
    if (!url) return;
    setPending((p) => new Set(p).add(name));
    try {
      await api.skill.install({ name, url });
      setAlert(null);
      skills.reload();
      void refetchIndex();
    } catch (e) {
      setAlert(describeError(e));
    } finally {
      setPending((p) => {
        const n = new Set(p);
        n.delete(name);
        return n;
      });
    }
  };
  const saveIndex = () => {
    const v = draft().trim();
    setIndexUrl(v);
    try {
      globalThis.localStorage?.setItem(SKILL_INDEX_KEY, v);
    } catch {
      /* storage unavailable */
    }
  };

  return (
    <section data-page="skills" aria-label="Skills" class="flex flex-col gap-4">
      <h2 class="text-[15px] font-semibold text-foreground">Skills</h2>
      <Show when={alert()}>
        <Alert variant="destructive" data-slot="skills-alert">
          {alert()}
        </Alert>
      </Show>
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
                  <div class="flex items-center gap-3">
                    <Badge data-slot="source" variant="secondary">
                      {skill.source}
                    </Badge>
                    <Switch
                      aria-label={`Enable ${skill.name}`}
                      data-slot="skill-enabled"
                      checked={shownEnabled(overrides(), skill.name, skill.enabled)}
                      onChange={(v) => void toggle(skill.name, v)}
                    />
                  </div>
                </CardHeader>
              </Card>
            )}
          </For>
        </div>
      </ScreenError>
      <div data-slot="skill-index" class="flex flex-col gap-3">
        <div class="flex items-center justify-between gap-4">
          <h3 class="text-base font-semibold text-foreground">Skill index</h3>
          <Show when={validIndex()}>
            <a
              data-slot="find-more-skills"
              href={validIndex()}
              target="_blank"
              rel="noopener noreferrer"
              class="text-sm text-primary underline-offset-4 hover:underline"
            >
              Find more skills
            </a>
          </Show>
        </div>
        <form
          class="flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            saveIndex();
          }}
        >
          <Input
            aria-label="Skill index URL"
            placeholder="https://"
            value={draft()}
            onInput={(e) => setDraft(e.currentTarget.value)}
            class="flex-1"
          />
          <Button type="submit" variant="secondary">
            Save
          </Button>
        </form>
        <Show when={indexUrl() && !validIndex()}>
          <p role="alert" class="text-sm text-danger">
            The skill index URL must start with https://.
          </p>
        </Show>
        <Show when={entries.error}>
          <p role="alert" class="text-sm text-danger">
            {describeError(entries.error)}
          </p>
        </Show>
        <ul aria-label="Skill index entries" class="flex flex-col gap-2">
          <For each={validIndex() ? (entries()?.data ?? []) : []}>
            {(entry) => (
              <li data-index-entry={entry.name} class="flex items-center justify-between gap-4 rounded-lg border border-border p-3">
                <div class="flex flex-col gap-0.5">
                  <span class="text-sm font-medium text-foreground">
                    {entry.name} <span class="font-mono text-xs text-muted-foreground">{entry.version}</span>
                  </span>
                  <span class="text-sm text-muted-foreground">{entry.description}</span>
                </div>
                <Button
                  variant="outline"
                  data-slot="install"
                  disabled={pending().has(entry.name) || entry.installed}
                  aria-busy={pending().has(entry.name)}
                  aria-label={`Install ${entry.name}`}
                  onClick={() => void install(entry.name)}
                >
                  {entry.installed ? "Installed" : "Install"}
                </Button>
              </li>
            )}
          </For>
        </ul>
      </div>
    </section>
  );
}
