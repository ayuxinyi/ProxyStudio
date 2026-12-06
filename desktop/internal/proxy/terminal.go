package proxy

import (
	"errors"
	"strings"
)

func TerminalCommand(shell string, settings Settings) (string, error) {
	if err := validateSettings(settings); err != nil {
		return "", err
	}
	http, all := "http://"+settings.HTTP, "http://"+settings.HTTP
	if settings.SOCKS != "" {
		all = "socks5://" + settings.SOCKS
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
