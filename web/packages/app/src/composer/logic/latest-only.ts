export const FILE_SEARCH_DEBOUNCE_MS = 150;

/**
 * Debounced fetcher that applies only the latest query's answer. A call resolves to `undefined` when a
 * later call was issued before its timer fired or before its answer arrived; the later call owns the result.
 * A failure of the latest call rejects; failures of superseded calls are dropped.
 */
export function createLatestOnly<Q, R>(fetch: (query: Q) => Promise<R>, delayMs = FILE_SEARCH_DEBOUNCE_MS) {
  let latest = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let release: (() => void) | undefined;
  return (query: Q): Promise<R | undefined> => {
    const n = ++latest;
    if (timer !== undefined) clearTimeout(timer);
    release?.();
    return new Promise<R | undefined>((resolve, reject) => {
      release = () => resolve(undefined);
      timer = setTimeout(() => {
        timer = undefined;
        release = undefined;
        fetch(query).then(
          (r) => resolve(n === latest ? r : undefined),
          (e) => (n === latest ? reject(e) : resolve(undefined)),
        );
      }, delayMs);
    });
  };
}
