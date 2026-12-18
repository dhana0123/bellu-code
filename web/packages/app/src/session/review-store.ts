import { createSignal, type Accessor, type Setter } from "solid-js";
import { createSessionStorageSignal } from "./logic/storage";
import type { ReviewComment } from "./logic/review";

/** Review state of one session, shared by the changes panel and the inline diff card. */
export interface ReviewStore {
  /** Line comments. Persisted to sessionStorage so a reload keeps them. Keep the array stable: DiffView matches by identity. */
  comments: Accessor<ReviewComment[]>;
  setComments: Setter<ReviewComment[]>;
  reviewMode: Accessor<boolean>;
  setReviewMode: Setter<boolean>;
}

const stores = new Map<string, ReviewStore>();

/** The review store for a session. The same instance is returned for the same id. */
export function reviewStoreFor(sessionId: string): ReviewStore {
  let store = stores.get(sessionId);
  if (!store) {
    const [comments, setComments] = createSessionStorageSignal<ReviewComment[]>(`review:${sessionId}`, []);
    const [reviewMode, setReviewMode] = createSignal(false);
    store = { comments, setComments, reviewMode, setReviewMode };
    stores.set(sessionId, store);
  }
  return store;
}

/** Drops cached stores. Used by tests. */
export function resetReviewStores(): void {
  stores.clear();
}
