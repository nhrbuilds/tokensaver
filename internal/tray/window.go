package tray

// OpenWindow is installed once at startup by the desktop executable. A
// standalone CLI has no window and must not run a program found on PATH.
var OpenWindow func(section string) error
