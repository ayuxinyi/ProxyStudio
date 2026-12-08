package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"proxystudio/internal/toolconfig"
)

// MacCLIStore invokes installed tools directly; it never sources shell profiles.
type MacCLIStore struct{}

type cliResult struct {
	output string
	code   int
}

func macExecutable(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return filepath.EvalSymlinks(path)
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", filepath.Join(home, ".local", "bin")} {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return filepath.EvalSymlinks(path)
		}
	}
	return "", fmt.Errorf("未找到 %s，请安装工具并确认其可执行文件位于 PATH 或 Homebrew bin 目录", name)
}

func macRun(ctx context.Context, executable string, args ...string) (cliResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	r := cliResult{output: stdout.String(), code: -1}
	if cmd.ProcessState != nil {
		r.code = cmd.ProcessState.ExitCode()
	}
	if ctx.Err() != nil {
		return r, fmt.Errorf("%s 执行取消或超时", filepath.Base(executable))
	}
	if err != nil {
		// Tool errors can contain proxy credentials; expose the status, not raw output.
		return r, fmt.Errorf("%s 执行失败（退出码 %d）", filepath.Base(executable), r.code)
	}
	return r, nil
}

func macNpmPaths() (node, cli, ini string, err error) {
	npm, err := macExecutable("npm")
	if err != nil {
		return "", "", "", err
	}
	if filepath.Base(npm) != "npm-cli.js" {
		return "", "", "", errors.New("未找到标准 npm CLI；请使用 Node.js 官方版或 Homebrew 安装")
	}
	node, err = macExecutable("node")
	if err != nil {
		return "", "", "", err
	}
	ini = filepath.Join(filepath.Dir(filepath.Dir(npm)), "node_modules", "ini")
	if _, err = os.Stat(ini); err != nil {
		return "", "", "", errors.New("npm 安装不完整，缺少 ini 模块")
	}
	return node, npm, ini, nil
}

func absoluteConfigPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return canonicalConfigPath(filepath.Clean(path), 0)
}

func canonicalConfigPath(path string, links int) (string, error) {
	if links > 40 {
		return "", errors.New("用户配置文件的符号链接过多")
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if info != nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		return canonicalConfigPath(filepath.Clean(target), links+1)
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path, nil
	}
	resolved, err := canonicalConfigPath(parent, links)
	if err != nil {
		return "", err
	}
	// Resolve the existing prefix even before the CLI creates the file. This
	// keeps the backup target stable across /var -> /private/var and dotfile links.
	return filepath.Join(resolved, filepath.Base(path)), nil
}

func (MacCLIStore) Target(ctx context.Context, scope string) (string, error) {
	if scope == "git" {
		if path, ok := os.LookupEnv("GIT_CONFIG_GLOBAL"); ok && path != "" {
			return absoluteConfigPath(path)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path := filepath.Join(home, ".gitconfig")
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			xdg := os.Getenv("XDG_CONFIG_HOME")
			if xdg == "" {
				xdg = filepath.Join(home, ".config")
			}
			candidate := filepath.Join(xdg, "git", "config")
			if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
				path = candidate
			}
		}
		return absoluteConfigPath(path)
	}
	if scope != "npm" {
		return "", errors.New("不支持的配置范围")
	}
	node, cli, _, err := macNpmPaths()
	if err != nil {
		return "", err
	}
	r, err := macRun(ctx, node, cli, "config", "get", "userconfig", "--location=user")
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(r.output)
	if path == "" {
		return "", errors.New("npm 未返回用户配置路径")
	}
	return absoluteConfigPath(path)
}

func macConfigTarget(ctx context.Context, scope string) (string, error) {
	if path, _ := ctx.Value(configTargetKey(scope)).(string); path != "" {
		return path, nil
	}
	return (MacCLIStore{}).Target(ctx, scope)
}

func (MacCLIStore) Read(ctx context.Context, scope string) (map[string]Value, error) {
	if scope == "git" {
		return readMacGit(ctx)
	}
	if scope != "npm" {
		return nil, errors.New("macOS 不支持此配置范围")
	}
	node, _, ini, err := macNpmPaths()
	if err != nil {
		return nil, err
	}
	path, err := macConfigTarget(ctx, scope)
	if err != nil {
		return nil, err
	}
	// Read raw user values, unaffected by NPM_CONFIG_PROXY or interpolation.
	code := `const fs=require('fs'),ini=require(process.argv[1]),p=process.argv[2];const c=fs.existsSync(p)?ini.parse(fs.readFileSync(p,'utf8')):{};console.log(JSON.stringify({proxy:c.proxy??null,'https-proxy':c['https-proxy']??null}));`
	r, err := macRun(ctx, node, "-e", code, ini, path)
	if err != nil {
		return nil, err
	}
	parsed, err := toolconfig.ParseNpmOutput(r.output)
	if err != nil {
		return nil, err
	}
	values := map[string]Value{}
	for _, key := range fields["npm"] {
		value := parsed[key]
		values[key] = Value{Exists: value.Exists, Items: value.Items}
	}
	return values, nil
}

func readMacGit(ctx context.Context) (map[string]Value, error) {
	git, err := macExecutable("git")
	if err != nil {
		return nil, err
	}
	path, err := macConfigTarget(ctx, "git")
	if err != nil {
		return nil, err
	}
	values := map[string]Value{}
	for _, key := range fields["git"] {
		r, err := macRun(ctx, git, "config", "--file", path, "--no-includes", "--null", "--get-all", key)
		if r.code == 1 && r.output == "" {
			values[key] = Value{}
			continue
		}
		if err != nil {
			return nil, err
		}
		value := toolconfig.ParseGitOutput(r.output)
		values[key] = Value{Exists: value.Exists, Items: value.Items}
	}
	return values, nil
}

func validateMacCLIValues(scope string, values map[string]Value) error {
	allowed, ok := fields[scope]
	if !ok || (scope != "git" && scope != "npm") {
		return errors.New("macOS 不支持此配置范围")
	}
	for key, value := range values {
		if key != allowed[0] && key != allowed[1] {
			return errors.New("不支持的代理字段")
		}
		if value.Exists && (len(value.Items) == 0 || (scope == "npm" && len(value.Items) != 1)) {
			return errors.New("代理字段值无效")
		}
	}
	return nil
}

// writeStaged changes only a transaction's private copy, never the live file.
func (MacCLIStore) writeStaged(ctx context.Context, scope string, values map[string]Value) error {
	if scope == "git" {
		return writeMacGit(ctx, values)
	}
	node, cli, _, err := macNpmPaths()
	if err != nil {
		return err
	}
	path, err := macConfigTarget(ctx, scope)
	if err != nil {
		return err
	}
	for _, key := range fields[scope] {
		value, ok := values[key]
		if !ok {
			continue
		}
		args := []string{cli, "config", "delete", key, "--location=user", "--userconfig=" + path}
		if value.Exists {
			args = []string{cli, "config", "set", key + "=" + value.Items[0], "--location=user", "--userconfig=" + path}
		}
		if _, err := macRun(ctx, node, args...); err != nil {
			return err
		}
	}
	return nil
}

func writeMacGit(ctx context.Context, values map[string]Value) error {
	git, err := macExecutable("git")
	if err != nil {
		return err
	}
	path, err := macConfigTarget(ctx, "git")
	if err != nil {
		return err
	}
	for _, key := range fields["git"] {
		value, ok := values[key]
		if !ok {
			continue
		}
		r, err := macRun(ctx, git, "config", "--file", path, "--unset-all", key)
		if err != nil && r.code != 5 {
			return err
		}
		if value.Exists {
			for _, item := range value.Items {
				if _, err := macRun(ctx, git, "config", "--file", path, "--add", "--", key, item); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (MacCLIStore) Broadcast() {}
