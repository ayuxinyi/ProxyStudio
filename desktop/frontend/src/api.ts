import { invoke, isTauri } from '@tauri-apps/api/core';
import { createTauriBackend } from './tauri-api';

export interface Value { exists: boolean; items: string[] | null; kind?: string }
export interface Capabilities { platform: 'windows' | 'darwin'; scopes: string[]; apps: boolean; traffic: boolean; tray: boolean; autoUpdate: boolean; autoDetect: boolean; terminal: 'powershell' | 'posix'; readOnly?: boolean; snapshots?: boolean; probe?: boolean }
export interface ScopeState { id: string; readable: boolean; enabled: boolean; summary?: string; error?: string; values: Record<string, Value> | null }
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
 TrafficHistory(start:string,end:string): Promise<HistoryResult>;
 Traffic(): Promise<TrafficSession[]>;
  TestHTTPProxy(settings: Settings): Promise<ProbeResult>;
  Dashboard(): Promise<Dashboard>; SaveSettings(value: Settings): Promise<void>;
  Apply(ids: string[], enabled: boolean, settings: Settings): Promise<Report>;
  ListSnapshots(): Promise<Snapshot[]>; Restore(id: string): Promise<Report>;
  ListApps(): Promise<ManagedApp[]>; SaveApp(app: ManagedApp): Promise<string>;
  DeleteApp(id: string): Promise<void>; StartApp(id: string, settings: Settings): Promise<number>;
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
const sample: Dashboard = {
  scopes: [
    { id: 'windows', readable: true, enabled: true, values: { ProxyEnable: text('1'), ProxyServer: text('http=127.0.0.1:7897;https=127.0.0.1:7897'), ProxyOverride: text('<local>;localhost;127.0.0.1'), AutoConfigURL: empty } },
    { id: 'environment', readable: true, enabled: false, values: { HTTP_PROXY: empty, HTTPS_PROXY: empty, ALL_PROXY: empty, NO_PROXY: empty } },
    { id: 'git', readable: true, enabled: true, values: { 'http.proxy': text('http://127.0.0.1:7897'), 'https.proxy': text('http://127.0.0.1:7897') } },
    { id: 'npm', readable: true, enabled: false, values: { proxy: empty, 'https-proxy': empty } },
  ], settings: { http: '127.0.0.1:7897', socks: '127.0.0.1:7898', preset: 'Clash Verge' },
  networkServices: [], httpReachable: true, socksReachable: true, updatedAt: new Date().toISOString(), dataDir: '桌面版自动读取原 data 目录',
};
export const api: Backend = tauri ? createTauriBackend(invoke) : window.go?.main?.App ?? {
  Capabilities: async () => ({ platform: 'windows', scopes: ['windows', 'git', 'npm', 'environment'], apps: true, traffic: true, tray: true, autoUpdate: true, autoDetect: true, terminal: 'powershell' }),
  TerminalCommand: unavailable,
  AppVersion: async () => 'preview',
  CheckUpdate: async () => location.search.includes('demo-update')
    ? { current: '3.6.0', latest: '3.6.1', available: true, page: '', size: 12096000, notes: '## 本版更新\n\n- 🪄 **不用再选「代理方式」**：应用设置里的下拉框去掉了，程序类型自动识别，并显示识别结果\n- 🧩 **识别 Electron 应用**（ChatGPT、Cursor、Antigravity、VS Code 等）：启动时同时加 `--proxy-server` 参数和代理环境变量\n- 🟢 **Node 后台进程也走代理**：启动时带上 `NODE_USE_ENV_PROXY=1`（Node 24+）\n\n## 使用提示\n\n- 启动前要先**完全退出**该应用\n\n## 升级\n\n- 已装 v3.6.0：软件内会自动提示更新' }
    : { current: 'preview', latest: '', available: false, notes: '', page: '', size: 0 },
  InstallUpdate: unavailable,
  GetPrefs: async () => ({ closeToTray: true, autoUpdate: true }),
  SetPrefs: async () => {},
  SetTrayState: async () => {},
  DetectProxy: async () => ({ found: true, software: 'v2rayN', http: '127.0.0.1:7897', socks: '127.0.0.1:7897', internet: true, latencyMs: 180, message: '只读预览：示例识别结果', candidates: [] }),
  DetectMode: async () => ({mode:"Env",reason:"只读预览；桌面版会检测程序特征",reliable:false,fingerprint:""}),
  TrafficHistory: async () => ({rows:[],warning:"",timezone:"本地日期"}),
  Traffic: async () => [],
  TestHTTPProxy: unavailable,
  Dashboard: async () => structuredClone(sample), ListSnapshots: async () => [],
  ListApps: async () => [
    { Id: 'preview-shell', Name: 'PowerShell', Path: 'powershell.exe', Arguments: '-NoExit', Mode: 'Env' },
    { Id: 'preview-code', Name: 'Visual Studio Code', Path: 'Code.exe', Arguments: '', Mode: 'Env' },
  ], SaveSettings: unavailable, Apply: unavailable, Restore: unavailable, SaveApp: unavailable,
  DeleteApp: unavailable, StartApp: unavailable, PickExecutable: unavailable,
  ListRunningPrograms: async () => [
    { pid: 1200, parentPid: 100, birth: '1', path: 'C:\\Apps\\Code.exe', name: 'Visual Studio Code', title: '项目工作区', depth: 0 },
    { pid: 1300, parentPid: 100, birth: '2', path: 'C:\\Apps\\magpie.exe', name: 'magpie', title: 'magpie', depth: 0 },
  ],
  ImportRunning: unavailable, AppTree: async () => ({ nodes: [], tracked: false, note: '只读预览；实际桌面版使用 Windows Job 跟踪后代进程。' }),
  PrepareRestart: unavailable, PrepareStop: unavailable, ExecuteProcessPlan: unavailable,
};
