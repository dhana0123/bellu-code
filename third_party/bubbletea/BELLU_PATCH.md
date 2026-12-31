# Patched Bubble Tea v2.4.1

Unmodified copy of `charm.land/bubbletea/v2` v2.4.1 (MIT, see LICENSE), without its tests, used
through a `replace` directive in the root `go.mod`.

The only change is `termios_windows.go`: on Windows the renderer does not use hard tabs or
backspaces to move the cursor. Upstream turns both on unconditionally (with a TODO), and in the
classic Windows console (cmd.exe / conhost) text was then drawn in the wrong columns.

To update: copy the new upstream version over this folder (no `_test.go` files), re-apply the change
to `termios_windows.go`, and update the version in the `replace` line.
