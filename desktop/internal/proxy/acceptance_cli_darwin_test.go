package proxy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// These acceptance checks execute installed tools against a loopback proxy. The
// .invalid destinations cannot succeed via ordinary DNS or reach public services.
// Every persistent config, command cwd and npm cache stays inside t.TempDir().
type acceptanceProxy struct {
	server *httptest.Server
	mu     sync.Mutex
	hits   map[string]int
	bad    []string
}

const acceptanceRef = "1111111111111111111111111111111111111111"

func newAcceptanceProxy(t *testing.T) *acceptanceProxy {
	t.Helper()
	p := &acceptanceProxy{hits: map[string]int{}}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if !r.URL.IsAbs() || r.Method != http.MethodGet || r.URL.Scheme != "http" {
			p.bad = append(p.bad, "request was not an absolute HTTP proxy GET")
			http.Error(w, "unexpected proxy request", http.StatusBadRequest)
			return
		}
		p.hits[r.URL.Hostname()]++
		switch r.URL.Hostname() {
		case "git.acceptance.invalid":
			w.Header().Set("Content-Type", "text/plain")
			switch r.URL.Path {
			case "/repo/info/refs":
				fmt.Fprint(w, acceptanceRef+"\trefs/heads/main\n")
			case "/repo/HEAD":
				fmt.Fprint(w, "ref: refs/heads/main\n")
			default:
				p.bad = append(p.bad, "unexpected Git discovery path")
				http.NotFound(w, r)
			}
		case "npm.acceptance.invalid":
			if r.URL.Path != "/-/ping" {
				p.bad = append(p.bad, "unexpected npm endpoint")
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		case "terminal.acceptance.invalid":
			if r.URL.Path != "/probe" {
				p.bad = append(p.bad, "unexpected terminal endpoint")
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, "proxystudio-terminal-acceptance")
		default:
			p.bad = append(p.bad, "unexpected destination")
			http.Error(w, "destination refused", http.StatusBadGateway)
		}
	}))
	t.Cleanup(p.server.Close)
	return p
}

func (p *acceptanceProxy) count(host string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hits[host]
}

func (p *acceptanceProxy) check(t *testing.T) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.bad) != 0 {
		t.Fatal("proxy saw invalid requests:", p.bad)
	}
}

func acceptanceEnvironment(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy", "NPM_CONFIG_PROXY", "npm_config_proxy", "NPM_CONFIG_HTTPS_PROXY", "npm_config_https_proxy"} {
		t.Setenv(key, "")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,.corp.test")
	t.Setenv("no_proxy", "localhost,127.0.0.1,.corp.test")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(root, "npmrc"))
	t.Setenv("NPM_CONFIG_GLOBALCONFIG", filepath.Join(root, "global-npmrc"))
	t.Setenv("NPM_CONFIG_CACHE", filepath.Join(root, "npm-cache"))
	t.Setenv("NPM_CONFIG_FETCH_RETRIES", "0")
	t.Setenv("NPM_CONFIG_FETCH_TIMEOUT", "2000")
	t.Setenv("NPM_CONFIG_UPDATE_NOTIFIER", "false")
	for filename, contents := range map[string]string{
		"gitconfig":    "[user]\n\tname = Acceptance Keep\n",
		"npmrc":        "fund=false\nregistry=http://npm.acceptance.invalid/\n",
		"global-npmrc": "",
	} {
		if err := os.WriteFile(filepath.Join(root, filename), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func acceptanceCommand(t *testing.T, dir, executable string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("acceptance command timed out: %s", filepath.Base(executable))
	}
	return string(out), err
}

func acceptanceReport(t *testing.T, report Report, err error, scope string) {
	t.Helper()
	if err != nil || len(report.Results) != 1 || report.Results[0].Scope != scope || !report.Results[0].Success || report.Backup == "" {
		t.Fatalf("unexpected %s report: %+v, %v", scope, report, err)
	}
}

func acceptanceSnapshot(t *testing.T, service *Service, backup, scope string) {
	t.Helper()
	var snapshot Snapshot
	if err := readJSON(filepath.Join(service.root, "backups", backup), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Scopes) != 1 || snapshot.Scopes[0].ID != scope || snapshot.Scopes[0].Target == "" || snapshot.NetworkService != "" {
		t.Fatal("backup did not bind precisely to the changed user config scope")
	}
}

func TestAcceptanceCLIGitActualRequestAndRestore(t *testing.T) {
	git, err := macExecutable("git")
	if err != nil {
		t.Fatal(err)
	}
	root := acceptanceEnvironment(t)
	p := newAcceptanceProxy(t)
	system := systemFixture()
	service := NewMac(filepath.Join(root, "studio"), system, MacCLIStore{})
	settings := Settings{HTTP: strings.TrimPrefix(p.server.URL, "http://")}
	request := func() (string, error) {
		return acceptanceCommand(t, root, git, "ls-remote", "http://git.acceptance.invalid/repo")
	}
	if _, err := request(); err == nil {
		t.Fatal("Git reached .invalid destination before enabling proxy")
	}
	report, err := service.Apply(context.Background(), []string{"git"}, true, settings)
	acceptanceReport(t, report, err, "git")
	acceptanceSnapshot(t, service, report.Backup, "git")
	out, err := request()
	if err != nil || !strings.Contains(out, acceptanceRef+"\trefs/heads/main") || p.count("git.acceptance.invalid") < 1 {
		t.Fatalf("Git proxy discovery failed: %q, %v", out, err)
	}
	t.Logf("git ls-remote returned expected ref through loopback proxy (%d requests)", p.count("git.acceptance.invalid"))
	onCount := p.count("git.acceptance.invalid")
	disabled, err := service.Apply(context.Background(), []string{"git"}, false, settings)
	acceptanceReport(t, disabled, err, "git")
	if _, err := request(); err == nil || p.count("git.acceptance.invalid") != onCount {
		t.Fatal("Git request still used proxy after disabling")
	}
	restored, err := service.Restore(context.Background(), disabled.Backup)
	acceptanceReport(t, restored, err, "git")
	if out, err := request(); err != nil || !strings.Contains(out, acceptanceRef) || p.count("git.acceptance.invalid") <= onCount {
		t.Fatalf("Git undo did not restore working proxy: %q, %v", out, err)
	}
	restored, err = service.Restore(context.Background(), report.Backup)
	acceptanceReport(t, restored, err, "git")
	restoredCount := p.count("git.acceptance.invalid")
	if _, err := request(); err == nil || p.count("git.acceptance.invalid") != restoredCount {
		t.Fatal("Git restore did not return to no-proxy state")
	}
	data, err := os.ReadFile(filepath.Join(root, "gitconfig"))
	if err != nil || !strings.Contains(string(data), "Acceptance Keep") || strings.Contains(string(data), "proxy =") || len(system.written) != 0 {
		t.Fatal("Git restore changed unrelated state", err)
	}
	p.check(t)
}

func TestAcceptanceCLINpmActualRequestAndRestore(t *testing.T) {
	node, cli, _, err := macNpmPaths()
	if err != nil {
		t.Fatal(err)
	}
	root := acceptanceEnvironment(t)
	p := newAcceptanceProxy(t)
	system := systemFixture()
	service := NewMac(filepath.Join(root, "studio"), system, MacCLIStore{})
	settings := Settings{HTTP: strings.TrimPrefix(p.server.URL, "http://")}
	request := func() (string, error) {
		return acceptanceCommand(t, root, node, cli, "ping", "--registry=http://npm.acceptance.invalid/", "--json", "--fetch-retries=0", "--fetch-timeout=2000", "--update-notifier=false")
	}
	if _, err := request(); err == nil {
		t.Fatal("npm reached .invalid destination before enabling proxy")
	}
	report, err := service.Apply(context.Background(), []string{"npm"}, true, settings)
	acceptanceReport(t, report, err, "npm")
	acceptanceSnapshot(t, service, report.Backup, "npm")
	if out, err := request(); err != nil || !strings.Contains(out, "time") || p.count("npm.acceptance.invalid") != 1 {
		t.Fatalf("npm ping did not traverse configured proxy: %q, %v", out, err)
	}
	t.Log("npm ping succeeded through loopback proxy at /-/ping")
	disabled, err := service.Apply(context.Background(), []string{"npm"}, false, settings)
	acceptanceReport(t, disabled, err, "npm")
	if _, err := request(); err == nil || p.count("npm.acceptance.invalid") != 1 {
		t.Fatal("npm request still used proxy after disabling")
	}
	restored, err := service.Restore(context.Background(), disabled.Backup)
	acceptanceReport(t, restored, err, "npm")
	if out, err := request(); err != nil || p.count("npm.acceptance.invalid") != 2 {
		t.Fatalf("npm undo did not restore working proxy: %q, %v", out, err)
	}
	restored, err = service.Restore(context.Background(), report.Backup)
	acceptanceReport(t, restored, err, "npm")
	if _, err := request(); err == nil || p.count("npm.acceptance.invalid") != 2 {
		t.Fatal("npm restore did not return to no-proxy state")
	}
	data, err := os.ReadFile(filepath.Join(root, "npmrc"))
	if err != nil || !strings.Contains(string(data), "fund=false") || !strings.Contains(string(data), "registry=http://npm.acceptance.invalid/") || strings.Contains(string(data), "proxy=") || len(system.written) != 0 {
		t.Fatal("npm restore changed unrelated state", err)
	}
	p.check(t)
}

func TestAcceptanceCLITerminalActualCurlAndBypass(t *testing.T) {
	root := acceptanceEnvironment(t)
	p := newAcceptanceProxy(t)
	command, err := TerminalCommand("posix", Settings{HTTP: strings.TrimPrefix(p.server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			before := p.count("terminal.acceptance.invalid")
			curl := "/usr/bin/curl --silent --show-error --fail --connect-timeout 2 --max-time 3 http://terminal.acceptance.invalid/probe"
			if _, err := acceptanceCommand(t, root, shell, "-c", curl); err == nil {
				t.Fatal("curl reached .invalid destination before exports")
			}
			checkBypass := `test "$NO_PROXY" = 'localhost,127.0.0.1,.corp.test' && test "$no_proxy" = "$NO_PROXY"`
			out, err := acceptanceCommand(t, root, shell, "-c", command+"\n"+checkBypass+" && "+curl)
			if err != nil || out != "proxystudio-terminal-acceptance" || p.count("terminal.acceptance.invalid") != before+1 {
				t.Fatalf("terminal command failed to proxy curl or preserve bypass: %q, %v", out, err)
			}
			// Explicit bypass must win over the exported proxy for this host.
			out, err = acceptanceCommand(t, root, shell, "-c", command+"\nexport NO_PROXY=terminal.acceptance.invalid no_proxy=terminal.acceptance.invalid\n"+curl)
			if err == nil || p.count("terminal.acceptance.invalid") != before+1 {
				t.Fatalf("NO_PROXY bypass did not prevent loopback proxy use: %q, %v", out, err)
			}
			t.Log("real curl used generated exports; NO_PROXY remained effective")
		})
	}
	p.check(t)
}
