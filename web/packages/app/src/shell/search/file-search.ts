import { createEffect, createSignal, on, onCleanup, type Accessor } from "solid-js";
import { debounce } from "../../session/logic/debounce";
import type { FileState } from "./logic";

/** The part of the client the file search uses. */
export interface FileFinder {
  fs: { find: (id: string, query?: { limit?: number; query?: string }) => Promise<{ paths: null | string[] }> };
}

export const FILE_SEARCH_DELAY_MS = 150;

/**
 * Files of the open session matching the query. Null without a session. Requests wait 150 ms after the
 * last change; a response for an older query is dropped. While a request runs the last paths stay.
 */
export function createFileSearch(
  client: FileFinder,
  sessionId: Accessor<string | null>,
  query: Accessor<string>,
  limit: Accessor<number>,
): Accessor<FileState> {
  const [paths, setPaths] = createSignal<readonly string[]>([]);
  const [loading, setLoading] = createSignal(false);
  const [error, setError] = createSignal(false);
  let seq = 0;

  const request = debounce((id: string, q: string, n: number, ticket: number) => {
    client.fs.find(id, { query: q, limit: n }).then(
      (res) => {
        if (ticket !== seq) return;
        setPaths(res.paths ?? []);
        setError(false);
        setLoading(false);
      },
      () => {
        if (ticket !== seq) return;
        setError(true);
        setLoading(false);
      },
    );
  }, FILE_SEARCH_DELAY_MS);
  onCleanup(() => {
    request.cancel();
    seq++;
  });

  createEffect(
    on([sessionId, () => query().trim(), limit], ([id, q, n]) => {
      const ticket = ++seq;
      request.cancel();
      if (!id || q === "") {
        setPaths([]);
        setLoading(false);
        setError(false);
        return;
      }
      setLoading(true);
      request(id, q, n, ticket);
    }),
  );

  return () => (sessionId() ? { paths: paths(), loading: loading(), error: error() } : null);
}
