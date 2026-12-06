package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// Prefs are UI preferences stored next to the other data files.
type Prefs struct {
	CloseToTray   bool `json:"closeToTray"`
	AutoUpdate    bool `json:"autoUpdate"`
	TrayHintShown bool `json:"trayHintShown"`
}

type prefStore struct {
	mu   sync.Mutex
	path string
	v    Prefs
}

func loadPrefs(root string) *prefStore {
	supported := runtime.GOOS == "windows"
	p := &prefStore{path: filepath.Join(root, "ui_prefs.json"), v: Prefs{CloseToTray: supported, AutoUpdate: supported}}
	if b, err := os.ReadFile(p.path); err == nil {
		_ = json.Unmarshal(b, &p.v) // a broken file keeps the defaults; it is rewritten on next save
	}
	return p
}

func (p *prefStore) get() Prefs {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.v
}

func (p *prefStore) update(fn func(*Prefs)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.v
	fn(&next)
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err = os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err = os.Rename(tmp, p.path); err != nil {
		_ = os.Remove(tmp)
		return errors.New("保存设置失败：" + err.Error())
	}
	p.v = next
	return nil
}
