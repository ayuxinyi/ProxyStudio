package proxy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacGitIsolatedRoundTrip(t *testing.T) {
	if _, err := macExecutable("git"); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(t.TempDir(), "npmrc"))
	if err := os.WriteFile(path, []byte("[user]\n\tname = Keep Me\n[http]\n\tproxy = http://old:80\n\tproxy = http://old:81\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := MacCLIStore{}
	before, err := store.Read(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	if len(before["http.proxy"].Items) != 2 {
		t.Fatal("lost multivalue configuration")
	}
	s := NewMac(t.TempDir(), systemFixture(), store)
	r, err := s.Apply(context.Background(), []string{"git"}, true, config)
	if err != nil || !r.Results[0].Success {
		t.Fatal(r, err)
	}
	restored, err := s.Restore(context.Background(), r.Backup)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range restored.Results {
		if result.Scope == "git" && !result.Success {
			t.Fatal(result)
		}
	}
	after, err := store.Read(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range before {
		if !sameValue(value, after[key]) {
			t.Fatal("Git roundtrip mismatch", key)
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "Keep Me") {
		t.Fatal("unrelated Git setting changed")
	}
}

func TestMacNpmIsolatedRawUserScope(t *testing.T) {
	if _, _, _, err := macNpmPaths(); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "npmrc")
	t.Setenv("NPM_CONFIG_USERCONFIG", path)
	t.Setenv("NPM_CONFIG_PROXY", "http://environment:9999")
	if err := os.WriteFile(path, []byte("registry=https://registry.npmjs.org/\nproxy=http://${ORIGINAL_PROXY}:80\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := MacCLIStore{}
	before, err := store.Read(context.Background(), "npm")
	if err != nil {
		t.Fatal(err)
	}
	if before["proxy"].Items[0] != "http://${ORIGINAL_PROXY}:80" || before["https-proxy"].Exists {
		t.Fatal("did not read raw user config")
	}
	if err := store.Write(context.Background(), "npm", map[string]Value{"proxy": Text("http://localhost:8080"), "https-proxy": Text("http://localhost:8080")}); err != nil {
		t.Fatal(err)
	}
	after, err := store.Read(context.Background(), "npm")
	if err != nil || after["proxy"].Items[0] != "http://localhost:8080" {
		t.Fatal(after, err)
	}
	if err := store.Write(context.Background(), "npm", before); err != nil {
		t.Fatal(err)
	}
	after, err = store.Read(context.Background(), "npm")
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range before {
		if !sameValue(value, after[key]) {
			t.Fatal("npm roundtrip mismatch", key)
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "registry=https://registry.npmjs.org/") {
		t.Fatal("unrelated npm setting changed")
	}
}

func TestMacRestoreRejectsChangedConfigTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(t.TempDir(), "npmrc"))
	s := NewMac(t.TempDir(), systemFixture(), MacCLIStore{})
	r, err := s.Apply(context.Background(), []string{"git"}, true, config)
	if err != nil || !r.Results[0].Success {
		t.Fatal(r, err)
	}
	other := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", other)
	if _, err := s.Restore(context.Background(), r.Backup); err == nil {
		t.Fatal("restored into another user config")
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatal("created unintended config")
	}
}

func TestMacFirstWriteUndoThroughSymlinkedConfigPath(t *testing.T) {
	for _, dangling := range []bool{false, true} {
		t.Run(fmt.Sprint("dangling=", dangling), func(t *testing.T) {
			root := t.TempDir()
			realDir := filepath.Join(root, "real")
			if err := os.Mkdir(realDir, 0700); err != nil {
				t.Fatal(err)
			}
			linkDir := filepath.Join(root, "linked")
			if err := os.Symlink(realDir, linkDir); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(linkDir, "gitconfig")
			if dangling {
				if err := os.Symlink(filepath.Join(realDir, "new-target"), path); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("GIT_CONFIG_GLOBAL", path)
			t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(t.TempDir(), "npmrc"))
			system := systemFixture()
			s := NewMac(t.TempDir(), system, MacCLIStore{})
			r, err := s.Apply(context.Background(), []string{"git"}, true, config)
			if err != nil || !r.Results[0].Success {
				t.Fatal(r, err)
			}
			restored, err := s.Restore(context.Background(), r.Backup)
			if err != nil || len(restored.Results) != 1 || !restored.Results[0].Success {
				t.Fatal(restored, err)
			}
			if len(system.written) != 0 {
				t.Fatal("Git undo touched system proxy")
			}
		})
	}
}
