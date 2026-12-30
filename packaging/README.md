# Packages

Each tagged release publishes the CLI to npm (also used by bun), the Homebrew tap and the AUR, in
the `packages` job of `.github/workflows/release.yml`. A step is skipped while its secret is unset.

| Command | Source | Secret |
|---|---|---|
| `npm install -g @belluai/cli` | `packaging/npm` (launcher + one package per system) | `NPM_TOKEN` |
| `bun install -g @belluai/cli` | same npm package | `NPM_TOKEN` |
| `brew install dhana0123/tap/bellu` | `packaging/render.py` → `dhana0123/homebrew-tap` | `HOMEBREW_TAP_TOKEN` |
| `paru -S bellu-code-bin` | `packaging/render.py` → AUR `bellu-code-bin` | `AUR_SSH_KEY` |

Homebrew and the AUR download the CLI archives of the GitHub release and check `SHA256SUMS`. npm ships
the binaries in `@belluai/cli-<os>-<cpu>` packages that `@belluai/cli` lists as `optionalDependencies`;
npm installs only the one for the machine, with no install script.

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

## Test the npm packages locally

```sh
mkdir -p /tmp/arch && gh release download v0.0.56 --repo dhana0123/bellu-code --pattern 'bellu-0.0.56-linux-x64*' --dir /tmp/arch
python3 packaging/npm/build.py 0.0.56 /tmp/arch /tmp/npm --only linux-x64
# publish to a local registry (verdaccio) with packaging/npm/publish.sh, then:
npm install -g @belluai/cli && bellu version
```
