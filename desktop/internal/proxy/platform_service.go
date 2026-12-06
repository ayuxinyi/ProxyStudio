package proxy

import (
	"context"
	"errors"
	"fmt"
)

var macScopes = []string{"system", "git", "npm"}
var macFields = map[string][]string{
	"system": {"configuration"}, "git": {"http.proxy", "https.proxy"}, "npm": {"proxy", "https-proxy"},
}

// NewMac composes the native system configuration and user-scoped CLI stores.
func NewMac(root string, system SystemConfiguration, tools Store) *Service {
	s := &Service{root: root, store: macStore{system: system, tools: tools}, platform: "darwin", scopes: macScopes, fields: macFields, system: system}
	s.backup = s.saveSnapshot
	return s
}

type macStore struct {
	system SystemConfiguration
	tools  Store
}

func (s macStore) Read(ctx context.Context, scope string) (map[string]Value, error) {
	if scope != "system" {
		return s.tools.Read(ctx, scope)
	}
	value, err := s.system.Read(ctx, selectedNetworkService(ctx))
	return map[string]Value{"configuration": value}, err
}

func (s macStore) Write(ctx context.Context, scope string, values map[string]Value) error {
	if scope == "system" {
		return errors.New("系统代理写入必须校验原配置")
	}
	return s.tools.Write(ctx, scope, values)
}

func (s macStore) CompareAndWrite(ctx context.Context, scope string, before, after map[string]Value) error {
	if scope == "system" {
		return s.system.Write(ctx, selectedNetworkService(ctx), before["configuration"], after["configuration"])
	}
	current, err := s.tools.Read(ctx, scope)
	if err != nil {
		return err
	}
	for key, value := range before {
		if !sameValue(value, current[key]) {
			return errors.New("代理配置已被其他程序修改，请刷新后重试")
		}
	}
	return s.tools.Write(ctx, scope, after)
}

type configTargetStore interface {
	Target(context.Context, string) (string, error)
}
type configTargetKey string

func withConfigTarget(ctx context.Context, scope, path string) context.Context {
	return context.WithValue(ctx, configTargetKey(scope), path)
}

func (s macStore) Target(ctx context.Context, scope string) (string, error) {
	if store, ok := s.tools.(configTargetStore); ok && scope != "system" {
		return store.Target(ctx, scope)
	}
	return "", nil
}

func (s *Service) configTarget(ctx context.Context, scope string) (string, error) {
	if store, ok := s.store.(configTargetStore); ok {
		return store.Target(ctx, scope)
	}
	return "", nil
}

func (macStore) Broadcast() {}

func (s *Service) networkContext(ctx context.Context, settings Settings) (context.Context, []NetworkService, NetworkService, error) {
	if s.system == nil {
		return ctx, []NetworkService{}, NetworkService{}, nil
	}
	services, err := s.system.Services(ctx)
	if err != nil {
		return ctx, []NetworkService{}, NetworkService{}, err
	}
	if services == nil {
		services = []NetworkService{}
	}
	id := settings.NetworkService
	if id == "" {
		for _, service := range services {
			if service.Enabled {
				id = service.ID
				break
			}
		}
	}
	ctx = withNetworkService(ctx, id)
	for _, service := range services {
		if service.ID == id {
			return ctx, services, service, nil
		}
	}
	return ctx, services, NetworkService{}, errors.New("所选网络服务不存在，请重新选择网络服务")
}

func (s *Service) desired(ids []string, enabled bool, settings Settings) (map[string]map[string]Value, error) {
	if s.system == nil {
		return desired(ids, enabled, settings)
	}
	if len(ids) == 0 {
		return nil, errors.New("请至少选择一个配置范围")
	}
	if enabled {
		if err := validateSettings(settings); err != nil {
			return nil, err
		}
	}
	changes := map[string]map[string]Value{}
	for _, id := range ids {
		if _, ok := s.fields[id]; !ok {
			return nil, fmt.Errorf("不支持的配置范围: %s", id)
		}
		if _, ok := changes[id]; ok {
			return nil, errors.New("配置范围重复")
		}
		if id == "system" {
			changes[id] = map[string]Value{}
			continue
		}
		values, err := desired([]string{id}, enabled, settings)
		if err != nil {
			return nil, err
		}
		changes[id] = values[id]
	}
	return changes, nil
}

func scopeEnabled(id string, values map[string]Value) bool {
	if id == "windows" {
		v := values["ProxyEnable"]
		return v.Exists && len(v.Items) == 1 && v.Items[0] == "1"
	}
	for field, value := range values {
		if field != "NO_PROXY" && field != "configuration" && value.Exists {
			for _, item := range value.Items {
				if item != "" {
					return true
				}
			}
		}
	}
	return false
}

func (s *Service) snapshotCompatibility(snapshot Snapshot) (bool, string) {
	platform := snapshot.Platform
	if snapshot.Version == 3 && platform == "" {
		platform = "windows"
	}
	if platform != s.platform {
		return false, "此备份属于其他平台，不能在当前平台恢复"
	}
	if s.platform == "windows" && snapshot.Version == 3 {
		return true, ""
	}
	if s.platform == "darwin" && snapshot.Version == 4 {
		for _, state := range snapshot.Scopes {
			if state.ID == "system" && state.Readable && snapshot.NetworkService == "" {
				return false, "备份缺少网络服务标识，不能安全恢复"
			}
		}
		return true, ""
	}
	return false, "备份格式不兼容，请使用创建备份的原版本恢复"
}

func hasReadableSystem(snapshot Snapshot) bool {
	for _, state := range snapshot.Scopes {
		if state.ID == "system" && state.Readable {
			return true
		}
	}
	return false
}
