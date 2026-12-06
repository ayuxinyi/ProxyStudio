package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type WindowsStore struct{}
type CommandResult struct {
	Output   string
	Error    string
	ExitCode int
	TimedOut bool
}

// Direct executable invocation avoids cmd.exe expansion of URLs and credentials.
func run(ctx context.Context, executable string, args ...string) (CommandResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	r := CommandResult{Output: strings.TrimRight(stdout.String(), "\r\n"), Error: strings.TrimSpace(stderr.String()), ExitCode: -1, TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}
	if cmd.ProcessState != nil {
		r.ExitCode = cmd.ProcessState.ExitCode()
	}
	if r.TimedOut {
		return r, fmt.Errorf("%s 执行超时", filepath.Base(executable))
	}
	if err != nil {
		if r.Error != "" {
			return r, fmt.Errorf("%s: %s", filepath.Base(executable), r.Error)
		}
		return r, fmt.Errorf("%s: %w", filepath.Base(executable), err)
	}
	return r, nil
}
func registryPath(scope string) string {
	if scope == "windows" {
		return `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	}
	return `Environment`
}
func npmPaths() (string, string, string, error) {
	command, err := exec.LookPath("npm.cmd")
	if err != nil {
		return "", "", "", errors.New("npm 不可用，请先安装 Node.js")
	}
	root := filepath.Dir(command)
	node := filepath.Join(root, "node.exe")
	if _, err := os.Stat(node); err != nil {
		node, err = exec.LookPath("node.exe")
		if err != nil {
			return "", "", "", err
		}
	}
	cli := filepath.Join(root, "node_modules", "npm", "bin", "npm-cli.js")
	if _, err := os.Stat(cli); err != nil {
		return "", "", "", fmt.Errorf("未找到标准 npm CLI: %w", err)
	}
	return node, cli, filepath.Join(root, "node_modules", "npm", "node_modules", "ini"), nil
}
func (WindowsStore) Read(ctx context.Context, scope string) (map[string]Value, error) {
	values := map[string]Value{}
	if scope == "windows" || scope == "environment" {
		key, err := registry.OpenKey(registry.CURRENT_USER, registryPath(scope), registry.QUERY_VALUE)
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			for _, field := range fields[scope] {
				values[field] = Value{}
			}
			return values, nil
		}
		if err != nil {
			return nil, err
		}
		defer key.Close()
		for _, field := range fields[scope] {
			_, kind, err := key.GetValue(field, nil)
			if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
				values[field] = Value{}
				continue
			}
			if err != nil {
				return nil, err
			}
			v := Value{Exists: true}
			switch kind {
			case registry.DWORD:
				number, _, err := key.GetIntegerValue(field)
				if err != nil {
					return nil, err
				}
				v.Kind = "dword"
				v.Items = []string{strconv.FormatUint(number, 10)}
			case registry.SZ, registry.EXPAND_SZ:
				text, _, err := key.GetStringValue(field)
				if err != nil {
					return nil, err
				}
				v.Kind = "string"
				if kind == registry.EXPAND_SZ {
					v.Kind = "expand"
				}
				v.Items = []string{text}
			default:
				return nil, fmt.Errorf("不支持的注册表字段类型: %s", field)
			}
			values[field] = v
		}
		return values, nil
	}
	if scope == "git" {
		for _, field := range fields[scope] {
			r, err := run(ctx, "git.exe", "config", "--global", "--get-all", field)
			if r.ExitCode == 1 && r.Output == "" && r.Error == "" {
				values[field] = Value{}
				continue
			}
			if err != nil {
				return nil, err
			}
			values[field] = Value{Exists: true, Items: strings.Split(strings.ReplaceAll(r.Output, "\r\n", "\n"), "\n")}
		}
		return values, nil
	}
	if scope != "npm" {
		return nil, errors.New("未知范围")
	}
	node, cli, ini, err := npmPaths()
	if err != nil {
		return nil, err
	}
	r, err := run(ctx, node, cli, "config", "get", "userconfig", "--location=user")
	if err != nil {
		return nil, err
	}
	code := `const fs=require('fs'),ini=require(process.argv[1]),p=process.argv[2];const c=fs.existsSync(p)?ini.parse(fs.readFileSync(p,'utf8')):{};console.log(JSON.stringify({proxy:c.proxy??null,'https-proxy':c['https-proxy']??null}));`
	r, err = run(ctx, node, "-e", code, ini, strings.TrimSpace(r.Output))
	if err != nil {
		return nil, err
	}
	var parsed map[string]*string
	if err = json.Unmarshal([]byte(r.Output), &parsed); err != nil {
		return nil, fmt.Errorf("npm 用户配置值无效: %w", err)
	}
	for _, field := range fields[scope] {
		if parsed[field] != nil {
			values[field] = Text(*parsed[field])
		} else {
			values[field] = Value{}
		}
	}
	return values, nil
}
func (WindowsStore) Write(ctx context.Context, scope string, values map[string]Value) error {
	if scope == "windows" || scope == "environment" {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, registryPath(scope), registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer key.Close()
		for field, v := range values {
			if !v.Exists {
				err = key.DeleteValue(field)
				if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
					err = nil
				}
			} else {
				if len(v.Items) != 1 {
					return errors.New("注册表字段必须是单值")
				}
				switch v.Kind {
				case "dword":
					n, parseErr := strconv.ParseUint(v.Items[0], 10, 32)
					if parseErr != nil {
						return parseErr
					}
					err = key.SetDWordValue(field, uint32(n))
				case "expand":
					err = key.SetExpandStringValue(field, v.Items[0])
				case "", "string":
					err = key.SetStringValue(field, v.Items[0])
				default:
					return errors.New("无效注册表类型")
				}
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	for field, v := range values {
		if scope == "git" {
			r, err := run(ctx, "git.exe", "config", "--global", "--unset-all", field)
			if err != nil && r.ExitCode != 5 {
				return err
			}
			if v.Exists {
				for _, value := range v.Items {
					if _, err = run(ctx, "git.exe", "config", "--global", "--add", field, value); err != nil {
						return err
					}
				}
			}
		} else if scope == "npm" {
			node, cli, _, err := npmPaths()
			if err != nil {
				return err
			}
			args := []string{cli, "config", "delete", field, "--location=user"}
			if v.Exists {
				if len(v.Items) != 1 {
					return errors.New("npm 字段必须是单值")
				}
				args = []string{cli, "config", "set", field, v.Items[0], "--location=user"}
			}
			if _, err = run(ctx, node, args...); err != nil {
				return err
			}
		} else {
			return errors.New("未知范围")
		}
	}
	return nil
}
func (WindowsStore) Broadcast() {
	wininet := windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")
	wininet.Call(0, 39, 0, 0)
	wininet.Call(0, 37, 0, 0)
	environment, _ := syscall.UTF16PtrFromString("Environment")
	var result uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(0xffff, 0x001A, 0, uintptr(unsafe.Pointer(environment)), 2, 500, uintptr(unsafe.Pointer(&result)))
}
