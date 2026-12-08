import type { Backend, Capabilities, Dashboard, Prefs, ProbeResult, Report, Snapshot } from './api';

type Invoke = <T>(command: string, args?: Record<string, unknown>) => Promise<T>;
const invalid = (): never => { throw new Error('Rust 接口返回了无效数据，请刷新后重试'); };
const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value);
const timestamp = (value: unknown): value is string => typeof value === 'string' && Number.isFinite(Date.parse(value));
const snapshotId = (value: unknown): value is string => typeof value === 'string' && value.endsWith('.json') && !/[/\\:\0]/.test(value);

function capabilities(value: unknown): Capabilities {
  if (!record(value) || typeof value.readOnly !== 'boolean') return invalid();
  const ids = value.readOnly ? ['git', 'npm'] : ['system', 'git', 'npm'];
  if (value.platform !== 'darwin' || value.terminal !== 'posix' || value.snapshots !== !value.readOnly || typeof value.probe !== 'boolean'
    || !Array.isArray(value.scopes) || value.scopes.length !== ids.length || value.scopes.some((id, index) => id !== ids[index])
    || typeof value.tray !== 'boolean' || ['apps', 'traffic', 'autoUpdate', 'autoDetect'].some(key => value[key] !== false)) return invalid();
  return value as unknown as Capabilities;
}

function dashboard(value: unknown): Dashboard {
  const settings = record(value) && record(value.settings) ? value.settings : null;
  if (!record(value) || !settings || ['http', 'socks', 'preset'].some(key => typeof settings[key] !== 'string')
    || (settings.networkService !== undefined && typeof settings.networkService !== 'string')
    || !Array.isArray(value.scopes) || ![2, 3].includes(value.scopes.length) || !Array.isArray(value.networkServices)
    || typeof value.reachabilityChecked !== 'boolean' || typeof value.httpReachable !== 'boolean' || typeof value.socksReachable !== 'boolean'
    || (!value.reachabilityChecked && (value.httpReachable || value.socksReachable)) || (!settings.socks && value.socksReachable)
    || !timestamp(value.updatedAt) || typeof value.dataDir !== 'string') return invalid();
  const ids = value.scopes.length === 2 ? ['git', 'npm'] : ['system', 'git', 'npm'];
  const services = new Set<string>();
  for (const service of value.networkServices) {
    if (!record(service) || typeof service.id !== 'string' || !service.id || services.has(service.id)
      || typeof service.name !== 'string' || typeof service.enabled !== 'boolean') return invalid();
    services.add(service.id);
  }
  if (ids.length === 2 && services.size) return invalid();
  for (const [index, id] of ids.entries()) {
    const scope = value.scopes[index];
    if (!record(scope) || scope.id !== id || typeof scope.readable !== 'boolean' || typeof scope.enabled !== 'boolean'
      || (scope.error !== undefined && typeof scope.error !== 'string') || (scope.summary !== undefined && typeof scope.summary !== 'string')) return invalid();
    if (!scope.readable) {
      if (scope.enabled || scope.values !== null || !scope.error) return invalid();
      continue;
    }
    if (!record(scope.values) || scope.error) return invalid();
    if (id === 'system') {
      const field = scope.values.configuration;
      if (!record(field) || typeof field.exists !== 'boolean') return invalid();
      if (field.exists ? field.kind !== 'plist' || !Array.isArray(field.items) || field.items.length !== 1 || typeof field.items[0] !== 'string' : field.items !== null || !!field.kind) return invalid();
      continue;
    }
    let enabled = false;
    for (const key of id === 'git' ? ['http.proxy', 'https.proxy'] : ['proxy', 'https-proxy']) {
      const field = scope.values[key];
      if (!record(field) || typeof field.exists !== 'boolean') return invalid();
      if (field.exists ? !Array.isArray(field.items) || !field.items.length || field.items.some(item => typeof item !== 'string') : field.items !== null) return invalid();
      if (field.exists && (field.items as string[]).some(item => item !== '')) enabled = true;
    }
    if (scope.enabled !== enabled) return invalid();
  }
  return value as unknown as Dashboard;
}

function report(value: unknown): Report {
  if (!record(value) || !snapshotId(value.backup) || !Array.isArray(value.results) || !value.results.length) return invalid();
  const seen = new Set<string>();
  for (const result of value.results) {
    if (!record(result) || typeof result.scope !== 'string' || !['system', 'git', 'npm'].includes(result.scope) || seen.has(result.scope)
      || typeof result.success !== 'boolean' || typeof result.message !== 'string') return invalid();
    seen.add(result.scope);
  }
  return value as unknown as Report;
}
function snapshots(value: unknown): Snapshot[] {
  if (!Array.isArray(value)) return invalid();
  for (const item of value) {
    if (!record(item) || !snapshotId(item.id) || !timestamp(item.createdAt) || typeof item.platform !== 'string'
      || typeof item.legacy !== 'boolean' || typeof item.compatible !== 'boolean'
      || (item.reason !== undefined && typeof item.reason !== 'string')
      || (item.networkServiceName !== undefined && typeof item.networkServiceName !== 'string')) return invalid();
  }
  return value as Snapshot[];
}

function probe(value: unknown, http: string): ProbeResult {
  if (!record(value) || value.endpoint !== `http://${http}` || value.target !== 'https://www.gstatic.com/generate_204'
    || typeof value.success !== 'boolean' || typeof value.message !== 'string' || !value.message
    || typeof value.durationMs !== 'number' || !Number.isSafeInteger(value.durationMs) || value.durationMs < 0
    || !timestamp(value.checkedAt)) return invalid();
  return value as unknown as ProbeResult;
}

function preferences(value: unknown): Prefs {
  if (!record(value) || typeof value.closeToTray !== 'boolean' || value.autoUpdate !== false
    || (value.trayHintShown !== undefined && typeof value.trayHintShown !== 'boolean')) return invalid();
  return value as unknown as Prefs;
}

// Only backend-confirmed write-pilot capabilities unlock mutation IPC. A failed
// capabilities refresh closes that gate; transport errors never select samples.
export function createTauriBackend(invoke: Invoke): Backend {
  let mode: 'readonly' | 'write' | undefined;
  let canProbe = false;
  let canTray = false;
  const unsupported = async (): Promise<never> => { throw new Error('当前 Rust 入口仅支持只读操作；写入需通过 --enable-write 显式启用'); };
  const write = async (command: string, args?: Record<string, unknown>): Promise<unknown> => {
    if (mode !== 'write') return unsupported();
    return invoke(command, args);
  };
  return {
    Capabilities: async () => { mode = undefined; canProbe = false; canTray = false; const value = capabilities(await invoke('capabilities')); mode = value.readOnly ? 'readonly' : 'write'; canProbe = value.probe === true; canTray = value.tray; return value; },
    Dashboard: async () => { const value = dashboard(await invoke('dashboard')); if (mode && value.scopes.length !== (mode === 'readonly' ? 2 : 3)) return invalid(); return value; },
    AppVersion: async () => { const value = await invoke('app_version'); if (typeof value !== 'string' || !value) return invalid(); return value; },
    TerminalCommand: async settings => { const value = await invoke('terminal_command', { settings }); if (typeof value !== 'string' || !value) return invalid(); return value; },
    SaveSettings: async settings => { const value = await write('save_settings', { settings }); if (value !== null) return invalid(); },
    Apply: async (ids, enabled, settings) => report(await write('apply', { ids, enabled, settings })),
    ListSnapshots: async () => snapshots(await write('list_snapshots')),
    Restore: async id => report(await write('restore', { id })),
    TestHTTPProxy: async settings => { if (!canProbe) return unsupported(); const http = settings.http; return probe(await invoke('test_http_proxy', { settings }), http); },
    GetPrefs: async () => { if (!canTray) return unsupported(); return preferences(await invoke('get_prefs')); },
    SetPrefs: async p => { if (!canTray) return unsupported(); const value = await invoke('set_prefs', { p }); if (value !== null) return invalid(); },
    SetTrayState: async on => { if (!canTray) return unsupported(); const value = await invoke('set_tray_state', { on }); if (value !== null) return invalid(); },
    CheckUpdate: unsupported, InstallUpdate: unsupported,
    DetectProxy: unsupported, DetectMode: unsupported, TrafficHistory: unsupported, Traffic: unsupported,
    ListApps: unsupported, SaveApp: unsupported, DeleteApp: unsupported, StartApp: unsupported, PickExecutable: unsupported,
    ListRunningPrograms: unsupported, ImportRunning: unsupported, AppTree: unsupported, PrepareRestart: unsupported,
    PrepareStop: unsupported, ExecuteProcessPlan: unsupported,
  };
}
