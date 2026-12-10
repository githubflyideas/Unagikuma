package main

// Desktop (double-click) mode, Windows only in practice: the released
// Windows binary is built for the GUI subsystem, so double-clicking it
// opens no black console window. Started from a terminal it behaves as
// the CLI always has; started with no console at all (Explorer) the
// server runs behind a system-tray icon instead.
//
// desktopMode is true while running that way: logs go to a file in the
// data directory (there is no console to read), and fatal errors are
// shown in a message box.
var desktopMode bool

// onServerReady, when set, is called with the web UI address once the
// server is listening. The tray uses it to open the browser and to
// label its menu.
var onServerReady func(url string)

// decideDesktop says whether this start is a double-click desktop
// start: the server command, with no usable standard output and no
// parent console to attach to. Anything else is the CLI: a terminal
// (console attached), a pipe or file (output redirected), a service
// (handled before this is asked), or any other command.
func decideDesktop(cmd string, hasStdout, parentConsole bool) bool {
	return cmd == "server" && !hasStdout && !parentConsole
}
