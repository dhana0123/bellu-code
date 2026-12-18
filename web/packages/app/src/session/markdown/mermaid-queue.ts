/** FIFO queue: tasks run strictly one at a time, in submission order. A failing task does not block later ones. */
let tail: Promise<unknown> = Promise.resolve();
let counter = 0;

export function enqueueMermaid<T>(task: () => Promise<T>): Promise<T> {
  const run = tail.then(task, task);
  tail = run.catch(() => undefined);
  return run;
}

/** Unique, DOM-id-safe id for each `mermaid.render` call. */
export function nextMermaidId(): string {
  counter += 1;
  return `bellu-mermaid-${counter}`;
}
