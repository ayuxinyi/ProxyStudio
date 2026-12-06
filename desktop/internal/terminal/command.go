// Package terminal generates commands without reading or changing the environment.
package terminal

import (
	"errors"
	"fmt"
	"strings"

	"proxystudio/internal/endpoint"
)

func TerminalCommand(shell, httpEndpoint, socksEndpoint string) (string, error) {
	if err := endpoint.ValidateEndpoint(httpEndpoint, false); err != nil {
		return "", fmt.Errorf("HTTP: %w", err)
	}
	if err := endpoint.ValidateEndpoint(socksEndpoint, true); err != nil {
		return "", fmt.Errorf("SOCKS: %w", err)
	}
	http, all := "http://"+httpEndpoint, "http://"+httpEndpoint
	if socksEndpoint != "" {
		all = "socks5://" + socksEndpoint
	}
	switch shell {
	case "posix":
		quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
		// Export both spellings: curl deliberately ignores uppercase HTTP_PROXY.
		// Only this shell and its children are affected. Preserve existing bypass rules.
		return "export HTTP_PROXY=" + quote(http) + " HTTPS_PROXY=" + quote(http) + " ALL_PROXY=" + quote(all) + "\n" +
			"export http_proxy=\"$HTTP_PROXY\" https_proxy=\"$HTTPS_PROXY\" all_proxy=\"$ALL_PROXY\"\n" +
			"export NO_PROXY=\"${NO_PROXY-${no_proxy-localhost,127.0.0.1,::1}}\"\nexport no_proxy=\"${no_proxy-$NO_PROXY}\"", nil
	case "powershell":
		quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		return "$env:HTTP_PROXY=" + quote(http) + "; $env:HTTPS_PROXY=" + quote(http) + "; $env:ALL_PROXY=" + quote(all) + "; if ($null -eq $env:NO_PROXY) { $env:NO_PROXY='localhost,127.0.0.1,::1' }", nil
	default:
		return "", errors.New("不支持的终端类型")
	}
}
