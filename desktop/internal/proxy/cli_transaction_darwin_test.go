package proxy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacGitCompareAndWriteHoldsLockAcrossCLIUpdates(t *testing.T) {
	git, err := macExecutable("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(path, []byte("[http]\n\tproxy = http://old:80\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("PROXY_TEST_GIT", git)
	t.Setenv("PROXY_TEST_CONFIG", path)
	marker := filepath.Join(root, "competing-write")
	t.Setenv("PROXY_TEST_MARKER", marker)
	wrapper := `#!/bin/sh
case " $* " in
  *" --unset-all "*)
    if [ ! -f "$PROXY_TEST_MARKER" ]; then
      "$PROXY_TEST_GIT" config --file "$PROXY_TEST_CONFIG" --replace-all http.proxy http://external:80 2>/dev/null
      printf '%s' "$?" > "$PROXY_TEST_MARKER"
    fi
    ;;
esac
exec "$PROXY_TEST_GIT" "$@"
`
	if err := os.WriteFile(filepath.Join(root, "git"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	store := macStore{tools: MacCLIStore{}}
	before, err := store.Read(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	err = store.CompareAndWrite(context.Background(), "git", before, map[string]Value{"http.proxy": Text("http://ours:80")})
	if err != nil {
		t.Fatal(err)
	}
	status, err := os.ReadFile(marker)
	if err != nil || string(status) == "0" {
		t.Fatalf("competing Git writer was not blocked throughout update: %q, %v", status, err)
	}
	after, err := store.Read(context.Background(), "git")
	if err != nil || !sameValue(after["http.proxy"], Text("http://ours:80")) {
		t.Fatal(after, err)
	}
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatal("transaction left a lock behind", err)
	}
}

func TestMacGitFailedUpdateLeavesOriginalFileIntact(t *testing.T) {
	git, err := macExecutable("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "gitconfig")
	original := "[user]\n\tname = Keep Me\n[http]\n\tproxy = http://old:80\n"
	if err := os.WriteFile(path, []byte(original), 0640); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	t.Setenv("PROXY_TEST_GIT", git)
	wrapper := "#!/bin/sh\ncase \" $* \" in *\" --add \"*) exit 7;; esac\nexec \"$PROXY_TEST_GIT\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(root, "git"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := (MacCLIStore{}).Write(context.Background(), "git", map[string]Value{"http.proxy": Text("http://new:80")}); err == nil {
		t.Fatal("CLI failure was ignored")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != original {
		t.Fatalf("failed update partially changed live config: %q, %v", data, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 2 {
		t.Fatal("failed transaction left temporary files", entries, err)
	}
}

func TestMacNpmRejectsExternalEditDuringStaging(t *testing.T) {
	node, _, _, err := macNpmPaths()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "npmrc")
	if err := os.WriteFile(path, []byte("proxy=http://old:80\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NPM_CONFIG_USERCONFIG", path)
	t.Setenv("PROXY_TEST_NODE", node)
	t.Setenv("PROXY_TEST_CONFIG", path)
	t.Setenv("PROXY_TEST_MARKER", filepath.Join(root, "competing-write"))
	wrapper := `#!/bin/sh
case " $* " in
  *" config set "*)
    if [ ! -f "$PROXY_TEST_MARKER" ]; then
      printf '%s\n' 'proxy=http://external:80' 'fund=false' > "$PROXY_TEST_CONFIG"
      : > "$PROXY_TEST_MARKER"
    fi
    ;;
esac
exec "$PROXY_TEST_NODE" "$@"
`
	if err := os.WriteFile(filepath.Join(root, "node"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	store := macStore{tools: MacCLIStore{}}
	before, err := store.Read(context.Background(), "npm")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndWrite(context.Background(), "npm", before, map[string]Value{"proxy": Text("http://ours:80")}); err == nil {
		t.Error("external npm edit was overwritten without a conflict")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "proxy=http://external:80\nfund=false\n" {
		t.Fatalf("external edit was lost: %q, %v", data, err)
	}
}

func TestMacCLIRefusesExistingLockAndStaleValues(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "gitconfig")
	initial := "[http]\n\tproxy = http://old:80\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	store := macStore{tools: MacCLIStore{}}
	before, err := store.Read(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".lock", []byte("another-writer"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndWrite(context.Background(), "git", before, map[string]Value{"http.proxy": Text("http://ours:80")}); err == nil {
		t.Fatal("existing writer lock ignored")
	}
	data, _ := os.ReadFile(path + ".lock")
	if string(data) != "another-writer" {
		t.Fatal("another writer's lock was modified")
	}
	if err := os.Remove(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	changed := strings.ReplaceAll(initial, "old:80", "external:80")
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndWrite(context.Background(), "git", before, map[string]Value{"http.proxy": Text("http://ours:80")}); err == nil {
		t.Fatal("stale baseline accepted")
	}
	data, _ = os.ReadFile(path)
	if string(data) != changed {
		t.Fatal("stale update modified configuration")
	}
}

func TestMacNpmRemovingFinalProxyCommitsEmptyConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "npmrc")
	t.Setenv("NPM_CONFIG_USERCONFIG", path)
	if err := os.WriteFile(path, []byte("proxy=http://old:80\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := MacCLIStore{}
	before, err := store.Read(context.Background(), "npm")
	if err != nil {
		t.Fatal(err)
	}
	// npm deletes its user file when its last setting is removed. The staged
	// file can therefore legitimately disappear during a successful update.
	if err := store.Write(context.Background(), "npm", map[string]Value{"proxy": {}, "https-proxy": {}}); err != nil {
		t.Fatal("could not disable the last configured npm proxy", err)
	}
	after, err := store.Read(context.Background(), "npm")
	if err != nil || after["proxy"].Exists || after["https-proxy"].Exists {
		t.Fatal("proxy settings were not removed", after, err)
	}
	if err := store.Write(context.Background(), "npm", before); err != nil {
		t.Fatal(err)
	}
	restored, err := store.Read(context.Background(), "npm")
	if err != nil || !sameValue(before["proxy"], restored["proxy"]) {
		t.Fatal("failed to restore proxy from empty npm configuration", restored, err)
	}
}
