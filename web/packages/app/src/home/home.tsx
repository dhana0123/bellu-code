import type { SessionInfo } from "@bellucode/client";
import { Button } from "@bellucode/ui";
import { A, useNavigate } from "@solidjs/router";
import { createMemo, createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { ScreenError } from "../shell/errors";
import { SessionActionsBar } from "../session/header";
import { createSessionsStore } from "../state/sessions";

/** Newest first by last update time; ties keep a stable order by id. */
export function sortSessions(list: readonly SessionInfo[]): SessionInfo[] {
  return [...list].sort((a, b) => b.time_updated - a.time_updated || a.id.localeCompare(b.id));
}

export function formatTime(ms: number): string {
  return new Date(ms).toLocaleString();
}

/** Home screen: the session list (newest first) with a way to start and open sessions. */
export function Home() {
  const client = useClient();
  const events = useEvents();
  const navigate = useNavigate();
  const store = createSessionsStore();
  const [error, setError] = createSignal<unknown>(null);
  const [loaded, setLoaded] = createSignal(false);
  const sessions = createMemo(() => sortSessions(Object.values(store.state.sessions)));

  const load = async () => {
    try {
      const result = await client.session.list();
      store.loadSessions(result.data ?? []);
      setError(null);
    } catch (e) {
      // Keep the data already shown; only add the error indication.
      setError(e);
    } finally {
      setLoaded(true);
    }
  };

  onMount(() => {
    const off = events.listen((event) => {
      if (event.type === "server.resync") void load();
      else store.dispatch(event);
    });
    onCleanup(off);
    void load();
  });

  return (
    <section data-screen="Home">
      <header style={{ display: "flex", "align-items": "center", gap: "12px" }}>
        <h1 style={{ flex: "1" }}>Sessions</h1>
        <Button variant="primary" onClick={() => navigate("/new-session")}>
          New session
        </Button>
      </header>
      <ScreenError error={error()} onRetry={() => void load()}>
        <Show when={sessions().length > 0} fallback={<Show when={loaded()}><p data-empty>No sessions yet</p></Show>}>
          <ul data-session-list style={{ "list-style": "none", padding: "0" }}>
            <For each={sessions()}>
              {(session) => (
                <li data-session-id={session.id}>
                  <A href={`/session/${session.id}`}>{session.title}</A>
                  <small> {formatTime(session.time_updated)}</small>
                  <Show when={session.busy}>
                    <small data-busy> Running</small>
                  </Show>
                  <SessionActionsBar session={session} busy={session.busy} />
                </li>
              )}
            </For>
          </ul>
        </Show>
      </ScreenError>
    </section>
  );
}
