#!/usr/bin/env python3
"""Writes the Homebrew formula and the AUR package of a Bellu Code release.

    python3 packaging/render.py <version> <SHA256SUMS> <out-dir>

Writes <out-dir>/homebrew/Formula/bellu.rb and <out-dir>/aur/{PKGBUILD,.SRCINFO}. Both download the
CLI archives of the GitHub release and check them against the checksums in SHA256SUMS.
"""
import os
import sys

REPO = "https://github.com/dhana0123/bellu-code"
DESC = "AI coding agent with security intelligence, in your terminal"


def sums(path):
    out = {}
    for line in open(path, encoding="utf-8"):
        parts = line.split()
        if len(parts) == 2:
            out[parts[1].lstrip("*")] = parts[0]
    return out


def main():
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    version, sums_path, out = sys.argv[1:]
    s = sums(sums_path)

    def entry(target):
        name = f"bellu-{version}-{target}.tar.gz"
        if name not in s:
            sys.exit(f"render: {name} is not in {sums_path}")
        return f"{REPO}/releases/download/v{version}/{name}", s[name]

    mac_arm, mac_x64 = entry("darwin-arm64"), entry("darwin-x64")
    lin_arm, lin_x64 = entry("linux-arm64"), entry("linux-x64")

    formula = f'''class Bellu < Formula
  desc "{DESC}"
  homepage "https://code.belluai.com"
  version "{version}"
  license "MIT"

  on_macos do
    on_arm do
      url "{mac_arm[0]}"
      sha256 "{mac_arm[1]}"
    end
    on_intel do
      url "{mac_x64[0]}"
      sha256 "{mac_x64[1]}"
    end
  end

  on_linux do
    on_arm do
      url "{lin_arm[0]}"
      sha256 "{lin_arm[1]}"
    end
    on_intel do
      url "{lin_x64[0]}"
      sha256 "{lin_x64[1]}"
    end
  end

  def install
    bin.install "bellu", "bellu-scan"
  end

  test do
    assert_match "Usage: bellu", shell_output("#{{bin}}/bellu help")
  end
end
'''
    # AUR versions cannot contain '-'; a prerelease 1.2.3-beta.1 becomes 1.2.3_beta.1.
    pkgver = version.replace("-", "_")
    pkgbuild = f'''# Maintainer: Bellu AI <support@belluai.com>
pkgname=bellu-code-bin
pkgver={pkgver}
pkgrel=1
pkgdesc="{DESC}"
arch=('x86_64' 'aarch64')
url="https://code.belluai.com"
license=('MIT')
provides=('bellu')
conflicts=('bellu')
options=('!strip' '!debug')
source_x86_64=("bellu-{version}-linux-x64.tar.gz::{lin_x64[0]}")
source_aarch64=("bellu-{version}-linux-arm64.tar.gz::{lin_arm[0]}")
sha256sums_x86_64=('{lin_x64[1]}')
sha256sums_aarch64=('{lin_arm[1]}')

package() {{
  install -Dm755 bellu "$pkgdir/usr/bin/bellu"
  install -Dm755 bellu-scan "$pkgdir/usr/bin/bellu-scan"
}}
'''
    srcinfo = f'''pkgbase = bellu-code-bin
\tpkgdesc = {DESC}
\tpkgver = {pkgver}
\tpkgrel = 1
\turl = https://code.belluai.com
\tarch = x86_64
\tarch = aarch64
\tlicense = MIT
\tprovides = bellu
\tconflicts = bellu
\toptions = !strip
\toptions = !debug
\tsource_x86_64 = bellu-{version}-linux-x64.tar.gz::{lin_x64[0]}
\tsha256sums_x86_64 = {lin_x64[1]}
\tsource_aarch64 = bellu-{version}-linux-arm64.tar.gz::{lin_arm[0]}
\tsha256sums_aarch64 = {lin_arm[1]}

pkgname = bellu-code-bin
'''
    for rel, text in (("homebrew/Formula/bellu.rb", formula), ("aur/PKGBUILD", pkgbuild), ("aur/.SRCINFO", srcinfo)):
        p = os.path.join(out, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w", encoding="utf-8") as f:
            f.write(text)
        print(f"wrote {p}")


if __name__ == "__main__":
    main()
