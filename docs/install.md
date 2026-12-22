# Installing Bellu Code

Download the desktop app from the [latest release](https://github.com/dhana0123/bellu-code/releases/latest).

| System | File |
| --- | --- |
| Windows (64-bit) | `bellu-code-windows-x64.exe` |
| macOS, Apple silicon (M1 and later) | `bellu-code-mac-arm64.dmg` |
| macOS, Intel | `bellu-code-mac-x64.dmg` |
| Linux x64 | `bellu-code-linux-x64.AppImage` or `bellu-code-linux-x64.deb` |
| Linux ARM64 | `bellu-code-linux-arm64.AppImage` or `bellu-code-linux-arm64.deb` |

`SHA256SUMS-desktop` in the same release lists the checksum of every installer.

## Why your system warns you

Bellu Code is open source, and the installers are not yet signed with a paid code-signing certificate. Windows and
macOS warn about any unsigned app the first time it runs. The warning appears once; you do not need to repeat these
steps for updates. You can check a download against `SHA256SUMS-desktop`, or build the app yourself from this
repository (see [build.md](build.md)).

### Windows

1. Run `bellu-code-windows-x64.exe`.
2. If you see "Windows protected your PC", click **More info**, then **Run anyway**.

### macOS

1. Open the `.dmg` and drag **Bellu Code** into **Applications**.
2. In Applications, right-click (or Control-click) **Bellu Code** and choose **Open**, then **Open** again.

If macOS says the app "is damaged and can't be opened", remove the download quarantine flag and open it again:

```bash
xattr -dr com.apple.quarantine "/Applications/Bellu Code.app"
```

On macOS 15 and later, if there is no **Open** button: try to open the app once, then go to **System Settings >
Privacy & Security**, scroll down and click **Open Anyway**.

### Linux

AppImage:

```bash
chmod +x bellu-code-linux-x64.AppImage
./bellu-code-linux-x64.AppImage
```

Debian or Ubuntu:

```bash
sudo apt install ./bellu-code-linux-x64.deb
```

## Updates

The app checks for a new version when it starts and every six hours. **Settings > General > Updates** checks now.

| System | What happens |
| --- | --- |
| Windows, Linux AppImage | The update downloads in the background. Click **Restart to update**. |
| Linux `.deb` | Same, but the system asks for your password to install it. |
| macOS | A banner says a new version is available. Click **Download**, then replace the app in Applications as in the first install. Automatic installs on macOS need a signed app, which comes later. |

Command line: `bellu update check` shows whether a newer version exists, and `bellu update install` installs it.
