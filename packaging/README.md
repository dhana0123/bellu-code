# Packages

Each tagged release publishes the CLI to npm (also used by bun), the Homebrew tap and the AUR, in
the `packages` job of `.github/workflows/release.yml`. A step is skipped while its secret is unset.

| Command | Source | Secret |
|---|---|---|
| `npm install -g @belluai/cli` | `packaging/npm` | `NPM_TOKEN` |
| `bun install -g --trust @belluai/cli` | same npm package | `NPM_TOKEN` |
| `brew install dhana0123/tap/bellu` | `packaging/render.py` → `dhana0123/homebrew-tap` | `HOMEBREW_TAP_TOKEN` |
| `paru -S bellu-code-bin` | `packaging/render.py` → AUR `bellu-code-bin` | `AUR_SSH_KEY` |

All of them download the CLI archives of the GitHub release and check `SHA256SUMS`.

## One-time setup

1. **npm**: create the `belluai` org on npmjs.com, then an *Automation* access token, and add it to
   this repo as the `NPM_TOKEN` secret.
2. **Homebrew**: create the public repo `dhana0123/homebrew-tap` with any first commit. Create a
   fine-grained token with *Contents: read and write* on that repo and add it as `HOMEBREW_TAP_TOKEN`.
3. **AUR**: create an account on aur.archlinux.org and add an SSH public key to it
   (`ssh-keygen -t ed25519 -f aur`). Add the private key (`aur`) as the `AUR_SSH_KEY` secret. The
   first push creates the `bellu-code-bin` package.

Secrets go under *Settings → Secrets and variables → Actions* of `dhana0123/bellu-code`.

## Publishing an existing release

Run the `release` workflow from the Actions tab with the version, or render by hand:

```sh
gh release download v0.0.55 --repo dhana0123/bellu-code --pattern SHA256SUMS --dir /tmp
python3 packaging/render.py 0.0.55 /tmp/SHA256SUMS /tmp/pkg
```

## Test the npm package locally

```sh
cd packaging/npm && npm version 0.0.55 --no-git-tag-version && npm pack
npm install -g --prefix /tmp/b ./belluai-cli-0.0.55.tgz && /tmp/b/bin/bellu help
git checkout package.json
```
