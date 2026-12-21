import { cn } from "@bellucode/ui";
import { Bot, Hammer, ListChecks } from "lucide-solid";
import type { JSX } from "solid-js";

/**
 * Agent tile colors: green for build and blue for plan; other agents get purple or cyan
 * by name. The fill and edge are the hue at low opacity; the glyph is the hue's dark face in light themes and its
 * bright face in dark ones, so it stays readable on the dark menus.
 */
const TONE = {
  build: "bg-(--bellu-cube-green-side)/20 ring-(--bellu-cube-green-side)/45 text-(--bellu-cube-green-front) dark:text-(--bellu-cube-green-side)",
  plan: "bg-(--bellu-cube-blue-side)/20 ring-(--bellu-cube-blue-side)/45 text-(--bellu-cube-blue-front) dark:text-(--bellu-cube-blue-side)",
} as const;
const OTHER = [
  "bg-(--bellu-cube-purple-side)/20 ring-(--bellu-cube-purple-side)/45 text-(--bellu-cube-purple-front) dark:text-(--bellu-cube-purple-side)",
  "bg-(--bellu-cube-cyan-side)/20 ring-(--bellu-cube-cyan-side)/45 text-(--bellu-cube-cyan-front) dark:text-(--bellu-cube-cyan-side)",
] as const;

/** Tile classes of an agent; a stable pick of purple or cyan for agents without a color of their own. */
export function agentTone(name: string): string {
  if (name in TONE) return TONE[name as keyof typeof TONE];
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return OTHER[h % OTHER.length]!;
}

/** Labels of the built-in primary agents, for places that know only an agent id. */
const BUILTIN_LABEL: Record<string, string> = { build: "Secure Build", plan: "Secure Plan" };
type Labeled = { name: string; label?: string };
const capitalize = (s: string) => (s ? s[0]!.toUpperCase() + s.slice(1) : s);
/**
 * The name the UI shows for an agent: the label the API returns, else the built-in label of build and plan,
 * else the capitalised id. Pass an agent entry, or an id with the agent list when it is known.
 */
export function agentLabel(agent: string | Labeled, agents?: readonly Labeled[]): string {
  const entry = typeof agent === "string" ? agents?.find((a) => a.name === agent) : agent;
  const id = typeof agent === "string" ? agent : agent.name;
  return entry?.label || BUILTIN_LABEL[id] || capitalize(id);
}
function glyph(name: string, size: number): JSX.Element {
  if (name === "build") return <Hammer size={size} />;
  if (name === "plan") return <ListChecks size={size} />;
  return <Bot size={size} />;
}

/** An agent's mark: its glyph on a small tile in the agent's color. `sm` fits the composer chip. */
export function AgentIcon(props: { name: string; size?: "sm" | "md"; class?: string }) {
  const sm = () => props.size === "sm";
  return (
    <span
      aria-hidden="true"
      data-agent-tile={props.name}
      class={cn(
        "inline-flex shrink-0 items-center justify-center ring-[0.5px] ring-inset",
        sm() ? "size-4 rounded-[4px]" : "size-5 rounded-[5px]",
        agentTone(props.name),
        props.class,
      )}
    >
      {glyph(props.name, sm() ? 10 : 12)}
    </span>
  );
}
