import { Alert, AlertDescription, Button } from "@bellucode/ui";
import { X } from "lucide-solid";
import { Show } from "solid-js";
import { BASIC_NOTE, IntelMark, STRIP, StripText } from "./intel-banner";
import { BASIC_BANNER_TEXT, BASIC_SUMMARY_TEXT, type VulnKind } from "./source";
import { bannerVisible, summaryVisible } from "./source";

interface SourceProps {
  /** Active source kind, null while unknown. */
  kind: VulnKind | null | undefined;
}

/** Dismissible banner for the basic source. Renders nothing otherwise. */
export function BasicBanner(props: SourceProps & { dismissed: boolean; onDismiss: () => void; onSignIn: () => void }) {
  return (
    <Show when={bannerVisible(props.kind, props.dismissed)}>
      <Alert variant="default" role="status" data-part="basic-banner" class="flex flex-col gap-2">
        <AlertDescription>{BASIC_BANNER_TEXT}</AlertDescription>
        <div class="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => props.onSignIn()}>
            Sign in
          </Button>
          <Button variant="ghost" size="sm" onClick={() => props.onDismiss()}>
            Dismiss
          </Button>
        </div>
      </Alert>
    </Show>
  );
}

/** One summary line, shown whenever the source is basic (also after the banner is dismissed). */
export function BasicSummary(props: SourceProps) {
  return (
    <Show when={summaryVisible(props.kind)}>
      <p data-part="basic-summary" class="text-muted-foreground">
        {BASIC_SUMMARY_TEXT}
      </p>
    </Show>
  );
}
/**
 * One-row Basic-source strip with the Bellu Intel logo, for pages without the sign-in controller
 * (Findings). Dismissing shortens it to the summary line; it stays while the source is basic.
 */
export function BasicStrip(props: SourceProps & { dismissed: boolean; onDismiss: () => void; onSignIn?: () => void }) {
  return (
    <Show when={summaryVisible(props.kind)}>
      <div role="status" data-part="basic-strip" data-dismissed={props.dismissed} class={STRIP}>
        <IntelMark />
        <StripText>
          <Show when={bannerVisible(props.kind, props.dismissed)} fallback={<span data-part="basic-summary">{BASIC_SUMMARY_TEXT}</span>}>
            <span data-part="basic-banner">{BASIC_NOTE}</span>
          </Show>
        </StripText>
        <Show when={props.onSignIn}>
          {(signIn) => (
            <Button variant="outline" size="sm" onClick={() => signIn()()}>
              Sign in
            </Button>
          )}
        </Show>
        <Show when={bannerVisible(props.kind, props.dismissed)}>
          <button
            type="button"
            aria-label="Dismiss"
            onClick={() => props.onDismiss()}
            class="inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <X size={14} />
          </button>
        </Show>
      </div>
    </Show>
  );
}
