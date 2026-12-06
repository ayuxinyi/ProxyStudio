package proxy

import "proxystudio/internal/terminal"

func TerminalCommand(shell string, settings Settings) (string, error) {
	return terminal.TerminalCommand(shell, settings.HTTP, settings.SOCKS)
}
