import type { Part } from "@bellucode/client";
import type { Component } from "solid-js";
import type { PartView } from "../parts";

export type ToolView = Extract<PartView, { kind: "tool" }>;

/** Props shared by every tool renderer. `view.metadata` carries the tool's server-side metadata. */
export type ToolRendererProps = { part: Part; view: ToolView; sessionId?: string };
export type ToolRenderer = Component<ToolRendererProps>;
