export type FeedbackValue = "good" | "bad";
export type FeedbackState = Readonly<Record<string, FeedbackValue>>;

/** Returns a new state with the message's value set, or removed when `value` is null. */
export function applyFeedback(state: FeedbackState, messageId: string, value: FeedbackValue | null): FeedbackState {
  const next = { ...state };
  if (value === null) delete next[messageId];
  else next[messageId] = value;
  return next;
}
