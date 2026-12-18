import { createSignal, type Accessor, type Setter } from "solid-js";

const PREFIX = "bellu:";

function read<T>(key: string, fallback: T): T {
  try {
    const raw = globalThis.sessionStorage?.getItem(PREFIX + key);
    return raw == null ? fallback : (JSON.parse(raw) as T);
  } catch {
    return fallback;
  }
}

function write(key: string, value: unknown): void {
  try {
    const s = globalThis.sessionStorage;
    if (!s) return;
    if (value === undefined) s.removeItem(PREFIX + key);
    else s.setItem(PREFIX + key, JSON.stringify(value));
  } catch {
    // storage full or unavailable: the in-memory value still works
  }
}

/** A signal mirrored to sessionStorage under `key`, so a reload keeps its value (Req 16.12). */
export function createSessionStorageSignal<T>(key: string, initial: T): [Accessor<T>, Setter<T>] {
  const [value, setValue] = createSignal<T>(read(key, initial));
  const set = ((next: unknown) => {
    const v = setValue(next as never);
    write(key, v);
    return v;
  }) as Setter<T>;
  return [value, set];
}
