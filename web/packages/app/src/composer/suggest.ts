import type { CommandInfo } from "@bellucode/client";
import type { BelluClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { createLatestOnly } from "./logic/latest-only";
import type { MentionTarget } from "./logic/mention";

export interface MentionResult {
  targets: MentionTarget[];
  /** One text line per source that failed; the other sources still contribute targets. */
  errors: string[];
}
export interface CommandResult {
  commands: CommandInfo[];
  errors: string[];
}

/** What the prompt box needs to offer `@` and `/` suggestions. */
export interface Suggest {
  mentions(query: string): Promise<MentionResult>;
  commands(): Promise<CommandResult>;
  /** A target was inserted into the text. */
  picked?(target: MentionTarget): void;
  /** The popup closed; cached sources may be dropped. */
  closed?(): void;
}

/** File search by query. Resolves to no files when the query was superseded by a newer one. */
export type FindFiles = (query: string) => Promise<MentionTarget[]>;
const FILE_LIMIT = 50;
/** `fs.find` behind a 150 ms debounce; only the latest query's answer is returned. */
export function createFindFiles(client: BelluClient, sessionId: string): FindFiles {
  const run = createLatestOnly(async (query: string) => {
    try {
      return await client.fs.find(sessionId, { query, limit: FILE_LIMIT });
    } catch {
      return undefined;
    }
  });
  return async (query) => {
    const found = await run(query);
    return (found?.paths ?? []).map((path): MentionTarget => ({ kind: "file", label: path, value: path }));
  };
}

const includes = (label: string, query: string) => label.toLowerCase().includes(query.toLowerCase());

type Source = { targets: MentionTarget[]; error?: string };

async function settle(name: string, run: () => Promise<MentionTarget[]>): Promise<Source> {
  try {
    return { targets: await run() };
  } catch (e) {
    return { targets: [], error: `Could not load ${name}: ${describeError(e)}` };
  }
}

/** Resources of every server. A server that cannot be listed adds an error line; the others still count. */
async function resources(client: BelluClient): Promise<Source> {
  try {
    const list = await client.mcp.resource.list();
    const failed = Object.entries(list.errors ?? {}).map(([server, reason]) => `Could not load resources of ${server}: ${reason}`);
    return {
      targets: (list.data ?? []).map((r): MentionTarget => ({ kind: "resource", label: r.name, value: r.uri, server: r.server })),
      error: failed.length ? failed.join("\n") : undefined,
    };
  } catch (e) {
    return { targets: [], error: `Could not load resources: ${describeError(e)}` };
  }
}

/** Suggestions for a session's prompt box. Sessions, agents and resources are fetched once per popup opening. */
export function createSuggest(client: BelluClient, sessionId: string, files: FindFiles = createFindFiles(client, sessionId)): Suggest {
  let cache: Promise<Source[]> | undefined;
  let commandCache: Promise<CommandResult> | undefined;
  const sources = () =>
    (cache ??= Promise.all([
      settle("sessions", async () =>
        ((await client.session.list()).data ?? [])
          .filter((s) => s.id !== sessionId)
          .map((s): MentionTarget => ({ kind: "session", label: s.title || s.id, value: s.id })),
      ),
      settle("agents", async () =>
        ((await client.agent.list()).data ?? [])
          .filter((a) => !a.hidden)
          .map((a): MentionTarget => ({ kind: "agent", label: a.name, value: a.name })),
      ),
      resources(client),
    ]));
  return {
    async mentions(query) {
      const [fileSource, rest] = await Promise.all([settle("files", () => files(query)), sources()]);
      const all = [fileSource, ...rest];
      return {
        targets: all.flatMap((s) => s.targets).filter((t) => t.kind === "file" || includes(t.label, query)),
        errors: all.flatMap((s) => (s.error ? s.error.split("\n") : [])),
      };
    },
    commands() {
      return (commandCache ??= client.command
        .list({ session: sessionId })
        .then((r): CommandResult => ({ commands: r.data ?? [], errors: [] }))
        .catch((e): CommandResult => ({ commands: [], errors: [`Could not load commands: ${describeError(e)}`] })));
    },
    closed() {
      cache = undefined;
      commandCache = undefined;
    },
  };
}
