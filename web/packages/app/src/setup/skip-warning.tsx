import { Alert, AlertDescription, Button } from "@bellucode/ui";
export const SKIP_WARNING =
  "Without Bellu Intel you get basic warnings only. Many vulnerabilities won't be found: exploited CVEs, risk ranking and fix guidance are missing.";
/** Shown when the user chooses Skip on the Bellu Intel step. "Sign in" goes back; "Skip anyway" records the skip. */
export function SkipWarning(props: { busy?: boolean; error?: string; onSignIn: () => void; onSkip: () => void }) {
  return (
    <Alert variant="default" role="alertdialog" aria-label="Skip Bellu Intel" data-part="skip-warning" class="flex flex-col gap-2">
      <AlertDescription>{SKIP_WARNING}</AlertDescription>
      {props.error ? (
        <p role="alert" class="text-[12px] text-danger">
          {props.error}
        </p>
      ) : null}
      <div class="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={props.onSignIn} disabled={props.busy}>
          Sign in
        </Button>
        <Button variant="ghost" size="sm" onClick={props.onSkip} disabled={props.busy}>
          Skip anyway
        </Button>
      </div>
    </Alert>
  );
}
