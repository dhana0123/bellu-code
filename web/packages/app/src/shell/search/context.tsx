import { createContext, createSignal, useContext, type Accessor, type ParentProps } from "solid-js";

export interface SearchControl {
  /** Opens the modal, or focuses its field when it is already open. */
  open: () => void;
  close: () => void;
  isOpen: Accessor<boolean>;
  /** The modal registers how to focus its field. */
  bindFocus: (focus: () => void) => void;
}

const SearchContext = createContext<SearchControl>();

export function SearchProvider(props: ParentProps) {
  const [isOpen, setOpen] = createSignal(false);
  let focus: (() => void) | undefined;
  const control: SearchControl = {
    open: () => {
      if (isOpen()) focus?.();
      else setOpen(true);
    },
    close: () => setOpen(false),
    isOpen,
    bindFocus: (f) => (focus = f),
  };
  return <SearchContext.Provider value={control}>{props.children}</SearchContext.Provider>;
}

/** The Search modal control, or undefined outside the Shell (some tests render pieces alone). */
export function useSearch(): SearchControl | undefined {
  return useContext(SearchContext);
}
