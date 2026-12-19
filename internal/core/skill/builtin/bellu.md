---
name: bellu
description: Use for questions about Bellu Code itself, such as how to configure it, where skills, commands, agents, MCP servers and plugins are defined, how permissions and models are picked, and how to troubleshoot it.
---
# Working with Bellu Code

Answer from the files on this machine first. Read the config before guessing, and quote the key you change.

## Config files

Bellu Code merges these files, later ones winning:

1. `~/.config/bellu/bellu.jsonc` (global)
2. `bellu.jsonc` in the project root
3. `.bellu/bellu.jsonc` in the project

`bellu.json` is read when there is no `.jsonc` file. The schema lives at `schema/config.schema.json` in the Bellu Code source.

Common keys:

- `model` and `small_model`: `provider/model`, for example `anthropic/claude-sonnet-4`.
- `providers`: API endpoints, headers and options per provider id.
- `agents`: overrides of the built-in agents and new agents (`prompt`, `model`, `mode`, `tools`, `permissions`, `steps`).
- `permissions`: tool name (or `*`) to `allow`, `ask` or `deny`, or to a map of glob pattern to action.
- `mcp`: MCP servers by name.
- `plugins`: local programs that add tools, hooks and skills.
- `skills`: extra folders to look for skills in. `disabled_skills`: skill names that are turned off.
- `commands`: slash commands by name, each with a `template` that may use `$ARGUMENTS`.
- `instructions`: extra files added to the system prompt.

## Skills

A skill is a folder with a `SKILL.md` file whose front matter has `name` and `description`, or a loose `<name>.md` file. Skills are found in:

- `~/.claude/skills`, `~/.agents/skills` and `~/.config/bellu/skills`
- `.claude/skills`, `.agents/skills` and `.bellu/skills` in the project and its parent folders
- folders declared by plugins and the `skills` config key

A skill nearer the project replaces one with the same name. Skills are turned on and off in Settings, Skills, and run with `/<name>` in the composer.

## Commands

Custom slash commands are Markdown files in `~/.config/bellu/commands` or `.bellu/commands`. The file name is the command name. Optional front matter sets `description`, `agent`, `model` and `subagent`. `$ARGUMENTS` is replaced by the text typed after the command.

## MCP servers

Add servers under `mcp` in the config, or in Settings, MCP. A local server runs a command; a remote server has a `url`. Servers that need sign-in show a Sign in button. MCP prompts appear as `/<server>:<prompt>` commands, and resources can be mentioned with `@`.

## Troubleshooting

- Check the session's folder and model in the composer footer.
- Settings, Skills lists skill files that failed to load and why.
- Settings, MCP shows each server's status and error.
- Ask the user before editing their config, and keep comments in `.jsonc` files.
