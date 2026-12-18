import { For, type JSX } from "solid-js"
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from "./components/tabs"

export interface TabItem {
  id: string
  label: string
}
export interface TabsProps {
  tabs: readonly TabItem[]
  value: string
  onChange: (id: string) => void
  "aria-label"?: string
  class?: string
  /** Panel content for the selected tab. */
  children?: JSX.Element
}

/** Legacy tabs API, now built on the Kobalte components. */
export function Tabs(props: TabsProps) {
  return (
    <TabsRoot value={props.value} onChange={props.onChange} class={props.class} data-component="tabs">
      <TabsList aria-label={props["aria-label"]}>
        <For each={props.tabs}>{(tab) => <TabsTrigger value={tab.id}>{tab.label}</TabsTrigger>}</For>
      </TabsList>
      <TabsContent value={props.value}>{props.children}</TabsContent>
    </TabsRoot>
  )
}
