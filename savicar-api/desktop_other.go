//go:build !windows

package main

// runDesktopShell has no tray icon or browser launcher outside Windows: the
// server runs headless (e.g. as a systemd service), so just keep main alive.
func runDesktopShell() {
	select {}
}
