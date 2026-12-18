import { createContext, createSignal, onCleanup, useContext, type Accessor, type JSX, type ParentProps } from "solid-js";

interface HeaderSlot {
  content: Accessor<JSX.Element | undefined>;
  set: (content: JSX.Element | undefined) => void;
}
const HeaderSlotContext = createContext<HeaderSlot>();

/** Lets a screen put content (such as its title) at the start of the shell's top bar. */
export function HeaderSlotProvider(props: ParentProps) {
  const [content, setContent] = createSignal<JSX.Element | undefined>();
  return <HeaderSlotContext.Provider value={{ content, set: (c) => setContent(() => c) }}>{props.children}</HeaderSlotContext.Provider>;
}

export function useHeaderSlot(): HeaderSlot | undefined {
  return useContext(HeaderSlotContext);
}

/** Renders nothing in place; shows its children in the shell top bar while mounted. */
export function HeaderContent(props: { children: JSX.Element }) {
  const slot = useHeaderSlot();
  slot?.set(props.children);
  onCleanup(() => slot?.set(undefined));
  return null;
}
