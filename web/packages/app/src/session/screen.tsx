import { useParams } from "@solidjs/router";
import { createEffect, createMemo, createSignal, on, onCleanup, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { ScreenError } from "../shell/errors";
import { createSessionsStore } from "../state/sessions";
import { Composer } from "./composer";
import { SessionHeader } from "./header";
import { PermissionDock, requestsForSession } from "./permission-dock";
import { Timeline } from "./timeline";

/** Session screen: header and the live timeline. */
export function SessionScreen() {
  const params = useParams<{ id: string }>();
  const client = useClient();
  const events = useEvents();
  const store = createSessionsStore();
  const [error, setError] = createSignal<unknown>(null);
  const [loaded, setLoaded] = createSignal(false);
  // Set when a prompt is accepted; the session.idle and session.error events clear it.
  const [running, setRunning] = createSignal(false);

  const load = async (id: string) => {
    try {
      const [info, list] = await Promise.all([client.session.get(id), client.message.list(id)]);
      if (id !== params.id) return;
      store.loadSessions([info]);
      store.loadMessages(id, list.data ?? []);
      // Pending permission requests are not part of the message list; fetch them so a reload shows the dock.
      const pending = await client.permission.list({ session: id }).catch(() => null);
      if (pending && id === params.id) store.loadPermissions(pending.data ?? []);
      setError(null);
    } catch (e) {
      // Keep what is already shown; add the error indication.
      setError(e);
    } finally {
      setLoaded(true);
    }
  };

  const off = events.listen((event) => {
    if (event.type === "server.resync") void load(params.id);
    else {
      store.dispatch(event);
      if ((event.type === "session.idle" || event.type === "session.error") && event.data.session_id === params.id) setRunning(false);
    }
  });
  onCleanup(off);
  createEffect(
    on(
      () => params.id,
      (id) => {
        setRunning(false);
        void load(id);
      },
    ),
  );

  const session = () => store.state.sessions[params.id];
  const messages = createMemo(() => (store.state.messages[params.id] ?? []).slice());

  return (
    <section data-screen="Session">
      <SessionHeader session={session()} messages={messages()} busy={running() || (session()?.busy ?? false)} onReverted={() => void load(params.id)} />
      <ScreenError error={error()} onRetry={() => void load(params.id)}>
        <Show when={messages().length > 0} fallback={<Show when={loaded()}><p data-empty>No messages yet</p></Show>}>
          <Timeline messages={messages()} parts={store.state.parts} />
        </Show>
      </ScreenError>
      <PermissionDock sessionId={params.id} requests={requestsForSession(store.state.permissions, params.id)} />
      <Composer
        sessionId={params.id}
        busy={running() || (session()?.busy ?? false)}
        onSubmitted={() => setRunning(true)}
      />
    </section>
  );
}
