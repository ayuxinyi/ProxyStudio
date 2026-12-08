package terminal

import (
	"strings"
	"testing"
)

func TestTerminalCommandContract(t *testing.T) {
	for _, shell := range []string{"posix", "powershell"} {
		for _, socks := range []string{"", "[::1]:1080"} {
			command, err := TerminalCommand(shell, "proxy.example:80", socks)
			if err != nil {
				t.Fatal(err)
			}
			all := "http://proxy.example:80"
			if socks != "" {
				all = "socks5://" + socks
			}
			if !strings.Contains(command, "HTTP_PROXY='http://proxy.example:80'") || !strings.Contains(command, "ALL_PROXY='"+all+"'") {
				t.Fatal("incorrect proxy protocol or endpoint", command)
			}
		}
	}
}

func TestTerminalCommandErrorOrder(t *testing.T) {
	for _, tc := range []struct{ shell, http, socks, message string }{
		{"unknown", "bad", "also-bad", "HTTP: 地址应为 host:port，IPv6 使用 [::1]:端口"},
		{"unknown", "localhost:80", "bad", "SOCKS: 地址应为 host:port，IPv6 使用 [::1]:端口"},
		{"unknown", "localhost:80", "", "不支持的终端类型"},
		{"POSIX", "localhost:80", "", "不支持的终端类型"},
		{"posix", "host:80;touch /tmp/unwanted", "", "HTTP: 端口必须在 1–65535 之间"},
	} {
		command, err := TerminalCommand(tc.shell, tc.http, tc.socks)
		if err == nil || err.Error() != tc.message || command != "" {
			t.Fatalf("unexpected error contract for %+v: %q, %v", tc, command, err)
		}
	}
}
