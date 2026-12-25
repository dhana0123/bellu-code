import { createContext, useContext } from "solid-js"

/** Runs a layout-changing toggle while keeping the header at the same viewport offset. */
export type FollowAnchor = (header: HTMLElement, run: () => void) => void

export const FollowContext = createContext<FollowAnchor | undefined>(undefined)

export function useFollowAnchor(): FollowAnchor | undefined {
  return useContext(FollowContext)
}
