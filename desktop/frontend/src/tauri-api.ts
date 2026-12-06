import type { Backend, Capabilities, Dashboard } from './api';

type Invoke = <T>(command: string, args?: Record<string, unknown>) => Promise<T>;
const invalid = (): never => { throw new Error('Rust 只读接口返回了无效数据，请刷新后重试'); };
const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value);

function capabilities(value: unknown): Capabilities {
  if (!record(value) || value.platform !== 'darwin' || value.terminal !== 'posix' || value.readOnly !== true
    || value.snapshots !== false || value.probe !== false || !Array.isArray(value.scopes)
    || value.scopes.length !== 2 || value.scopes[0] !== 'git' || value.scopes[1] !== 'npm'
    || ['apps', 'traffic', 'tray', 'autoUpdate', 'autoDetect'].some(key => value[key] !== false)) return invalid();
  return value as unknown as Capabilities;
}

function dashboard(value: unknown): Dashboard {
  const settings = record(value) && record(value.settings) ? value.settings : null;
  if (!record(value) || !settings || ['http', 'socks', 'preset'].some(key => typeof settings[key] !== 'string')
    || (settings.networkService !== undefined && typeof settings.networkService !== 'string')
    || !Array.isArray(value.scopes) || value.scopes.length !== 2 || !Array.isArray(value.networkServices) || value.networkServices.length
    || value.reachabilityChecked !== false || value.httpReachable !== false || value.socksReachable !== false
    || typeof value.updatedAt !== 'string' || !Number.isFinite(Date.parse(value.updatedAt)) || typeof value.dataDir !== 'string') return invalid();
  for (const [index, id] of ['git', 'npm'].entries()) {
    const scope = value.scopes[index];
    if (!record(scope) || scope.id !== id || typeof scope.readable !== 'boolean' || typeof scope.enabled !== 'boolean'
      || (scope.error !== undefined && typeof scope.error !== 'string')) return invalid();
    if (!scope.readable) {
      if (scope.enabled || scope.values !== null || !scope.error) return invalid();
      continue;
    }
    if (!record(scope.values)) return invalid();
    for (const key of id === 'git' ? ['http.proxy', 'https.proxy'] : ['proxy', 'https-proxy']) {
      const field = scope.values[key];
      if (!record(field) || typeof field.exists !== 'boolean') return invalid();
      if (field.exists ? !Array.isArray(field.items) || !field.items.length || field.items.some(item => typeof item !== 'string') : field.items !== null) return invalid();
    }
  }
  return value as unknown as Dashboard;
}

// IPC errors remain errors: do not fall back to Wails or samples, or send
// unsupported operations across the native boundary.
export function createTauriBackend(invoke: Invoke): Backend {
  const unsupported = async (): Promise<never> => { throw new Error('当前 Rust 入口仅支持只读操作；修改请使用原 Go/Wails 入口'); };
  return {
    Capabilities: async () => capabilities(await invoke('capabilities')),
    Dashboard: async () => dashboard(await invoke('dashboard')),
    AppVersion: async () => { const value = await invoke('app_version'); if (typeof value !== 'string' || !value) return invalid(); return value; },
    TerminalCommand: async settings => { const value = await invoke('terminal_command', { settings }); if (typeof value !== 'string' || !value) return invalid(); return value; },
    SaveSettings: unsupported, Apply: unsupported, ListSnapshots: unsupported, Restore: unsupported,
    CheckUpdate: unsupported, InstallUpdate: unsupported, GetPrefs: unsupported, SetPrefs: unsupported, SetTrayState: unsupported,
    DetectProxy: unsupported, DetectMode: unsupported, TrafficHistory: unsupported, Traffic: unsupported, TestHTTPProxy: unsupported,
    ListApps: unsupported, SaveApp: unsupported, DeleteApp: unsupported, StartApp: unsupported, PickExecutable: unsupported,
    ListRunningPrograms: unsupported, ImportRunning: unsupported, AppTree: unsupported, PrepareRestart: unsupported,
    PrepareStop: unsupported, ExecuteProcessPlan: unsupported,
  };
}
