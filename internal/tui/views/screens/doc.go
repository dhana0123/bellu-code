// Package screens holds the full-terminal screens and the dialogs of task
// 22.9 (Requirements 21.108 to 21.119): the Startup_Splash, the Error_Screen,
// the Diagnostics_Screen, the Update dialog and the theme mode lock dialog.
// Every element uses Bellu_Theme tokens, except the Error_Screen, which draws
// with a fixed palette because the theme state may be the cause of the crash.
// The package builds lines and state machines only; the app root owns the
// timers, the child process and the clipboard.
package screens
