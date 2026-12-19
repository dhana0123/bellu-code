/** Voice dictation over the Web Speech API. */
export interface RecognitionResultLike {
  isFinal: boolean;
  0: { transcript: string };
}
export interface RecognitionEventLike {
  resultIndex: number;
  results: ArrayLike<RecognitionResultLike>;
}
export interface RecognitionLike {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onresult: ((e: RecognitionEventLike) => void) | null;
  onerror: ((e: { error?: string }) => void) | null;
  onend: (() => void) | null;
  start(): void;
  stop(): void;
}
export type RecognitionCtor = new () => RecognitionLike;
export type SpeechWindow = Partial<{ SpeechRecognition: RecognitionCtor; webkitSpeechRecognition: RecognitionCtor; document: { documentElement?: { lang?: string } } }>;

/** The recognition constructor the browser provides, if any. */
export function speechSupport(win: SpeechWindow | undefined = typeof window === "undefined" ? undefined : (window as unknown as SpeechWindow)): RecognitionCtor | undefined {
  return win?.SpeechRecognition ?? win?.webkitSpeechRecognition;
}

export interface DictationOptions {
  win?: SpeechWindow;
  /** Defaults to the page language. */
  lang?: string;
  /** Called with each final transcript; insert it with insertAtCaret(..., {separate: true}). */
  onFinal: (text: string) => void;
  /** Called with the current interim text ("" clears it). Never part of the draft. */
  onInterim: (text: string) => void;
  /** Called with the error name, e.g. "not-allowed" or "network". */
  onError: (error: string) => void;
  onEnd: () => void;
}
export interface Dictation {
  start(): void;
  stop(): void;
  active(): boolean;
}

export function createDictation(opts: DictationOptions): Dictation | undefined {
  const Ctor = speechSupport(opts.win);
  if (!Ctor) return undefined;
  let rec: RecognitionLike | undefined;
  const finish = () => {
    if (!rec) return;
    const r = rec;
    rec = undefined;
    r.onresult = r.onerror = r.onend = null;
    opts.onInterim("");
    opts.onEnd();
  };
  return {
    active: () => rec !== undefined,
    start() {
      if (rec) return;
      const r = new Ctor();
      r.lang = opts.lang ?? (opts.win as { document?: { documentElement?: { lang?: string } } } | undefined)?.document?.documentElement?.lang ?? "en-US";
      r.continuous = true;
      r.interimResults = true;
      r.onresult = (e) => {
        let interim = "";
        for (let i = e.resultIndex; i < e.results.length; i++) {
          const res = e.results[i];
          const t = res[0].transcript;
          if (res.isFinal) {
            if (t.trim()) opts.onFinal(t.trim());
          } else interim += t;
        }
        opts.onInterim(interim);
      };
      r.onerror = (e) => {
        const wasActive = rec === r;
        const err = e.error || "unknown";
        try {
          r.stop();
        } catch {
          /* already stopped */
        }
        if (wasActive) {
          opts.onError(err);
          finish();
        }
      };
      r.onend = finish;
      rec = r;
      try {
        r.start();
      } catch {
        opts.onError("start-failed");
        finish();
      }
    },
    stop() {
      const r = rec;
      if (!r) return;
      try {
        r.stop();
      } catch {
        /* ignore */
      }
      finish();
    },
  };
}
