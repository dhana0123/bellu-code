import type { ItemKind } from "./model";

/**
 * Prompts that start a chat in which Bellu Code sets an item up with the user. Each asks the agent to
 * interview the user first, so the chat opens with a question instead of a guess.
 */
export const SETUP_PROMPTS: Partial<Record<ItemKind, { label: string; prompt: string }>> = {
  skills: {
    label: "Create with Bellu Code",
    prompt:
      "Help me create a new Bellu Code skill. First ask me what the skill should help you do and when you should use it; ask one short question at a time until it is clear. " +
      "Then write it as ~/.config/bellu/skills/<name>/SKILL.md (or .bellu/skills/<name>/SKILL.md if I want it only for this project), with name and description in the YAML front matter and clear step-by-step instructions below. " +
      "Show me the file and tell me how to run it with /<name>.",
  },
  mcp: {
    label: "Add with Bellu Code",
    prompt:
      "Help me add an MCP server to Bellu Code. Ask me which service or tool I want to connect, then add the server under mcp in my config, " +
      "explain any keys or sign-in it needs, and check that it connects.",
  },
  plugins: {
    label: "Add with Bellu Code",
    prompt:
      "Help me add a Bellu Code plugin. Ask me what I want the plugin to do, suggest how to build or install it, then add it under plugins in my config and check that it starts.",
  },
  subagents: {
    label: "Create with Bellu Code",
    prompt:
      "Help me create a Bellu Code subagent. Ask me what job it should do and which tools it needs, then add it under agents in my config with mode subagent, a description and a focused prompt.",
  },
  commands: {
    label: "Create with Bellu Code",
    prompt:
      "Help me create a Bellu Code slash command. Ask me what the command should do and what arguments it takes, then write it as .bellu/commands/<name>.md with $ARGUMENTS where the arguments go.",
  },
};

/** The Home address that opens a new chat with `prompt` in the box. */
export const chatWithPrompt = (prompt: string): string => `/?prompt=${encodeURIComponent(prompt)}`;
