---
name: report
description: Use when the user wants to report a problem with Bellu Code. Gathers version, system and config details, removes secrets, and drafts a clear issue for the user to file.
---
# Report a Bellu Code problem

1. Ask the user what they did, what they expected and what happened instead, if that is not already clear. One short question at a time.
2. Collect details with the shell tool:
   - `bellu --version`
   - the operating system and architecture (`uname -a`, or `ver` on Windows)
   - the config files that exist: `~/.config/bellu/bellu.jsonc`, `bellu.jsonc` and `.bellu/bellu.jsonc` in the project
3. Remove secrets before showing anything: API keys, tokens, passwords, `Authorization` headers, and values of `env` and `headers` entries. Replace each with `<redacted>`.
4. Try to reproduce the problem in as few steps as possible and note the exact error text.
5. Draft the issue in Markdown:
   - **Summary**: one sentence.
   - **Steps to reproduce**: numbered.
   - **Expected** and **Actual** behaviour.
   - **Environment**: version, OS, model and provider in use.
   - **Config**: the relevant redacted parts only.
   - **Logs or errors**: short excerpts in code blocks.
6. Show the draft to the user. Only file it (for example with `gh issue create`) after the user agrees and names the repository.
