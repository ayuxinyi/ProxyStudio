package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type configFileState struct {
	data []byte
	info os.FileInfo
}

func readConfigFile(path string) (configFileState, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return configFileState{}, nil
	}
	if err != nil {
		return configFileState{}, err
	}
	if !info.Mode().IsRegular() {
		return configFileState{}, errors.New("用户配置必须是普通文件")
	}
	data, err := os.ReadFile(path)
	return configFileState{data: data, info: info}, err
}

func (before configFileState) matches(after configFileState) bool {
	if before.info == nil || after.info == nil {
		return before.info == nil && after.info == nil
	}
	return os.SameFile(before.info, after.info) && before.info.Mode() == after.info.Mode() && bytes.Equal(before.data, after.data)
}

func ownsConfigLock(path string, file *os.File) bool {
	owned, err := file.Stat()
	if err != nil {
		return false
	}
	current, err := os.Lstat(path)
	return err == nil && current.Mode().IsRegular() && os.SameFile(owned, current)
}

func (s MacCLIStore) Write(ctx context.Context, scope string, values map[string]Value) error {
	return s.update(ctx, scope, nil, values)
}

func (s MacCLIStore) CompareAndWrite(ctx context.Context, scope string, before, after map[string]Value) error {
	return s.update(ctx, scope, before, after)
}

func (s MacCLIStore) update(ctx context.Context, scope string, before, after map[string]Value) error {
	if err := validateMacCLIValues(scope, after); err != nil {
		return err
	}
	if len(after) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := macConfigTarget(ctx, scope)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	// Git honors this exact lock name. It also serializes ProxyStudio's npm
	// updates, but npm itself does not honor it; see the final conflict check.
	lockPath := path + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("无法锁定用户配置，请等待其他写入结束后重试: %w", err)
	}
	committed := false
	defer func() {
		if !committed && ownsConfigLock(lockPath, lock) {
			os.Remove(lockPath)
		}
		lock.Close()
	}()
	original, err := readConfigFile(path)
	if err != nil {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(path), ".proxystudio-config-*")
	if err != nil {
		return err
	}
	stagePath := stage.Name()
	defer os.Remove(stagePath)
	defer os.Remove(stagePath + ".lock")
	if _, err := stage.Write(original.data); err != nil {
		stage.Close()
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	stageCtx := withConfigTarget(ctx, scope, stagePath)
	if before != nil {
		current, err := s.Read(stageCtx, scope)
		if err != nil {
			return err
		}
		for key, value := range before {
			if !sameValue(value, current[key]) {
				return errors.New("代理配置已被其他程序修改，请刷新后重试")
			}
		}
	}
	if err := s.writeStaged(stageCtx, scope, after); err != nil {
		return err
	}
	staged, err := s.Read(stageCtx, scope)
	if err != nil {
		return err
	}
	for key, expected := range after {
		if !sameValue(expected, staged[key]) {
			return fmt.Errorf("暂存配置回读不一致: %s", key)
		}
	}
	prepared, err := readConfigFile(stagePath)
	if err != nil {
		return err
	}
	// npm removes an empty user config. Its absence after successful staged
	// readback is an empty configuration, not a failed transaction.
	if prepared.info == nil && scope != "npm" {
		return errors.New("暂存配置文件已丢失，未修改原配置")
	}
	if _, err := lock.Write(prepared.data); err != nil {
		return err
	}
	if original.info != nil {
		if err := lock.Chmod(original.info.Mode().Perm()); err != nil {
			return err
		}
	}
	if err := lock.Sync(); err != nil {
		return err
	}
	// Detect non-cooperating edits made while the CLI prepared its update,
	// including changes to unrelated fields. Arbitrary lock-free writers can
	// still race this final check; filesystem rename has no compare-and-swap.
	current, err := readConfigFile(path)
	if err != nil {
		return err
	}
	if !original.matches(current) {
		return errors.New("用户配置文件已被其他程序修改，请刷新后重试")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Staging can outlive the lock pathname. Do not commit or clean up a
	// replacement owned by another writer, even when the live file is unchanged.
	// Keep the descriptor open through rename/cleanup so its inode cannot be reused.
	if !ownsConfigLock(lockPath, lock) {
		return errors.New("用户配置锁已被其他程序替换，请刷新后重试")
	}
	if err := os.Rename(lockPath, path); err != nil {
		return err
	}
	committed = true
	return lock.Close()
}
