import { Logo } from "@bellucode/ui";

/** Full-screen loading view: the logo mark only, centred on the theme background. */
export function Splash() {
  return (
    <div data-setup-splash class="flex h-screen w-screen items-center justify-center bg-background">
      <Logo variant="mark" class="size-16" />
    </div>
  );
}
