import { highlight } from "./highlight";
import type { HighlightRequest, HighlightResponse } from "./highlight-protocol";

// Minimal view of the dedicated worker global; avoids pulling the webworker lib into the app tsconfig.
interface WorkerScope {
  onmessage: ((e: MessageEvent<HighlightRequest>) => void) | null;
  postMessage(message: HighlightResponse): void;
}

const scope = self as unknown as WorkerScope;

scope.onmessage = async (e) => {
  const { id, code, lang } = e.data;
  try {
    scope.postMessage({ id, html: await highlight(code, lang) });
  } catch (err) {
    scope.postMessage({ id, error: err instanceof Error ? err.message : String(err) });
  }
};
