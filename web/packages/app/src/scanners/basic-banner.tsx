import { Alert, AlertDescription, Button } from "@bellucode/ui";
import { Show, type JSX } from "solid-js";
import { BASIC_LEAD, BASIC_NOTE, IntelMark, STRIP, StripText } from "./intel-banner";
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
 * Basic-source strip with the Bellu Intel logo: what runs now and what Bellu Intel adds, always in full.
 * It has no dismiss; it goes away once Bellu Intel or an own graph is the source.
 */
export function BasicStrip(props: SourceProps & { onSignIn?: () => void; /** Extra actions after Sign in. */ actions?: JSX.Element }) {
  return (
    <Show when={summaryVisible(props.kind)}>
      <div role="status" data-part="basic-strip" class={STRIP}>
        <IntelMark />
        <StripText lead={BASIC_LEAD}>
          <span data-part="basic-banner">{BASIC_NOTE}</span>
        </StripText>
        <Show when={props.onSignIn}>
          {(signIn) => (
            <Button variant="outline" size="sm" onClick={() => signIn()()}>
              Sign in
            </Button>
          )}
        </Show>
        {props.actions}
      </div>
    </Show>
  );
}
