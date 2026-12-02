package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// version is injected at build time: -ldflags "-X main.version=3.6.0".
var version = "dev"

const releaseAPI = "https://api.github.com/repos/xxll569/ProxyStudio/releases/latest"

type UpdateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Notes     string `json:"notes"`
	Page      string `json:"page"`
	Size      int64  `json:"size"`
	asset     string
	assetName string
	sums      string
}

type updater struct {
	mu      sync.Mutex
	last    *UpdateInfo
	running bool
}

var assetPattern = regexp.MustCompile(`(?i)^ProxyStudio-v[\d.]+\.exe$`)

// parseVersion turns "v3.6.0" / "3.6" / "3.6.0-beta" into comparable numbers.
func parseVersion(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	parts := []int{}
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		parts = append(parts, n)
	}
	return parts
}

// newer reports whether latest > current. Unparsable versions (e.g. "dev") never update.
func newer(latest, current string) bool {
	a, b := parseVersion(latest), parseVersion(current)
	if a == nil || b == nil {
		return false
	}
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// cleanNotes drops images and HTML so the notes read well as plain text.
func cleanNotes(body string) string {
	lines := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "![") || strings.HasPrefix(t, "<") {
			continue
		}
		lines = append(lines, l)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// sumFor finds the hash of name in a "hash  filename" SHA256SUMS file.
func sumFor(sums, name string) string {
	for _, l := range strings.Split(sums, "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.EqualFold(strings.TrimPrefix(f[1], "*"), name) && len(f[0]) == 64 {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// clients: through the configured proxy first (GitHub is often slow without it), then direct.
func (a *App) clients(timeout time.Duration) []*http.Client {
	list := []*http.Client{}
	if s, err := a.service.Settings(); err == nil && s.HTTP != "" {
		if u, err := url.Parse("http://" + s.HTTP); err == nil {
			list = append(list, &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyURL(u), TLSHandshakeTimeout: 10 * time.Second}})
		}
	}
	return append(list, &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil, TLSHandshakeTimeout: 10 * time.Second}})
}

func (a *App) fetch(ctx context.Context, rawURL string, timeout time.Duration) (*http.Response, error) {
	var lastErr error
	for _, c := range a.clients(timeout) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "ProxyStudio/"+version)
		req.Header.Set("Accept", "application/vnd.github+json")
		resp, err := c.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			return resp, nil
		}
		if err == nil {
			resp.Body.Close()
			err = fmt.Errorf("服务器返回 %s", resp.Status)
		}
		lastErr = err
	}
	return nil, fmt.Errorf("连接 GitHub 失败：%v", lastErr)
}

func (a *App) AppVersion() string { return version }

// CheckUpdate asks GitHub for the latest release.
func (a *App) CheckUpdate() (UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 25*time.Second)
	defer cancel()
	resp, err := a.fetch(ctx, releaseAPI, 12*time.Second)
	if err != nil {
		return UpdateInfo{Current: version}, err
	}
	defer resp.Body.Close()
	var r struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		URL    string `json:"html_url"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return UpdateInfo{Current: version}, fmt.Errorf("版本信息格式错误：%w", err)
	}
	info := UpdateInfo{Current: version, Latest: strings.TrimPrefix(r.Tag, "v"), Notes: cleanNotes(r.Body), Page: r.URL}
	for _, as := range r.Assets {
		switch {
		case assetPattern.MatchString(as.Name):
			info.asset, info.assetName, info.Size = as.URL, as.Name, as.Size
		case strings.EqualFold(as.Name, "SHA256SUMS.txt"):
			info.sums = as.URL
		}
	}
	info.Available = newer(info.Latest, version) && info.asset != ""
	a.upd.mu.Lock()
	a.upd.last = &info
	a.upd.mu.Unlock()
	return info, nil
}

type progressWriter struct {
	emit       func(done, total int64)
	done, size int64
	lastEmit   time.Time
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if time.Since(p.lastEmit) > 150*time.Millisecond || p.done == p.size {
		p.lastEmit = time.Now()
		p.emit(p.done, p.size)
	}
	return len(b), nil
}

// InstallUpdate downloads the checked release, verifies its SHA-256, swaps the exe and restarts.
func (a *App) InstallUpdate() error {
	a.upd.mu.Lock()
	info := a.upd.last
	if a.upd.running {
		a.upd.mu.Unlock()
		return errors.New("正在更新中")
	}
	if info == nil || !info.Available {
		a.upd.mu.Unlock()
		return errors.New("没有可用的更新，请先检查更新")
	}
	a.upd.running = true
	a.upd.mu.Unlock()
	defer func() { a.upd.mu.Lock(); a.upd.running = false; a.upd.mu.Unlock() }()

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	tmp := exe + ".new"
	if err = a.download(ctx, info, tmp); err != nil {
		return err
	}
	old := exe + ".old"
	if err = swapExe(exe, tmp, old); err != nil {
		return err
	}
	args := append([]string{"--wait-pid", strconv.Itoa(os.Getpid())}, passThroughArgs()...)
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	if err = cmd.Start(); err != nil {
		os.Rename(exe, tmp)
		os.Rename(old, exe)
		return fmt.Errorf("启动新版本失败：%w", err)
	}
	a.updating.Store(true)
	a.quitting.Store(true)
	go func() { time.Sleep(300 * time.Millisecond); a.quit() }()
	return nil
}

// swapExe moves the running exe aside (allowed on Windows) and puts the new one in its place.
func swapExe(exe, tmp, old string) error {
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("替换程序失败：%w", err)
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Rename(old, exe)
		os.Remove(tmp)
		return fmt.Errorf("替换程序失败：%w", err)
	}
	return nil
}

// download fetches the release exe to dest and verifies it against SHA256SUMS.txt.
func (a *App) download(ctx context.Context, info *UpdateInfo, tmp string) error {
	want := ""
	if info.sums != "" {
		resp, err := a.fetch(ctx, info.sums, 30*time.Second)
		if err != nil {
			return err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		if want = sumFor(string(b), info.assetName); want == "" {
			return errors.New("校验文件中没有找到安装包的哈希，已取消更新")
		}
	}

	resp, err := a.fetch(ctx, info.asset, 10*time.Minute)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("无法写入程序目录（%v），请手动下载新版本", err)
	}
	h := sha256.New()
	pw := &progressWriter{size: resp.ContentLength, emit: func(done, total int64) { a.emit("update:progress", map[string]int64{"done": done, "total": total}) }}
	_, err = io.Copy(io.MultiWriter(f, h, pw), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("下载中断：%w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); want != "" && got != want {
		os.Remove(tmp)
		return errors.New("下载的文件校验失败，已取消更新")
	}
	if info.Size > 0 && pw.done != info.Size {
		os.Remove(tmp)
		return errors.New("下载的文件不完整，已取消更新")
	}
	return nil
}

// passThroughArgs keeps user flags such as --data-dir, but not a previous --wait-pid.
func passThroughArgs() []string {
	out := []string{}
	in := os.Args[1:]
	for i := 0; i < len(in); i++ {
		if in[i] == "--wait-pid" || in[i] == "-wait-pid" {
			i++
			continue
		}
		if strings.HasPrefix(in[i], "--wait-pid=") || strings.HasPrefix(in[i], "-wait-pid=") {
			continue
		}
		out = append(out, in[i])
	}
	return out
}

// waitForParent blocks until the previous version has exited, then removes its leftover file.
func waitForParent(pid int) {
	if pid > 0 {
		if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid)); err == nil {
			windows.WaitForSingleObject(h, 20000)
			windows.CloseHandle(h)
		}
	}
	if exe, err := os.Executable(); err == nil {
		for i := 0; i < 10; i++ {
			if err := os.Remove(exe + ".old"); err == nil || errors.Is(err, os.ErrNotExist) {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
}
