import {
  MenuPanelItem,
  MenuPanelSearch,
  MenuPanelSection,
  MenuPanelSeparator,
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@bellucode/ui";
import { ChevronDown, Cloud, Folder, FolderOpen, Laptop, Plus } from "lucide-solid";
import { createMemo, createSignal, For } from "solid-js";
import { useShellData } from "../shell/shell-data";

/** Chip above the composer that opens the start menu: where the new session starts. View only for now. */
export function StartMenu() {
  const data = useShellData();
  const [query, setQuery] = createSignal("");
  const recents = createMemo(() => {
    const q = query().trim().toLowerCase();
    return data
      .projects()
      .filter((p) => !q || p.name.toLowerCase().includes(q))
      .slice(0, 5);
  });

  return (
    <Popover placement="bottom-start" gutter={6}>
      <PopoverTrigger
        class="inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[expanded]:text-foreground"
      >
        Start from scratch <ChevronDown size={12} />
      </PopoverTrigger>
      <PopoverContent class="w-[300px] overflow-hidden border border-hairline p-0">
        <MenuPanelSearch
          placeholder="Search repos, workspaces…"
          aria-label="Search repos and workspaces"
          value={query()}
          onInput={(e) => setQuery(e.currentTarget.value)}
          autofocus
        />
        <MenuPanelSection label="Recents">
          <MenuPanelItem icon={<Plus size={15} />} label="Start from scratch" selected />
          <For each={recents()}>{(project) => <MenuPanelItem icon={<Folder size={15} />} label={project.name} />}</For>
        </MenuPanelSection>
        <MenuPanelSeparator />
        <MenuPanelSection label="Workspaces">
          <MenuPanelItem icon={<Laptop size={15} />} label="This computer" submenu />
          <MenuPanelItem icon={<Cloud size={15} />} label="Remote" submenu />
        </MenuPanelSection>
        <MenuPanelSeparator />
        <MenuPanelSection>
          <MenuPanelItem icon={<FolderOpen size={15} />} label="Use existing…" submenu />
        </MenuPanelSection>
      </PopoverContent>
    </Popover>
  );
}
