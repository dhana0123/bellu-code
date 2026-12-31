# Patched Bubble Tea v2.4.1

Unmodified copy of `charm.land/bubbletea/v2` v2.4.1 (MIT, see LICENSE), without its tests, used
through a `replace` directive in the root `go.mod`.

Changes, all for Windows, where the classic console of cmd.exe (conhost) drew the TUI broken:

1. `termios_windows.go`: the renderer does not use hard tabs or backspaces to move the cursor.
   Upstream turns both on unconditionally (with a TODO).
2. `input.go`, `signals_windows.go`, `visible_size_other.go`: the screen size is the visible
   console window, not the screen buffer. The console reports buffer size changes only, and the
   buffer can be wider than the window; drawing for the buffer width made the console scroll
   sideways. The window size is also polled every 250 ms, since a window resize that leaves the
   buffer alone sends no event.

To update: copy the new upstream version over this folder (no `_test.go` files), re-apply these
changes (search for "Bellu Code patch"), and update the version in the `replace` line.
