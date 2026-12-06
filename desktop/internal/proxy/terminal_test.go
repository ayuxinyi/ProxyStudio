package proxy

import (
	"os/exec"
	"strings"
	"testing"
)

func TestTerminalCommandRejectsInjection(t *testing.T) {
	for _, endpoint := range []string{"host:80;touch /tmp/unwanted", "host'$(id):80", "http://host:80", "host:80\ntrue"} {
		for _, shell := range []string{"posix", "powershell"} {
			if _, err := TerminalCommand(shell, Settings{HTTP: endpoint}); err == nil {
				t.Fatal("accepted", endpoint)
			}
		}
	}
}

func TestPOSIXCommandPreservesBypassAndExportsBothCases(t *testing.T) {
	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("POSIX shell not available")
	}
	command, err := TerminalCommand("posix", Settings{HTTP: "[::1]:7897", SOCKS: "127.0.0.1:7898"})
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		for _, bypass := range []string{".corp,127.0.0.1;$(false)", ""} {
			cmd := exec.Command(shell, "-c", command+"\n/usr/bin/env")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "NO_PROXY=" + bypass}
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			values := map[string]string{}
			for _, entry := range strings.Split(string(out), "\n") {
				if k, v, ok := strings.Cut(entry, "="); ok {
					values[k] = v
				}
			}
			if values["NO_PROXY"] != bypass || values["no_proxy"] != bypass || values["http_proxy"] != "http://[::1]:7897" || values["ALL_PROXY"] != "socks5://127.0.0.1:7898" {
				t.Fatal("incorrect terminal exports")
			}
		}
	}
}
