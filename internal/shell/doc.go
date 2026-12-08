// Package shell is icore's interactive session: what `icore` opens in a terminal.
//
// One continuous session instead of one command at a time. You type into a prompt
// that stays put; "/" opens every command in a menu you filter as you type, Tab
// completes command words, flags, their values and real ids (runs, connectors,
// entities), "@" mentions an id anywhere, and ↑ / Ctrl-R bring back earlier commands.
// Pinned context (/use run <id>) fills --run and friends in for you, a status line
// shows where you are, and /watch tells you when a run finishes while you work on.
//
// How a command runs: the session hands the terminal to a child process of the same
// icore binary with the command's arguments, then takes it back. So a command in the
// session behaves exactly as it does on its own (tables, colours, confirmations,
// streaming, Ctrl-C) and no state leaks from one command into the next. The session
// itself survives Ctrl-C while a command runs; Ctrl-C twice or Ctrl-D at an empty
// prompt leaves.
//
// The session talks to the rest of icore through Host (internal/cli implements it):
// the command catalog, the header, local sign-in state and id suggestions.
//
// Files:
//
//	catalog.go  commands, flags and the values they take
//	line.go     splitting a line, the token under the cursor, building argv
//	complete.go what the menu offers for the text before the cursor
//	history.go  the history file (owner-only; lines with secrets are never stored)
//	model.go    the Bubble Tea model: keys, menu, running commands
//	view.go     drawing the prompt, menu, status line and shortcuts
//	run.go      Run: the program, signals and the child process
package shell
