import { Alert, Button, Card, CardContent, CardDescription, CardHeader, CardTitle, Logo, Textarea, cn } from "@bellucode/ui";
import { useNavigate } from "@solidjs/router";
import { createSignal, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";

export const MAX_TITLE = 256;

/** Returns an error message for a title the server would reject, or null. Empty means "use the default". */
export function titleProblem(title: string): string | null {
  const t = title.trim();
  if (t.length === 0) return null;
  return t.length > MAX_TITLE ? `Title must be at most ${MAX_TITLE} characters` : null;
}

/** New-session screen: optional title in a centred card, then create and open the session. */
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
    <section data-screen="New session" class="flex min-h-full items-center justify-center p-6">
      <Card class="flex w-full max-w-lg flex-col gap-4">
        <CardHeader class="items-center gap-3 text-center">
          <Logo variant="mark" class={cn("size-10", busy() && "text-shimmer")} />
          <CardTitle>
            <h1>New session</h1>
          </CardTitle>
          <CardDescription>Give the session a title, or leave it empty to use the default.</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={create} class="flex flex-col gap-3">
            <Textarea
              aria-label="Session title"
              placeholder="Session title (optional)"
              rows={3}
              value={title()}
              invalid={!!problem()}
              onInput={(e) => setTitle(e.currentTarget.value)}
            />
            <Show when={problem()}>
              <Alert variant="destructive">{problem()}</Alert>
            </Show>
            <Show when={error()}>
              <Alert variant="destructive">{describeError(error())}</Alert>
            </Show>
            <Button type="submit" variant="primary" disabled={busy() || !!problem()}>
              Create session
            </Button>
          </form>
        </CardContent>
      </Card>
    </section>
  );
}
