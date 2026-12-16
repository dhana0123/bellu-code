import { Button, Input } from "@bellucode/ui";
import { useNavigate } from "@solidjs/router";
import { createSignal } from "solid-js";
import { useClient } from "../events/provider";
import { ScreenError } from "../shell/errors";

export const MAX_TITLE = 256;

/** Returns an error message for a title the server would reject, or null. Empty means "use the default". */
export function titleProblem(title: string): string | null {
  const t = title.trim();
  if (t.length === 0) return null;
  return t.length > MAX_TITLE ? `Title must be at most ${MAX_TITLE} characters` : null;
}

/** New-session screen: optional title, then create and open the session. */
export function NewSession() {
  const client = useClient();
  const navigate = useNavigate();
  const [title, setTitle] = createSignal("");
  const [error, setError] = createSignal<unknown>(null);
  const [busy, setBusy] = createSignal(false);
  const problem = () => titleProblem(title());

  const create = async (e?: Event) => {
    e?.preventDefault();
    if (busy() || problem()) return;
    setBusy(true);
    try {
      const t = title().trim();
      const session = await client.session.create(t ? { title: t } : {});
      setError(null);
      navigate(`/session/${session.id}`);
    } catch (err) {
      // The typed title stays in the input.
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section data-screen="New session">
      <h1>New session</h1>
      <ScreenError error={error()} onRetry={() => void create()}>
        <form onSubmit={create} style={{ display: "flex", gap: "8px" }}>
          <Input
            aria-label="Session title"
            placeholder="Session title (optional)"
            value={title()}
            invalid={!!problem()}
            onInput={(e) => setTitle(e.currentTarget.value)}
          />
          <Button type="submit" variant="primary" disabled={busy() || !!problem()}>
            Create session
          </Button>
        </form>
        {problem() ? <p role="alert">{problem()}</p> : null}
      </ScreenError>
    </section>
  );
}
