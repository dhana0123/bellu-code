import { ProjectTile, type TileHue } from "@bellucode/ui";

/** A project's icon: the Bellu isometric block on the project's colour tile, for light and dark themes. */
export function ProjectIcon(props: { hue: TileHue; size?: 14 | 16 | 20 | 28; class?: string; name?: string }) {
  return <ProjectTile hue={props.hue} label={props.name ?? ""} size={props.size} class={props.class} />;
}
