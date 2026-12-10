// Package terminal is a toolkit for full-screen BBS interfaces on a caller's
// terminal: a Console that owns one connection's input and output, lightbar
// menus with mouse support and ANSI artwork hotspots, modal forms with text,
// secret and choice fields, dialogs, a cell Canvas with panels and themes, a
// line and message editor, and MCI/pipe-code rendering.
//
// A Console reads bytes from In and writes to Out. A BBS wires these to each
// caller's connection; a door game wires them to its own session, so a board
// and its doors show the same forms and dialogs.
package terminal
