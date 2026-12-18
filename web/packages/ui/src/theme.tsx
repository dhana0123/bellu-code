import { createContext, createEffect, createSignal, onCleanup, useContext, type Accessor, type JSX } from "solid-js"

export type Scheme = "light" | "dark"
export type Preference = Scheme | "system"

/** Id of the Bellu theme. */
export const BELLU_THEME_ID = "bellu"
export const SCHEME_STORAGE_KEY = "bellucode-color-scheme"

const DARK_QUERY = "(prefers-color-scheme: dark)"

type ReadableStorage = Pick<Storage, "getItem">
type WritableStorage = Pick<Storage, "setItem">

export function resolveScheme(pref: Preference, systemDark: boolean): Scheme {
  if (pref === "system") return systemDark ? "dark" : "light"
  return pref
}

/** Reads the stored preference. Missing, unknown or unreadable values give `system`. */
export function readPreference(storage?: ReadableStorage | null): Preference {
  try {
    const value = storage?.getItem(SCHEME_STORAGE_KEY)
    if (value === "light" || value === "dark" || value === "system") return value
  } catch {
    // Storage may be missing or blocked.
  }
  return "system"
}

/** Stores the preference. Returns false when storage rejects the write. */
export function writePreference(storage: WritableStorage | null | undefined, pref: Preference): boolean {
  try {
    storage?.setItem(SCHEME_STORAGE_KEY, pref)
    return !!storage
  } catch {
    return false
  }
}

function getStorage(): Storage | undefined {
  try {
    return globalThis.localStorage
  } catch {
    return undefined
  }
}

interface ThemeContextValue {
  themeId: string
  preference: Accessor<Preference>
  scheme: Accessor<Scheme>
  setPreference: (value: Preference) => void
}

const ThemeContext = createContext<ThemeContextValue>()

/** Toggles the `dark` class on the document element from the stored preference. */
export function ThemeProvider(props: { children: JSX.Element }) {
  const media = globalThis.matchMedia?.(DARK_QUERY)
  const [preference, setPreferenceSignal] = createSignal<Preference>(readPreference(getStorage()))
  const [systemDark, setSystemDark] = createSignal(!!media?.matches)
  const scheme = () => resolveScheme(preference(), systemDark())

  if (media) {
    const onChange = (e: MediaQueryListEvent) => setSystemDark(e.matches)
    media.addEventListener?.("change", onChange)
    onCleanup(() => media.removeEventListener?.("change", onChange))
  }

  createEffect(() => {
    const root = document.documentElement
    root.classList.toggle("dark", scheme() === "dark")
    root.style.colorScheme = scheme()
  })

  const setPreference = (value: Preference) => {
    setPreferenceSignal(value)
    writePreference(getStorage(), value)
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
