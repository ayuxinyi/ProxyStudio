package terminal

import (
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func shellEnvironment(extra ...string) []string {
	var result []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "BASH_ENV", "ENV", "ZDOTDIR":
			continue
		}
		result = append(result, entry)
	}
	return append(result, extra...)
}

func TestPOSIXCommandExecutionPreservesBypass(t *testing.T) {
	command, err := TerminalCommand("posix", "[::1]:7897", "localhost:1080")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{"sh", "bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skip("shell unavailable", err)
			}
			for _, tc := range []struct {
				name         string
				env          []string
				upper, lower string
			}{
				{"absent", nil, "localhost,127.0.0.1,::1", "localhost,127.0.0.1,::1"},
				{"upper", []string{"NO_PROXY=.corp;$(false)"}, ".corp;$(false)", ".corp;$(false)"},
				{"lower", []string{"no_proxy=.lower"}, ".lower", ".lower"},
				{"distinct", []string{"NO_PROXY=.upper", "no_proxy=.lower"}, ".upper", ".lower"},
				{"upper-empty", []string{"NO_PROXY="}, "", ""},
				{"lower-empty", []string{"no_proxy="}, "", ""},
			} {
				t.Run(tc.name, func(t *testing.T) {
					args := []string{"-c", command + "\nprintf '%s\\0' \"$HTTP_PROXY\" \"$HTTPS_PROXY\" \"$ALL_PROXY\" \"$http_proxy\" \"$https_proxy\" \"$all_proxy\" \"$NO_PROXY\" \"$no_proxy\""}
					if shell == "zsh" {
						args = append([]string{"-f"}, args...)
					}
					cmd := exec.Command(path, args...)
					cmd.Env = shellEnvironment(tc.env...)
					out, err := cmd.Output()
					if err != nil {
						t.Fatal(err)
					}
					want := []string{"http://[::1]:7897", "http://[::1]:7897", "socks5://localhost:1080", "http://[::1]:7897", "http://[::1]:7897", "socks5://localhost:1080", tc.upper, tc.lower, ""}
					if got := strings.Split(string(out), "\x00"); !reflect.DeepEqual(got, want) {
						t.Fatalf("incorrect shell exports: %q, want %q", got, want)
					}
				})
			}
		})
	}
	if Mismatches.Load() != 0 {
		t.Fatal("shadow command mismatch")
	}
}

func TestPowerShellCommandExecutionPreservesBypass(t *testing.T) {
	path := os.Getenv("PROXYSTUDIO_TEST_PWSH")
	if path == "" {
		for _, name := range []string{"pwsh", "powershell.exe"} {
			if found, err := exec.LookPath(name); err == nil {
				path = found
				break
			}
		}
	}
	if path == "" {
		t.Skip("PowerShell unavailable; set PROXYSTUDIO_TEST_PWSH for runtime acceptance")
	}
	command, err := TerminalCommand("powershell", "localhost:7897", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		env    []string
		bypass string
	}{
		{"absent", nil, "localhost,127.0.0.1,::1"},
		{"present", []string{"NO_PROXY=.corp;$(false)"}, ".corp;$(false)"},
		{"empty", []string{"NO_PROXY="}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(path, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", command+"; [ordered]@{ HTTP_PROXY=$env:HTTP_PROXY; HTTPS_PROXY=$env:HTTPS_PROXY; ALL_PROXY=$env:ALL_PROXY; NO_PROXY=$env:NO_PROXY } | ConvertTo-Json -Compress")
			cmd.Env = shellEnvironment(tc.env...)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var values map[string]string
			if err := json.Unmarshal(out, &values); err != nil {
				t.Fatal(err)
			}
			if values["HTTP_PROXY"] != "http://localhost:7897" || values["HTTPS_PROXY"] != values["HTTP_PROXY"] || values["ALL_PROXY"] != values["HTTP_PROXY"] || values["NO_PROXY"] != tc.bypass {
				t.Fatalf("incorrect PowerShell exports: %+v", values)
			}
		})
	}
	if Mismatches.Load() != 0 {
		t.Fatal("shadow command mismatch")
	}
}
