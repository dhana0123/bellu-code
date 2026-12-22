import { Button } from "@bellucode/ui";
import { Show } from "solid-js";
import { updates } from "./logic/updates";

/**
 * Update card in the sidebar footer, above the account row. It shows when an update is ready to
 * install, or (unsigned macOS) ready to download. Later hides it for that version.
 */
export function UpdateBanner() {
  const u = updates();
  return (
    <Show when={u.banner()}>
      {(b) => (
        <div
          role="status"
          data-update-banner={b().kind}
          class="flex flex-col gap-2 rounded-lg border border-hairline bg-layer-1 px-3 py-2 text-[12px] leading-4"
        >
          <div class="min-w-0">
            <div class="font-medium text-foreground">Update available</div>
            <div class="truncate text-muted-foreground">
              {b().kind === "restart" ? `Version ${b().version} is ready to install.` : `Version ${b().version} can be downloaded.`}
            </div>
          </div>
          <div class="flex items-center gap-2">
            <Show
              when={b().kind === "download" ? (b() as { url: string }).url : undefined}
              fallback={
                <Button size="sm" class="flex-1" onClick={u.restart}>
                  Restart to update
                </Button>
              }
            >
              {(url) => (
                <Button size="sm" class="flex-1" onClick={() => u.download(url())}>
                  Download
                </Button>
              )}
            </Show>
            <Button size="sm" variant="ghost" onClick={u.dismiss}>
              Later
            </Button>
          </div>
        </div>
      )}
    </Show>
  );
}
