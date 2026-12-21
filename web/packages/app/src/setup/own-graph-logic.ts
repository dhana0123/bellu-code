import { createOperations, createRequester, type OwnGraphInput, type State, type TestResult } from "@bellucode/client";

export const MAX_URL = 2048;
export const MAX_KEY = 256;
export const DEPLOY_GUIDE_URL = "https://github.com/dhana0123/Bellu-Security-Knowledge-Graph";

export type TestCode = "url_invalid" | "unreachable" | "timeout" | "key_rejected" | "incompatible_response";

export const FAILURE_MESSAGES: Record<TestCode, string> = {
  url_invalid: "Enter an https URL (or http on localhost).",
  unreachable: "Bellu Graph could not be reached.",
  timeout: "Bellu Graph did not answer in time.",
  key_rejected: "The API key was rejected.",
  incompatible_response: "That URL does not look like a Bellu Graph.",
};
export const STORAGE_FAILED_MESSAGE = "The change was not saved. Try again.";

/** The Bellu_Client operations the Own_Graph dialog calls. */
export interface OwnGraphApi {
  get(): Promise<State>;
  test(input: OwnGraphInput): Promise<TestResult>;
  save(input: OwnGraphInput): Promise<State>;
  remove(): Promise<State>;
}

export const defaultOwnGraphApi = (): OwnGraphApi => createOwnGraphApi(createOperations(createRequester({ baseUrl: "" })));

export function createOwnGraphApi(ops: { vuln: { graph: OwnGraphApi } }): OwnGraphApi {
  const g = ops.vuln.graph;
  return { get: () => g.get(), test: (b) => g.test(b), save: (b) => g.save(b), remove: () => g.remove() };
}

export interface OwnGraphState {
  url: string;
  key: string;
  testing: boolean;
  saving: boolean;
  lastOk: { url: string; key: string } | null;
  code: TestCode | null;
  storageError: boolean;
}

export const initialOwnGraph = (url = ""): OwnGraphState => ({
  url,
  key: "",
  testing: false,
  saving: false,
  lastOk: null,
  code: null,
  storageError: false,
});

export type OwnGraphAction =
  | { type: "edit"; url?: string; key?: string }
  | { type: "testStart" }
  | { type: "testDone"; url: string; key: string; code: TestCode | null }
  | { type: "saveStart" }
  | { type: "saveDone"; ok: boolean };

export function reduce(state: OwnGraphState, action: OwnGraphAction): OwnGraphState {
  switch (action.type) {
    case "edit": {
      const url = action.url === undefined ? state.url : action.url.slice(0, MAX_URL);
      const key = action.key === undefined ? state.key : action.key.slice(0, MAX_KEY);
      const stale = state.lastOk !== null && (state.lastOk.url !== url || state.lastOk.key !== key);
      return { ...state, url, key, lastOk: stale ? null : state.lastOk, storageError: false };
    }
    case "testStart":
      return { ...state, testing: true, code: null, storageError: false };
    case "testDone": {
      const current = action.url === state.url && action.key === state.key;
      if (!current) return { ...state, testing: false };
      return { ...state, testing: false, code: action.code, lastOk: action.code ? null : { url: action.url, key: action.key } };
    }
    case "saveStart":
      return { ...state, saving: true, storageError: false };
    case "saveDone":
      return { ...state, saving: false, storageError: !action.ok };
  }
}

const inFlight = (s: OwnGraphState) => s.testing || s.saving;
export const testEnabled = (s: OwnGraphState) => s.url !== "" && s.key !== "" && !inFlight(s);
export const saveEnabled = (s: OwnGraphState) =>
  s.lastOk !== null && s.lastOk.url === s.url && s.lastOk.key === s.key && !inFlight(s);

/** The fixed sentence for the current failure, or null. */
export const failureMessage = (s: OwnGraphState): string | null =>
  s.storageError ? STORAGE_FAILED_MESSAGE : s.code ? FAILURE_MESSAGES[s.code] : null;

const isCode = (c: unknown): c is TestCode => typeof c === "string" && c in FAILURE_MESSAGES;

/** Runs Test and returns the failure code (null on success). A thrown error carrying a known code keeps it. */
export async function runTest(api: OwnGraphApi, url: string, key: string): Promise<TestCode | null> {
  try {
    const r = await api.test({ url, key });
    if (r.ok) return null;
    return isCode(r.code) ? r.code : "unreachable";
  } catch (error) {
    const code = (error as { code?: unknown } | null)?.code;
    return isCode(code) ? code : "unreachable";
  }
}
