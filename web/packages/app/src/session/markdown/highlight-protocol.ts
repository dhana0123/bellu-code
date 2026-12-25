/** Message sent from the highlight client to the worker. */
export interface HighlightRequest {
  id: number;
  code: string;
  lang: string;
}

/**
 * Worker reply. `html` is null when the language is unsupported or highlighting
 * failed inside the worker; `error` is set when the worker threw.
 */
export interface HighlightResponse {
  id: number;
  html?: string | null;
  error?: string;
}
