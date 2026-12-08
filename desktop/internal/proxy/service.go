package proxy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"proxystudio/internal/endpoint"
	"proxystudio/internal/snapshotpolicy"
)

var Scopes = []string{"windows", "environment", "git", "npm"}
var fields = map[string][]string{
	"windows":     {"ProxyEnable", "ProxyServer", "ProxyOverride", "AutoConfigURL"},
	"environment": {"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"},
	"git":         {"http.proxy", "https.proxy"}, "npm": {"proxy", "https-proxy"},
}

type Value struct {
	Exists bool     `json:"exists"`
	Items  []string `json:"items"`
	Kind   string   `json:"kind,omitempty"`
}

func Text(s string) Value { return Value{Exists: true, Items: []string{s}} }

type ScopeState struct {
	ID       string           `json:"id"`
	Readable bool             `json:"readable"`
	Enabled  bool             `json:"enabled"`
	Summary  string           `json:"summary,omitempty"`
	Target   string           `json:"target,omitempty"`
	Error    string           `json:"error,omitempty"`
	Values   map[string]Value `json:"values"`
}
type Snapshot struct {
	Version            int          `json:"version"`
	Platform           string       `json:"platform,omitempty"`
	NetworkService     string       `json:"networkService,omitempty"`
	NetworkServiceName string       `json:"networkServiceName,omitempty"`
	CreatedAt          time.Time    `json:"createdAt"`
	Scopes             []ScopeState `json:"scopes"`
}
type SnapshotInfo struct {
	ID                 string    `json:"id"`
	CreatedAt          time.Time `json:"createdAt"`
	Legacy             bool      `json:"legacy"`
	Platform           string    `json:"platform"`
	NetworkServiceName string    `json:"networkServiceName,omitempty"`
	Compatible         bool      `json:"compatible"`
	Reason             string    `json:"reason,omitempty"`
}
type Result struct {
	Scope   string `json:"scope"`
	Success bool   `json:"success"`
	Message string `json:"message"`
}
type Report struct {
	Backup  string   `json:"backup"`
	Results []Result `json:"results"`
}
type Settings struct {
	HTTP           string `json:"http"`
	SOCKS          string `json:"socks"`
	Preset         string `json:"preset"`
	NetworkService string `json:"networkService,omitempty"`
}
type Dashboard struct {
	Scopes          []ScopeState     `json:"scopes"`
	Settings        Settings         `json:"settings"`
	HTTPReachable   bool             `json:"httpReachable"`
	SOCKSReachable  bool             `json:"socksReachable"`
	UpdatedAt       time.Time        `json:"updatedAt"`
	DataDir         string           `json:"dataDir"`
	NetworkServices []NetworkService `json:"networkServices"`
}
type Store interface {
	Read(context.Context, string) (map[string]Value, error)
	Write(context.Context, string, map[string]Value) error
	Broadcast()
}
type comparingStore interface {
	CompareAndWrite(context.Context, string, map[string]Value, map[string]Value) error
}
type Service struct {
	mu       sync.Mutex
	root     string
	store    Store
	backup   func(Snapshot) (string, error)
	platform string
	scopes   []string
	fields   map[string][]string
	system   SystemConfiguration
}

func New(root string, store Store) *Service {
	s := &Service{root: root, store: store, platform: "windows", scopes: Scopes, fields: fields}
	s.backup = s.saveSnapshot
	return s
}
func randomID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// Persist by replacing a same-directory temporary file; a failed write leaves the original intact.
func atomicJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".proxy-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func readJSON(path string, target any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
	return json.Unmarshal(b, target)
}
func readRegularJSON(path string, target any) error {
	before, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() {
		return errors.New("快照必须是普通文件")
	}
	file, err := openSnapshotFile(path, before)
	if err != nil {
		return err
	}
	defer file.Close()
	b, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
	return json.Unmarshal(b, target)
}

// Verify the opened descriptor against the regular file selected by Lstat.
func openSnapshotFile(path string, before os.FileInfo) (*os.File, error) {
	file, err := openSnapshotPath(path)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		file.Close()
		return nil, errors.New("快照文件已改变，请刷新后重试")
	}
	return file, nil
}
func ValidateEndpoint(value string, optional bool) error {
	return endpoint.ValidateEndpoint(value, optional)
}
func validateSettings(v Settings) error {
	if err := ValidateEndpoint(v.HTTP, false); err != nil {
		return fmt.Errorf("HTTP: %w", err)
	}
	if err := ValidateEndpoint(v.SOCKS, true); err != nil {
		return fmt.Errorf("SOCKS: %w", err)
	}
	return nil
}
func (s *Service) settings() (Settings, error) {
	v := Settings{HTTP: "127.0.0.1:7897", SOCKS: "127.0.0.1:7898", Preset: "Clash Verge"}
	err := readJSON(filepath.Join(s.root, "studio_settings.json"), &v)
	if errors.Is(err, os.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, fmt.Errorf("设置文件损坏，未覆盖原文件: %w", err)
	}
	return v, validateSettings(v)
}

// Settings returns the saved proxy endpoints (defaults when nothing is saved yet).
func (s *Service) Settings() (Settings, error) { return s.settings() }
func (s *Service) SaveSettings(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateSettings(v); err != nil {
		return err
	}
	if s.system != nil {
		_, _, selected, err := s.networkContext(context.Background(), v)
		if err != nil {
			return err
		}
		v.NetworkService = selected.ID
	}
	return atomicJSON(filepath.Join(s.root, "studio_settings.json"), v)
}
func (s *Service) capture(ctx context.Context) Snapshot {
	snapshot := Snapshot{Version: 3, CreatedAt: time.Now(), Scopes: make([]ScopeState, len(s.scopes))}
	if s.system != nil {
		snapshot.Version, snapshot.Platform = 4, s.platform
		snapshot.NetworkService = selectedNetworkService(ctx)
	}
	var wg sync.WaitGroup
	for i, id := range s.scopes {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			readCtx := ctx
			target, targetErr := s.configTarget(ctx, id)
			if target != "" {
				readCtx = withConfigTarget(ctx, id, target)
			}
			values, err := s.store.Read(readCtx, id)
			if targetErr != nil {
				err = targetErr
			}
			state := ScopeState{ID: id, Readable: err == nil, Values: values, Target: target}
			if err == nil {
				state.Enabled = scopeEnabled(id, values)
				if id == "system" {
					state.Enabled, state.Summary, err = s.system.Status(values["configuration"])
					state.Readable = err == nil
				}
			}
			if err != nil {
				state.Error = err.Error()
			}
			snapshot.Scopes[i] = state
		}(i, id)
	}
	wg.Wait()
	return snapshot
}
func reachable(ctx context.Context, endpoint string) bool {
	if ValidateEndpoint(endpoint, false) != nil {
		return false
	}
	c, err := (&net.Dialer{Timeout: 450 * time.Millisecond}).DialContext(ctx, "tcp", endpoint)
	if err != nil {
		return false
	}
	c.Close()
	return true
}
func (s *Service) Dashboard(ctx context.Context) (Dashboard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings, err := s.settings()
	if err != nil {
		return Dashboard{}, err
	}
	ctx, services, selected, networkErr := s.networkContext(ctx, settings)
	if settings.NetworkService == "" {
		settings.NetworkService = selected.ID
	}
	snap := s.capture(ctx)
	if networkErr != nil {
		for i := range snap.Scopes {
			if snap.Scopes[i].ID == "system" {
				snap.Scopes[i].Readable = false
				snap.Scopes[i].Enabled = false
				snap.Scopes[i].Error = networkErr.Error()
			}
		}
	}
	return Dashboard{Scopes: snap.Scopes, Settings: settings, UpdatedAt: snap.CreatedAt, HTTPReachable: reachable(ctx, settings.HTTP), SOCKSReachable: reachable(ctx, settings.SOCKS), DataDir: s.root, NetworkServices: services}, nil
}
func desired(ids []string, enabled bool, cfg Settings) (map[string]map[string]Value, error) {
	if len(ids) == 0 {
		return nil, errors.New("请至少选择一个配置范围")
	}
	if enabled {
		if err := validateSettings(cfg); err != nil {
			return nil, err
		}
	}
	changes := map[string]map[string]Value{}
	for _, id := range ids {
		if _, ok := fields[id]; !ok {
			return nil, fmt.Errorf("未知范围: %s", id)
		}
		v := map[string]Value{}
		switch id {
		case "windows":
			v["ProxyEnable"] = Value{Exists: true, Items: []string{"0"}, Kind: "dword"}
			if enabled {
				v["ProxyEnable"] = Value{Exists: true, Items: []string{"1"}, Kind: "dword"}
				server := "http=" + cfg.HTTP + ";https=" + cfg.HTTP
				if cfg.SOCKS != "" {
					server += ";socks=" + cfg.SOCKS
				}
				v["ProxyServer"] = Text(server)
				// Do not replace the user's existing bypass rules when enabling a proxy.
			}
		case "environment":
			for _, key := range fields[id] {
				v[key] = Value{}
			}
			if enabled {
				v["HTTP_PROXY"], v["HTTPS_PROXY"] = Text("http://"+cfg.HTTP), Text("http://"+cfg.HTTP)
				v["ALL_PROXY"] = Text("http://" + cfg.HTTP)
				if cfg.SOCKS != "" {
					v["ALL_PROXY"] = Text("socks5://" + cfg.SOCKS)
				}
				v["NO_PROXY"] = Text("localhost,127.0.0.1,::1")
			}
		default:
			for _, key := range fields[id] {
				if enabled {
					v[key] = Text("http://" + cfg.HTTP)
				} else {
					v[key] = Value{}
				}
			}
		}
		changes[id] = v
	}
	return changes, nil
}
func (s *Service) Apply(ctx context.Context, ids []string, enabled bool, cfg Settings) (Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changes, err := s.desired(ids, enabled, cfg)
	if err != nil {
		return Report{}, err
	}
	ctx, _, selected, err := s.networkContext(ctx, cfg)
	if err != nil && changes["system"] != nil {
		return Report{}, err
	}
	before := s.capture(ctx)
	before.NetworkServiceName = selected.Name
	if _, ok := changes["system"]; ok {
		for _, state := range before.Scopes {
			if state.ID == "system" && state.Readable {
				value, err := s.system.Prepare(state.Values["configuration"], enabled, cfg)
				if err != nil {
					return Report{}, err
				}
				changes["system"] = map[string]Value{"configuration": value}
			}
		}
	}
	// Keep the user's existing bypass list, including while turning proxies off.
	if env, ok := changes["environment"]; ok {
		delete(env, "NO_PROXY")
		if enabled {
			for _, state := range before.Scopes {
				if state.ID == "environment" && state.Readable && !state.Values["NO_PROXY"].Exists {
					env["NO_PROXY"] = Text("localhost,127.0.0.1,::1")
				}
			}
		}
	}
	return s.change(ctx, changes, before)
}
func sameValue(a, b Value) bool {
	if a.Exists != b.Exists {
		return false
	}
	if !a.Exists {
		return true
	}
	return reflect.DeepEqual(a.Items, b.Items) && (a.Kind == "" || a.Kind == b.Kind)
}
func (s *Service) change(ctx context.Context, changes map[string]map[string]Value, before Snapshot) (Report, error) {
	return s.changeWithSnapshotDirectory(ctx, changes, before, nil)
}

func (s *Service) changeWithSnapshotDirectory(ctx context.Context, changes map[string]map[string]Value, before Snapshot, directory *snapshotDirectory) (Report, error) {
	backupState := before
	// Undo must cover only this operation, on every platform. Existing full
	// snapshots remain restorable according to their explicitly saved scopes.
	backupState.Scopes = []ScopeState{}
	for _, state := range before.Scopes {
		if _, ok := changes[state.ID]; ok {
			backupState.Scopes = append(backupState.Scopes, state)
		}
	}
	if _, ok := changes["system"]; !ok {
		backupState.NetworkService, backupState.NetworkServiceName = "", ""
	}
	var backup string
	var err error
	if directory == nil {
		backup, err = s.backup(backupState)
	} else {
		backup, err = s.saveSnapshotTo(directory, backupState)
	}
	if err != nil {
		return Report{}, fmt.Errorf("备份失败，未修改任何设置: %w", err)
	}
	report := Report{Backup: backup, Results: []Result{}}
	for _, state := range before.Scopes {
		values, ok := changes[state.ID]
		if !ok {
			continue
		}
		r := Result{Scope: state.ID}
		if !state.Readable {
			r.Message = "跳过：无法读取原配置。" + state.Error
		} else {
			var err error
			writeCtx := ctx
			if state.Target != "" {
				var target string
				target, err = s.configTarget(ctx, state.ID)
				if err == nil && target != state.Target {
					err = errors.New("用户配置文件位置已改变，请刷新后重试")
				}
				writeCtx = withConfigTarget(ctx, state.ID, state.Target)
			}
			if store, ok := s.store.(comparingStore); ok && err == nil {
				err = store.CompareAndWrite(writeCtx, state.ID, state.Values, values)
			} else if err == nil {
				err = s.store.Write(writeCtx, state.ID, values)
			}
			if err == nil {
				var actual map[string]Value
				actual, err = s.store.Read(writeCtx, state.ID)
				if err == nil {
					for key, expected := range values {
						match := sameValue(expected, actual[key])
						if state.ID == "system" {
							match = s.system.Equal(expected, actual[key])
						}
						if !match {
							err = fmt.Errorf("回读不一致: %s", key)
							break
						}
					}
				}
			}
			if err != nil {
				r.Message = "失败，可能部分生效：" + err.Error()
			} else {
				r.Success = true
				r.Message = "已更新并通过回读验证"
			}
		}
		report.Results = append(report.Results, r)
	}
	s.store.Broadcast()
	return report, nil
}
func (s *Service) saveSnapshot(snapshot Snapshot) (string, error) {
	id := time.Now().Format("20060102-150405") + "-" + randomID() + ".json"
	directory, err := openSnapshotDirectory(s.root, true)
	if err != nil {
		return "", err
	}
	defer directory.Close()
	if err := writeSnapshotJSON(directory, id, snapshot); err != nil {
		return "", err
	}
	var check Snapshot
	if _, err := readSnapshotJSON(directory, id, &check); err != nil {
		return "", err
	}
	if !reflect.DeepEqual(check, snapshot) {
		// time.Time includes an in-memory monotonic clock; compare serialized representations.
		a, _ := json.Marshal(check)
		b, _ := json.Marshal(snapshot)
		if string(a) != string(b) {
			return "", errors.New("快照校验失败")
		}
	}
	return id, nil
}

func (s *Service) saveSnapshotTo(directory *snapshotDirectory, snapshot Snapshot) (string, error) {
	id := time.Now().Format("20060102-150405") + "-" + randomID() + ".json"
	if err := writeSnapshotJSON(directory, id, snapshot); err != nil {
		return "", err
	}
	var check Snapshot
	if _, err := readSnapshotJSON(directory, id, &check); err != nil {
		return "", err
	}
	if !reflect.DeepEqual(check, snapshot) {
		// time.Time includes an in-memory monotonic clock; compare serialized representations.
		a, _ := json.Marshal(check)
		b, _ := json.Marshal(snapshot)
		if string(a) != string(b) {
			return "", errors.New("快照校验失败")
		}
	}
	return id, nil
}

func (s *Service) ListSnapshots() ([]SnapshotInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	directory, err := openSnapshotDirectory(s.root, false)
	if errors.Is(err, os.ErrNotExist) {
		return []SnapshotInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	return listSnapshotsFrom(directory, s.snapshotCompatibility)
}

func listSnapshotsFrom(directory *snapshotDirectory, compatibleSnapshot func(Snapshot) (bool, string)) ([]SnapshotInfo, error) {
	entries, err := directory.ReadDir()
	if err != nil {
		return nil, err
	}
	result := []SnapshotInfo{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		var header Snapshot
		info, err := readSnapshotJSON(directory, entry.Name(), &header)
		if err != nil {
			continue
		}
		compatible, reason := compatibleSnapshot(header)
		platform := header.Platform
		if platform == "" && header.Version == 3 {
			platform = "windows"
		}
		result = append(result, SnapshotInfo{ID: entry.Name(), CreatedAt: info.ModTime(), Legacy: header.Version != 3 && header.Version != 4, Platform: platform, NetworkServiceName: header.NetworkServiceName, Compatible: compatible, Reason: reason})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result, nil
}
func (s *Service) Restore(ctx context.Context, id string) (Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || filepath.Base(id) != id || strings.ContainsAny(id, `/\:`) || filepath.Ext(id) != ".json" {
		return Report{}, errors.New("快照文件名无效")
	}
	directory, err := openSnapshotDirectory(s.root, false)
	if err != nil {
		return Report{}, err
	}
	defer directory.Close()
	return s.restoreFromSnapshotDirectory(ctx, id, directory)
}

func (s *Service) restoreFromSnapshotDirectory(ctx context.Context, id string, directory *snapshotDirectory) (Report, error) {
	var snap Snapshot
	if _, err := readSnapshotJSON(directory, id, &snap); err != nil {
		return Report{}, err
	}
	if ok, reason := s.snapshotCompatibility(snap); !ok {
		return Report{}, errors.New(reason)
	}
	if s.system != nil && hasReadableSystem(snap) {
		settings := Settings{NetworkService: snap.NetworkService}
		var err error
		ctx, _, _, err = s.networkContext(ctx, settings)
		if err != nil {
			return Report{}, fmt.Errorf("备份的网络服务不可用，未修改配置: %w", err)
		}
	}
	changes := map[string]map[string]Value{}
	skipped := []Result{}
	seen := map[string]bool{}
	for _, state := range snap.Scopes {
		allowed, ok := s.fields[state.ID]
		if !ok {
			return Report{}, errors.New("快照包含未知范围")
		}
		if seen[state.ID] {
			return Report{}, errors.New("快照包含重复范围")
		}
		seen[state.ID] = true
		if !state.Readable {
			skipped = append(skipped, Result{Scope: state.ID, Message: "跳过：此快照中原配置读取失败"})
			continue
		}
		if s.system != nil && state.ID != "system" {
			target, err := s.configTarget(ctx, state.ID)
			if err != nil {
				return Report{}, err
			}
			if target != state.Target {
				return Report{}, errors.New("备份对应的用户配置文件位置与当前不同，未修改配置")
			}
		}
		for key, value := range state.Values {
			valid := false
			for _, field := range allowed {
				if key == field {
					valid = true
				}
			}
			if err := snapshotpolicy.ValidateFieldValue(state.ID, valid, value.Exists, len(value.Items)); err != nil {
				return Report{}, err
			}
			if state.ID == "system" {
				if _, _, err := s.system.Status(value); err != nil {
					return Report{}, fmt.Errorf("系统代理备份无效: %w", err)
				}
			}
		}
		if len(state.Values) > 0 {
			changes[state.ID] = state.Values
		}
	}
	if len(changes) == 0 {
		return Report{}, errors.New("没有可安全恢复的配置")
	}
	before := s.capture(ctx)
	before.NetworkServiceName = snap.NetworkServiceName
	report, err := s.changeWithSnapshotDirectory(ctx, changes, before, directory)
	report.Results = append(report.Results, skipped...)
	return report, err
}
