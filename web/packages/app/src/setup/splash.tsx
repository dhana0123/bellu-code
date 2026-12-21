import { Logo } from "@bellucode/ui";

/** Full-screen loading view: the rounded logo mark with a soft glow, centred on the theme background. */
export function Splash() {
  return (
    <div data-setup-splash class="flex h-screen w-screen items-center justify-center bg-background">
      <div class="animate-pulse rounded-[28%] shadow-[0_16px_48px_-8px_rgb(255_74_35/0.45)]">
        <Logo variant="mark" class="size-20" />
      </div>
    </div>
  );
}
