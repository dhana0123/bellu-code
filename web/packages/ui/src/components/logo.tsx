import { Show, splitProps } from "solid-js"
import { cn } from "../lib/cn"

// Brand assets (/brand-bellu-code). The #FF4A23 tile and black glyph are fixed brand colours.
// Only the wordmark switches with the `dark` class (black on light, white on dark).
const BRAND_TILE = "#FF4A23"
const MARK_A = "M319 122.058L121 36L175.525 128.158L121 209.684L319 122.058Z"
const MARK_B = "M319 295.742L121 209.684L175.525 301.842L121 383.368L319 295.742Z"
const LABEL = "M131.052 79V19.66H159.088C168.72 19.66 173.536 24.476 173.536 34.108V39.268C173.536 41.2173 172.963 42.88 171.816 44.256L168.806 47.868L172.418 50.878C174.31 52.426 175.256 54.7193 175.256 57.758V64.552C175.256 74.184 170.44 79 160.808 79H131.052ZM143.436 67.82H160.292C162.012 67.82 162.872 66.96 162.872 65.24V56.64C162.872 54.92 162.012 54.06 160.292 54.06H143.436V67.82ZM143.436 42.88H158.572C160.292 42.88 161.152 42.02 161.152 40.3V33.42C161.152 31.7 160.292 30.84 158.572 30.84H143.436V42.88ZM183.714 79V19.66H224.306V30.84H196.098V42.88H221.726V54.06H196.098V67.82H224.306V79H183.714ZM232.176 79V19.66H244.56V67.82H270.188V79H232.176ZM275.851 79V19.66H288.235V67.82H313.863V79H275.851ZM319.01 64.552V19.66H331.394V65.24C331.394 66.96 332.254 67.82 333.974 67.82H350.83C352.55 67.82 353.41 66.96 353.41 65.24V19.66H365.794V64.552C365.794 74.184 360.978 79 351.346 79H333.458C323.826 79 319.01 74.184 319.01 64.552ZM392.327 64.552V34.108C392.327 24.476 397.143 19.66 406.775 19.66H429.737L435.499 24.132V30.84H407.291C405.571 30.84 404.711 31.7 404.711 33.42V65.24C404.711 66.96 405.571 67.82 407.291 67.82H435.499V74.528L429.737 79H406.775C397.143 79 392.327 74.184 392.327 64.552ZM442.553 64.552V34.108C442.553 24.476 447.369 19.66 457.001 19.66H476.609C486.241 19.66 491.057 24.476 491.057 34.108V64.552C491.057 74.184 486.241 79 476.609 79H457.001C447.369 79 442.553 74.184 442.553 64.552ZM454.937 65.24C454.937 66.96 455.797 67.82 457.517 67.82H476.093C477.813 67.82 478.673 66.96 478.673 65.24V33.42C478.673 31.7 477.813 30.84 476.093 30.84H457.517C455.797 30.84 454.937 31.7 454.937 33.42V65.24ZM500.862 79V19.66H523.394C539.562 19.66 547.646 27.744 547.646 43.912V54.748C547.646 70.916 539.562 79 523.394 79H500.862ZM513.246 67.82H524.082C531.535 67.82 535.262 64.0933 535.262 56.64V42.02C535.262 34.5667 531.535 30.84 524.082 30.84H513.246V67.82ZM556.631 79V19.66H597.223V30.84H569.015V42.88H594.643V54.06H569.015V67.82H597.223V79H556.631Z"
const GLYPH_A = "M73.0883 29.2956L27.7231 9.57825L40.2156 30.6931L27.7231 49.3722L73.0883 29.2956Z"
const GLYPH_B = "M73.0883 69.0896L27.7231 49.3722L40.2156 70.4871L27.7231 89.1662L73.0883 69.0896Z"

export interface LogoProps {
  /** "mark" is the square logo; "label" adds the Bellu Code wordmark. */
  variant?: "mark" | "label"
  /** "brand" uses the fixed brand colours; "muted" draws the mark in the theme's muted grey. */
  tone?: "brand" | "muted"
  class?: string
  title?: string
}

export function Logo(props: LogoProps) {
  const [local] = splitProps(props, ["variant", "tone", "class", "title"])
  const muted = () => local.tone === "muted"
  const title = () => local.title ?? "Bellu Code"
  return (
    <Show
      when={local.variant === "label"}
      fallback={
        <svg
          data-slot="logo"
          data-variant="mark"
          role="img"
          aria-label={title()}
          viewBox="0 0 419 419"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
          class={cn("size-6 shrink-0", local.class)}
        >
          <Show
            when={muted()}
            fallback={
              <>
                <rect width="419" height="419" rx="96" fill={BRAND_TILE} />
                <path d={MARK_A} fill="black" stroke="black" />
                <path d={MARK_B} fill="black" stroke="black" />
              </>
            }
          >
            <rect width="419" height="419" rx="96" class="fill-muted-foreground" />
            <path d={MARK_A} class="fill-background stroke-background" />
            <path d={MARK_B} class="fill-background stroke-background" />
          </Show>
        </svg>
      }
    >
      <svg
        data-slot="logo"
        data-variant="label"
        role="img"
        aria-label={title()}
        viewBox="0 0 602 108"
        fill="none"
        xmlns="http://www.w3.org/2000/svg"
        class={cn("h-6 w-auto shrink-0", local.class)}
      >
        <path data-part="label" d={LABEL} class="fill-black dark:fill-white" />
        <rect y="1.33008" width="96" height="96" rx="22" fill={BRAND_TILE} />
        <path d={GLYPH_A} fill="black" stroke="black" stroke-width="0.857143" />
        <path d={GLYPH_B} fill="black" stroke="black" stroke-width="0.857143" />
      </svg>
    </Show>
  )
}
