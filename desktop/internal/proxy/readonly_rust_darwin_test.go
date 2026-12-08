package proxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type readOnlyRequest struct {
	Op     string `json:"op"`
	Scope  string `json:"scope"`
	Target string `json:"target,omitempty"`
}

type readOnlyResponse struct {
	Value any    `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

func isolatedReadOnlyEnvironment(t *testing.T) string {
	t.Helper()
	if os.Getenv("PROXYSTUDIO_RUST_READONLY") == "" {
		t.Skip("set PROXYSTUDIO_RUST_READONLY to the Rust calibration executable")
	}
	root := t.TempDir()
	configs := filepath.Join(root, "configs")
	for _, dir := range []string{configs, filepath.Join(configs, "home"), filepath.Join(configs, "xdg")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// npm may write diagnostic logs even for a failed get. Keep all such files
	// in scratch space, separate from the configuration tree checked below.
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "NPM_CONFIG_") {
			t.Setenv(key, "")
		}
	}
	for key, value := range map[string]string{
		"HOME": filepath.Join(configs, "home"), "XDG_CONFIG_HOME": filepath.Join(configs, "xdg"),
		"GIT_CONFIG_GLOBAL": filepath.Join(configs, "gitconfig"), "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_PARAMETERS": "",
		"NPM_CONFIG_USERCONFIG": filepath.Join(configs, "npmrc"), "NPM_CONFIG_GLOBALCONFIG": filepath.Join(configs, "npm-global"),
		"NPM_CONFIG_CACHE": filepath.Join(root, "cache"), "NPM_CONFIG_LOGS_MAX": "0", "NPM_CONFIG_UPDATE_NOTIFIER": "false",
		"NPM_CONFIG_PROXY": "http://ignored-environment:9999", "NODE_OPTIONS": "", "NODE_PATH": "",
	} {
		t.Setenv(key, value)
	}
	t.Chdir(root)
	return configs
}

func writeReadOnlyFixture(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
}

func configTree(t *testing.T, root string) map[string]string {
	t.Helper()
	state := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		value := fmt.Sprint(info.Mode())
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += target
		} else if !entry.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf(":%x", sha256.Sum256(data))
		}
		state[path] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func compareReadOnly(t *testing.T, configs string, requests ...readOnlyRequest) {
	t.Helper()
	before := configTree(t, configs)
	var input bytes.Buffer
	var expected []readOnlyResponse
	for _, request := range requests {
		if err := json.NewEncoder(&input).Encode(request); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if request.Target != "" {
			ctx = withConfigTarget(ctx, request.Scope, request.Target)
		}
		var value any
		var err error
		if request.Op == "target" {
			value, err = (MacCLIStore{}).Target(ctx, request.Scope)
		} else {
			value, err = (MacCLIStore{}).Read(ctx, request.Scope)
		}
		response := readOnlyResponse{Value: value}
		if err != nil {
			response = readOnlyResponse{Error: err.Error()}
		}
		// Use the existing serialized Go contract, including nil slices and the
		// per-byte replacement encoding/json applies to invalid config UTF-8.
		encoded, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		var normalized readOnlyResponse
		if err := json.Unmarshal(encoded, &normalized); err != nil {
			t.Fatal(err)
		}
		expected = append(expected, normalized)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("PROXYSTUDIO_RUST_READONLY"))
	cmd.Stdin = &input
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil {
		t.Fatal("Rust read-only harness failed", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for index, want := range expected {
		var got readOnlyResponse
		if err := decoder.Decode(&got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("request %d (%s/%s): Rust %#v differs from Go %#v", index, requests[index].Op, requests[index].Scope, got, want)
		}
		if strings.Contains(got.Error, "SYNTHETIC_SECRET") {
			t.Fatal("tool error exposed configuration content")
		}
	}
	if decoder.More() {
		t.Fatal("unexpected extra Rust response")
	}
	if after := configTree(t, configs); !reflect.DeepEqual(after, before) {
		t.Fatal("read-only operation changed configuration contents, permissions, links or directory entries")
	}
	t.Logf("matched %d Go/Rust read-only calls; configuration tree unchanged", len(requests))
}

func TestRustReadOnlyRealGit(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		missing       bool
	}{
		{"missing", "", true}, {"empty-file", "", false}, {"empty-value", "[http]\nproxy =\n", false},
		{"boolean-key", "[http]\nproxy\n", false}, {"multiple-newline", "[http]\nproxy = \"first\\nline\"\nproxy = second\n[https]\nproxy = third\n", false},
		{"include-disabled", "[include]\npath = included\n[http]\nproxy = local\n", false},
		{"case-and-url-scope", "[HTTP]\nPrOxY = global\n[http \"https://example.invalid\"]\nproxy = only-this-url\n", false},
		{"malformed-redacted", "[SYNTHETIC_SECRET\n", false}, {"unicode", "[http]\nproxy = \"中文;$(false)\"\n", false},
		{"invalid-utf8", "[http]\nproxy = x\xf0\x9f\n", false}, {"large-value", "[http]\nproxy = " + strings.Repeat("x", 70000) + "\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configs := isolatedReadOnlyEnvironment(t)
			if !tc.missing {
				writeReadOnlyFixture(t, os.Getenv("GIT_CONFIG_GLOBAL"), []byte(tc.content))
			}
			writeReadOnlyFixture(t, filepath.Join(configs, "included"), []byte("[https]\nproxy = must-not-be-included\n"))
			compareReadOnly(t, configs, readOnlyRequest{Op: "target", Scope: "git"}, readOnlyRequest{Op: "read", Scope: "git"})
		})
	}
}

func TestRustReadOnlyRealNpm(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		missing       bool
	}{
		{"missing", "", true}, {"empty-file", "", false}, {"raw-interpolation", "proxy=http://${DO_NOT_EXPAND}:80\nhttps-proxy=\"\"\nregistry=https://example.invalid/\n", false},
		{"quoted-comments", "proxy=\"value;#literal\"\nhttps-proxy=http://localhost:443 # comment\n", false},
		{"duplicates", "proxy=first\nproxy=last\n", false}, {"case-sensitive", "PROXY=ignored\n", false},
		{"boolean-rejected", "proxy=true\n", false}, {"array-rejected", "proxy[]=one\nproxy[]=two\n", false},
		{"null", "proxy=null\n", false}, {"nested-key", "[proxy]\nurl=unsupported\n", false},
		{"unicode", "proxy=中文;$(false)\nhttps-proxy=http://[::1]:80\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configs := isolatedReadOnlyEnvironment(t)
			if _, _, _, err := macNpmPaths(); err != nil {
				t.Fatal("opted-in Rust acceptance requires a standard npm installation", err)
			}
			if !tc.missing {
				writeReadOnlyFixture(t, os.Getenv("NPM_CONFIG_USERCONFIG"), []byte(tc.content))
			}
			compareReadOnly(t, configs, readOnlyRequest{Op: "target", Scope: "npm"}, readOnlyRequest{Op: "read", Scope: "npm"})
		})
	}
}

func TestRustReadOnlyTargetResolution(t *testing.T) {
	for _, name := range []string{"home-missing", "xdg-existing", "home-precedence", "relative-override", "missing-symlink-parent", "dangling-file", "link-loop", "npm-symlink", "not-a-directory", "missing-home"} {
		t.Run(name, func(t *testing.T) {
			configs := isolatedReadOnlyEnvironment(t)
			scope := "git"
			t.Setenv("GIT_CONFIG_GLOBAL", "")
			home := os.Getenv("HOME")
			switch name {
			case "not-a-directory":
				path := filepath.Join(configs, "plain-file")
				writeReadOnlyFixture(t, path, []byte("keep"))
				t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(path, "config"))
			case "missing-home":
				t.Setenv("HOME", "")
			case "xdg-existing", "home-precedence":
				writeReadOnlyFixture(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "git/config"), []byte("[http]\nproxy=xdg\n"))
				if name == "home-precedence" {
					writeReadOnlyFixture(t, filepath.Join(home, ".gitconfig"), []byte("[http]\nproxy=home\n"))
				}
			case "relative-override":
				t.Setenv("GIT_CONFIG_GLOBAL", "configs/../configs/path with 空格/gitconfig")
			case "missing-symlink-parent", "npm-symlink":
				if err := os.Symlink(home, filepath.Join(configs, "linked")); err != nil {
					t.Fatal(err)
				}
				if name == "npm-symlink" {
					scope = "npm"
					t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(configs, "linked/new/npmrc"))
				} else {
					t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(configs, "linked/new/gitconfig"))
				}
			case "dangling-file":
				if err := os.Symlink("not-created", filepath.Join(home, ".gitconfig")); err != nil {
					t.Fatal(err)
				}
			case "link-loop":
				if err := os.Symlink(".gitconfig", filepath.Join(home, ".gitconfig")); err != nil {
					t.Fatal(err)
				}
			}
			compareReadOnly(t, configs, readOnlyRequest{Op: "target", Scope: scope}, readOnlyRequest{Op: "read", Scope: scope})
		})
	}
}

func TestRustReadOnlyOverridesAndErrors(t *testing.T) {
	configs := isolatedReadOnlyEnvironment(t)
	git := filepath.Join(configs, "explicit gitconfig")
	npm := filepath.Join(configs, "explicit npmrc")
	writeReadOnlyFixture(t, git, []byte("[http]\nproxy=explicit\n"))
	writeReadOnlyFixture(t, npm, []byte("proxy=explicit\n"))
	compareReadOnly(t, configs,
		readOnlyRequest{Op: "read", Scope: "git", Target: git}, readOnlyRequest{Op: "read", Scope: "npm", Target: npm},
		readOnlyRequest{Op: "read", Scope: "git", Target: configs}, readOnlyRequest{Op: "read", Scope: "npm", Target: configs},
		readOnlyRequest{Op: "target", Scope: "system"}, readOnlyRequest{Op: "read", Scope: "system"})
}

func TestRustReadOnlyToolFailures(t *testing.T) {
	for _, name := range []string{"git-failure", "git-missing-with-stderr", "nonstandard-npm", "incomplete-npm", "node-failure", "npm-empty-path"} {
		t.Run(name, func(t *testing.T) {
			configs := isolatedReadOnlyEnvironment(t)
			bin := filepath.Join(t.TempDir(), "bin")
			if err := os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			scope := "git"
			tool, body := "git", "#!/bin/sh\nprintf SYNTHETIC_SECRET\nprintf SYNTHETIC_SECRET >&2\nexit 9\n"
			switch name {
			case "git-missing-with-stderr":
				body = "#!/bin/sh\nprintf SYNTHETIC_SECRET >&2\nexit 1\n"
			case "nonstandard-npm":
				scope = "npm"
				tool = "npm"
			case "incomplete-npm":
				scope = "npm"
				tool = "npm-cli.js"
				if err := os.Symlink(filepath.Join(bin, tool), filepath.Join(bin, "npm")); err != nil {
					t.Fatal(err)
				}
			case "node-failure":
				scope = "npm"
				tool = "node"
			case "npm-empty-path":
				scope = "npm"
				tool = "node"
				body = "#!/bin/sh\nexit 0\n"
			}
			if err := os.WriteFile(filepath.Join(bin, tool), []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			compareReadOnly(t, configs, readOnlyRequest{Op: "target", Scope: scope}, readOnlyRequest{Op: "read", Scope: scope})
		})
	}
}
