import { invoke, isTauri } from '@tauri-apps/api/core';
import { createTauriBackend } from './tauri-api';

export interface Value { exists: boolean; items: string[] | null; kind?: string }
export interface Capabilities { platform: 'windows' | 'darwin'; scopes: string[]; apps: boolean; traffic: boolean; tray: boolean; autoUpdate: boolean; autoDetect: boolean; terminal: 'powershell' | 'posix'; readOnly?: boolean; snapshots?: boolean; probe?: boolean }
export interface ScopeState { id: string; readable: boolean; enabled: boolean; summary?: string; target?: string; error?: string; values: Record<string, Value> | null }
export interface Settings { http: string; socks: string; preset: string; networkService?: string }
export interface NetworkService { id: string; name: string; enabled: boolean }
export interface Dashboard { scopes: ScopeState[]; settings: Settings; networkServices: NetworkService[]; httpReachable: boolean; socksReachable: boolean; reachabilityChecked?: boolean; updatedAt: string; dataDir: string }
export interface Result { scope: string; success: boolean; message: string }
export interface Report { backup: string; results: Result[] }
export interface Snapshot { id: string; createdAt: string; legacy: boolean; platform: string; networkServiceName?: string; compatible: boolean; reason?: string }
export interface ProbeResult { endpoint: string; target: string; success: boolean; message: string; durationMs: number; checkedAt: string }
export interface TrafficLog { id: number; started: string; method: string; target: string; status: string; upload: number; download: number; durationMs: number }
export interface TrafficSession { appId: string; name: string; endpoint: string; upstream: string; started: string; open: boolean; active: number; requests: number; upload: number; download: number; logs: TrafficLog[] }
export interface ModeDecision { mode: string; reason: string; reliable: boolean; fingerprint: string }
export interface DailyTraffic { date: string; appId: string; name: string; upload: number; download: number }
export interface HistoryResult { rows: DailyTraffic[]; warning: string; timezone: string }
export interface ManagedApp { ModeHint?: ModeDecision; Monitor?: boolean; Launch?: { upstream?: Settings; settings: Settings; mode: string; modeReason?: string; startedAt: string }; Id: string; Name: string; Path: string; Arguments: string; Mode: string; PID?: number; ProcessCount?: number }
export interface ProcessNode { pid: number; parentPid: number; birth: string; path: string; name: string; title: string; depth: number }
export interface ProcessTree { nodes: ProcessNode[]; tracked: boolean; note: string }
export interface PlanPreview { token: string; action: string; name: string; nodes: ProcessNode[]; expiresAt: string }
export interface ProcessOutcome { message: string; pid: number; needsForce: boolean; next?: PlanPreview }
export interface DetectedPort { software: string; process: string; pid: number; port: number; http: boolean; socks: boolean; internet: boolean; latencyMs: number }
export interface DetectResult { found: boolean; software: string; http: string; socks: string; internet: boolean; latencyMs: number; message: string; candidates: DetectedPort[] }
export interface Prefs { closeToTray: boolean; autoUpdate: boolean; trayHintShown?: boolean }
export interface UpdateInfo { current: string; latest: string; available: boolean; notes: string; page: string; size: number }
export interface Backend {
  Capabilities(): Promise<Capabilities>;
  TerminalCommand(settings: Settings): Promise<string>;
  AppVersion(): Promise<string>;
  CheckUpdate(): Promise<UpdateInfo>;
  InstallUpdate(): Promise<void>;
  GetPrefs(): Promise<Prefs>;
  SetPrefs(p: Prefs): Promise<void>;
  SetTrayState(on: boolean): Promise<void>;
  DetectProxy(): Promise<DetectResult>;
  DetectMode(path: string): Promise<ModeDecision>;
  TrafficHistory(start: string, end: string): Promise<HistoryResult>;
  Traffic(): Promise<TrafficSession[]>;
  TestHTTPProxy(settings: Settings): Promise<ProbeResult>;
  Dashboard(): Promise<Dashboard>;
  SaveSettings(value: Settings): Promise<void>;
  Apply(ids: string[], enabled: boolean, settings: Settings): Promise<Report>;
  ListSnapshots(): Promise<Snapshot[]>;
  Restore(id: string): Promise<Report>;
  ListApps(): Promise<ManagedApp[]>;
  SaveApp(app: ManagedApp): Promise<string>;
  DeleteApp(id: string): Promise<void>;
  StartApp(id: string, settings: Settings): Promise<number>;
  PickExecutable(): Promise<string>;
  ListRunningPrograms(): Promise<ProcessNode[]>;
  ImportRunning(selected: ProcessNode): Promise<ManagedApp>;
  AppTree(id: string): Promise<ProcessTree>;
  PrepareRestart(selected: ProcessNode, settings: Settings): Promise<PlanPreview>;
  PrepareStop(id: string): Promise<PlanPreview>;
  ExecuteProcessPlan(token: string, force: boolean): Promise<ProcessOutcome>;
}
declare global { interface Window { go?: { main?: { App?: Backend } } } }
const tauri = isTauri();
export const preview = !tauri && !window.go?.main?.App;
const unavailable = async (): Promise<never> => { throw new Error('网页为只读设计预览。请打开桌面版执行真实操作。'); };
const empty = { exists: false, items: null };
const text = (s: string): Value => ({ exists: true, items: [s] });

const nowIso = () => new Date().toISOString();
const todayStr = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};

const sample: Dashboard = {
  scopes: [
    { id: 'windows', readable: true, enabled: true, summary: '系统手动代理已接管 HTTP/HTTPS (:7897)，保留本地绕过项', values: { ProxyEnable: text('1'), ProxyServer: text('http=127.0.0.1:7897;https=127.0.0.1:7897'), ProxyOverride: text('<local>;localhost;127.0.0.1'), AutoConfigURL: empty } },
    { id: 'git', readable: true, enabled: true, target: '~/.gitconfig', values: { 'http.proxy': text('http://127.0.0.1:7897'), 'https.proxy': text('http://127.0.0.1:7897') } },
    { id: 'npm', readable: true, enabled: true, target: '~/.npmrc', values: { proxy: text('http://127.0.0.1:7897/'), 'https-proxy': text('http://127.0.0.1:7897/') } },
    { id: 'environment', readable: true, enabled: false, values: { HTTP_PROXY: empty, HTTPS_PROXY: empty, ALL_PROXY: empty, NO_PROXY: empty } },
  ],
  settings: { http: '127.0.0.1:7897', socks: '127.0.0.1:7898', preset: 'Clash Verge', networkService: 'wifi-en0' },
  networkServices: [
    { id: 'wifi-en0', name: 'Wi-Fi (en0)', enabled: true },
    { id: 'usb-lan', name: 'USB 10/100/1000 LAN', enabled: true },
    { id: 'tb-bridge', name: 'Thunderbolt Bridge', enabled: false },
  ],
  httpReachable: true,
  socksReachable: true,
  reachabilityChecked: true,
  updatedAt: nowIso(),
  dataDir: '~/Library/Application Support/ProxyStudio',
};

let previewTick = 0;
export const api: Backend = tauri ? createTauriBackend(invoke) : window.go?.main?.App ?? {
  Capabilities: async () => ({ platform: 'windows', scopes: ['windows', 'git', 'npm', 'environment'], apps: true, traffic: true, tray: true, autoUpdate: true, autoDetect: true, terminal: 'powershell', probe: true, snapshots: true }),
  TerminalCommand: async (s: Settings) => `$env:HTTP_PROXY='http://${s.http}'; $env:HTTPS_PROXY='http://${s.http}'; $env:ALL_PROXY='${s.socks ? 'socks5://' + s.socks : 'http://' + s.http}'; if ($null -eq $env:NO_PROXY) { $env:NO_PROXY='localhost,127.0.0.1,::1' }`,
  AppVersion: async () => 'preview',
  CheckUpdate: async () => location.search.includes('demo-update')
    ? { current: '3.6.2', latest: '3.7.0', available: true, page: 'https://github.com/ayuxinyi/ProxyStudio/releases', size: 12096000, notes: '## 本版更新\n\n- 🪄 **全新 Apple HIG 桌面工作台**：7 大研发代理模块、同心圆角材质与全键盘 `⌘K` 导航\n- 🔐 **自签名 CA 证书信任链注入**：一键连通 Proxyman / mitmproxy / 企业网关 TLS 校验\n- 📁 **项目工作区局部代理**：仅对指定仓库注入 `.git/config` 与 `.npmrc`，零全局污染' }
    : { current: 'preview', latest: '', available: false, notes: '', page: '', size: 0 },
  InstallUpdate: unavailable,
  GetPrefs: async () => ({ closeToTray: true, autoUpdate: true }),
  SetPrefs: async () => {},
  SetTrayState: async () => {},
  DetectProxy: async () => ({
    found: true,
    software: 'Clash Verge',
    http: '127.0.0.1:7897',
    socks: '127.0.0.1:7898',
    internet: true,
    latencyMs: 28,
    message: '已嗅探到本机 Clash Verge (Mihomo) 正在监听 127.0.0.1:7897 · 外网连通 28ms',
    candidates: [
      { software: 'Clash Verge', process: 'verge-mihomo', pid: 18420, port: 7897, http: true, socks: true, internet: true, latencyMs: 28 },
      { software: 'Sing-box', process: 'sing-box', pid: 21904, port: 20808, http: true, socks: true, internet: true, latencyMs: 41 },
      { software: 'Proxyman', process: 'Proxyman', pid: 24510, port: 9090, http: true, socks: false, internet: true, latencyMs: 35 },
    ],
  }),
  DetectMode: async (p: string) => ({
    mode: /code|cursor|antigravity|claude/i.test(p) ? 'Electron' : 'Env',
    reason: '已识别 Electron 架构：启动时自动双注入 --proxy-server 与 NODE_USE_ENV_PROXY=1 环境变量',
    reliable: true,
    fingerprint: 'electron-asar',
  }),
  TrafficHistory: async () => ({
    rows: [
      { date: todayStr(), appId: 'preview-antigravity', name: 'Antigravity', upload: 18_420_000, download: 438_200_000 },
      { date: todayStr(), appId: 'preview-claude', name: 'Claude Desktop', upload: 9_150_000, download: 132_600_000 },
      { date: todayStr(), appId: 'preview-code', name: 'Visual Studio Code', upload: 4_800_000, download: 86_400_000 },
    ],
    warning: '',
    timezone: '本地时间',
  }),
  Traffic: async () => {
    previewTick++;
    const dlBoost = previewTick * 2_450_000;
    const ulBoost = previewTick * 380_000;
    return [
      {
        appId: 'preview-antigravity',
        name: 'Antigravity',
        endpoint: '127.0.0.1:59102',
        upstream: '127.0.0.1:7897',
        started: new Date(Date.now() - 3600_000).toISOString(),
        open: true,
        active: 4,
        requests: 128 + previewTick,
        upload: 18_420_000 + ulBoost,
        download: 438_200_000 + dlBoost,
        logs: [
          { id: 1, started: nowIso(), method: 'CONNECT', target: 'cloudaicompanion.googleapis.com:443', status: '200 OK', upload: 65_536, download: 2_480_000, durationMs: 82 },
          { id: 2, started: new Date(Date.now() - 6000).toISOString(), method: 'CONNECT', target: 'api.anthropic.com:443', status: '200 OK', upload: 49_152, download: 1_140_000, durationMs: 118 },
          { id: 3, started: new Date(Date.now() - 15000).toISOString(), method: 'CONNECT', target: 'github.com:443', status: '200 OK', upload: 31_744, download: 860_000, durationMs: 64 },
          { id: 4, started: new Date(Date.now() - 24000).toISOString(), method: 'CONNECT', target: 'index.crates.io:443', status: '200 OK', upload: 19_200, download: 4_620_000, durationMs: 74 },
        ],
      },
    ];
  },
  TestHTTPProxy: async (s: Settings) => ({
    endpoint: `http://${s.http}`,
    target: 'https://www.gstatic.com/generate_204',
    success: true,
    message: '测试目标返回 HTTP 204',
    durationMs: 36,
    checkedAt: nowIso(),
  }),
  Dashboard: async () => structuredClone(sample),
  ListSnapshots: async () => [
    { id: '20261213-024615.json', createdAt: new Date(Date.now() - 600_000).toISOString(), legacy: false, platform: 'windows', networkServiceName: 'Wi-Fi (en0)', compatible: true },
    { id: '20261212-221000.json', createdAt: new Date(Date.now() - 18000_000).toISOString(), legacy: false, platform: 'windows', networkServiceName: 'USB 10/100/1000 LAN', compatible: true },
    { id: '20261211-180000.json', createdAt: new Date(Date.now() - 86400_000).toISOString(), legacy: false, platform: 'darwin', compatible: false, reason: '跨平台快照（macOS 备份不可在 Windows 还原）' },
  ],
  ListApps: async () => [
    { Id: 'preview-antigravity', Name: 'Antigravity', Path: '/Applications/Antigravity.app', Arguments: '', Mode: 'Electron', Monitor: true, PID: 48210, ProcessCount: 4, Launch: { settings: sample.settings, mode: 'Electron', startedAt: new Date(Date.now() - 3600_000).toISOString() } },
    { Id: 'preview-claude', Name: 'Claude Desktop', Path: '/Applications/Claude.app', Arguments: '', Mode: 'Electron', Monitor: true, PID: 52110, ProcessCount: 3, Launch: { settings: sample.settings, mode: 'Electron', startedAt: new Date(Date.now() - 2400_000).toISOString() } },
    { Id: 'preview-code', Name: 'Visual Studio Code', Path: 'Code.exe', Arguments: '', Mode: 'Electron', Monitor: false },
    { Id: 'preview-shell', Name: 'PowerShell', Path: 'powershell.exe', Arguments: '-NoExit', Mode: 'Env', Monitor: false },
  ],
  SaveSettings: unavailable,
  Apply: unavailable,
  Restore: unavailable,
  SaveApp: unavailable,
  DeleteApp: unavailable,
  StartApp: unavailable,
  PickExecutable: unavailable,
  ListRunningPrograms: async () => [
    { pid: 31904, parentPid: 1, birth: '1', path: '/Applications/Cursor.app/Contents/MacOS/Cursor', name: 'Cursor', title: 'ProxyStudio — Cursor (未带代理直接启动)', depth: 0 },
    { pid: 1200, parentPid: 100, birth: '2', path: 'C:\\Apps\\Code.exe', name: 'Visual Studio Code', title: '项目工作区', depth: 0 },
    { pid: 44120, parentPid: 100, birth: '3', path: '/Applications/Warp.app/Contents/MacOS/stable', name: 'Warp Terminal', title: 'zsh — ~/Desktop/ProxyStudio', depth: 0 },
  ],
  ImportRunning: unavailable,
  AppTree: async (id: string) => ({
    tracked: true,
    note: '桌面沙箱正在追踪主进程及全部衍生子进程（含 OAuth Helper 与 Language Server）。',
    nodes: id === 'preview-antigravity'
      ? [
          { pid: 48210, parentPid: 1, birth: '10', path: '/Applications/Antigravity.app', name: 'Antigravity (Main Browser)', title: '--proxy-server=http://127.0.0.1:7897', depth: 0 },
          { pid: 48219, parentPid: 48210, birth: '11', path: '/Applications/Antigravity.app', name: 'Antigravity Helper (Network)', title: 'HTTP_PROXY + NODE_USE_ENV_PROXY=1', depth: 1 },
          { pid: 48244, parentPid: 48210, birth: '12', path: '/Applications/Antigravity.app', name: 'language_server_arm64', title: 'HTTPS_PROXY=http://127.0.0.1:7897', depth: 1 },
        ]
      : [],
  }),
  PrepareRestart: unavailable,
  PrepareStop: unavailable,
  ExecuteProcessPlan: unavailable,
};
