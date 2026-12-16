import { createContext, createEffect, createSignal, onCleanup, useContext, type Accessor, type JSX } from "solid-js"
import "./brand/tokens/colors.css"
import "./brand/brand.css"
import "./brand/brand-palette.css"

export type ColorScheme = "light" | "dark"
export type SchemePreference = ColorScheme | "system"

/** Id of the Bellu theme (`brand/themes/bellu.json`); `brand-palette.css` selects on `data-theme="oc-2"`. */
export const BELLU_THEME_ID = "oc-2"
export const SCHEME_STORAGE_KEY = "bellucode-color-scheme"

interface ThemeContextValue {
  themeId: string
  preference: Accessor<SchemePreference>
  scheme: Accessor<ColorScheme>
  setPreference: (value: SchemePreference) => void
}

const ThemeContext = createContext<ThemeContextValue>()

function readStored(): SchemePreference {
  try {
    const value = localStorage.getItem(SCHEME_STORAGE_KEY)
    if (value === "light" || value === "dark" || value === "system") return value
  } catch {
    // Storage may be missing or blocked.
  }
  return "system"
}

function systemScheme(): ColorScheme {
  return globalThis.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light"
}

/** Applies `data-theme` and `data-color-scheme` on the document element. */
export function ThemeProvider(props: { children: JSX.Element }) {
  const [preference, setPreferenceSignal] = createSignal<SchemePreference>(readStored())
  const [system, setSystem] = createSignal<ColorScheme>(systemScheme())
  const scheme = () => (preference() === "system" ? system() : (preference() as ColorScheme))

  const media = globalThis.matchMedia?.("(prefers-color-scheme: dark)")
  if (media) {
    const onChange = () => setSystem(media.matches ? "dark" : "light")
    media.addEventListener?.("change", onChange)
    onCleanup(() => media.removeEventListener?.("change", onChange))
  }

  createEffect(() => {
    const root = document.documentElement
    root.dataset.theme = BELLU_THEME_ID
    root.dataset.colorScheme = scheme()
    root.style.colorScheme = scheme()
  })

  const setPreference = (value: SchemePreference) => {
    setPreferenceSignal(value)
    try {
      localStorage.setItem(SCHEME_STORAGE_KEY, value)
    } catch {
      // Ignore storage failures; the preference still applies for this session.
    }
  }

  return (
    <ThemeContext.Provider value={{ themeId: BELLU_THEME_ID, preference, scheme, setPreference }}>
      {props.children}
    </ThemeContext.Provider>
  )
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext)
  if (!ctx) throw new Error("useTheme must be used inside ThemeProvider")
  return ctx
}
