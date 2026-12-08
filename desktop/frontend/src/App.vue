<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { Activity, CircleHelp, Download, Gift, ArrowDown, ArrowUp, Check, Code2, Copy, Ellipsis, FolderOpen, Globe2, History, Layers3, LoaderCircle, Minus, Monitor, Network, Play, Plus, Power, RefreshCw, Settings, Sparkles, Square, Terminal, TriangleAlert, Undo2, X } from 'lucide-vue-next';
import { api, preview, type Capabilities, type Dashboard, type ManagedApp, type Settings as ProxySettings, type Snapshot, type ScopeState, type Report, type DetectResult, type Prefs, type UpdateInfo, type ProcessNode, type PlanPreview, type TrafficSession, type DailyTraffic } from './api';

/* ---------- Windows 自绘窗口控件；macOS 使用原生标题栏 ---------- */
type WailsRuntime = { WindowMinimise(): void; WindowToggleMaximise(): void; WindowIsMaximised(): Promise<boolean>; Quit(): void; BrowserOpenURL(url: string): void; ClipboardSetText?(text: string): Promise<boolean>; EventsOn(name: string, cb: (data: any) => void): () => void };
const win = (window as unknown as { runtime?: WailsRuntime }).runtime;
const maximised = ref(false);
async function syncMax() { if (win && capabilities.value?.platform === 'windows') try { maximised.value = await win.WindowIsMaximised(); } catch { /* ignore */ } }
function toggleMax() { win?.WindowToggleMaximise(); setTimeout(syncMax, 150); }
function onResize() { void syncMax(); }

/* ---------- 基础状态 ---------- */
type Page = 'proxy' | 'apps' | 'traffic' | 'help';
const initialPage = location.hash.slice(1);
const page = ref<Page>('proxy');
const capabilities = ref<Capabilities>();
const readOnly = computed(() => capabilities.value?.readOnly === true);
const rustWritePilot = computed(() => capabilities.value?.readOnly === false);
const rustTrayPilot = computed(() => capabilities.value?.platform === 'darwin' && capabilities.value.tray && capabilities.value.readOnly !== undefined);
const isMac = computed(() => capabilities.value?.platform === 'darwin');
const dashboard = ref<Dashboard>();
const apps = ref<ManagedApp[]>([]);
const snapshots = ref<Snapshot[]>([]);
const loading = ref(false), working = ref(''), initialized = ref(false);
const busy = computed(() => loading.value || !!working.value);
const draft = reactive<ProxySettings>({ http: '127.0.0.1:7897', socks: '127.0.0.1:7898', preset: 'Clash Verge' });

const presets = computed(() => [
  { name: 'Clash Verge', http: '127.0.0.1:7897', socks: '127.0.0.1:7898' },
  { name: 'Clash', http: '127.0.0.1:7890', socks: '127.0.0.1:7890' },
  ...(!isMac.value ? [{ name: 'v2rayN', http: '127.0.0.1:10809', socks: '127.0.0.1:10808' }] : []),
  { name: 'Sing-box', http: '127.0.0.1:20808', socks: '127.0.0.1:20808' },
]);
const scopeInfo: Record<string, { name: string; hint: string; icon: typeof Globe2 }> = {
  windows: { name: '系统代理', hint: '浏览器和大多数软件', icon: Globe2 },
  system: { name: '系统手动代理', hint: '所选网络服务的手动代理', icon: Globe2 },
  git: { name: 'Git', hint: 'git clone / pull / push', icon: Code2 },
  npm: { name: 'npm', hint: 'npm install', icon: Layers3 },
  environment: { name: '命令行', hint: '需重开终端才生效', icon: Terminal },
};
function scopeMeta(id: string) { return scopeInfo[id] ?? { name: id, hint: '', icon: Network }; }
function scopeHint(s: ScopeState) { return !s.readable ? s.error || '读取失败' : s.summary || scopeMeta(s.id).hint; }
function supportedPage(value: string): Page {
  if (value === 'help' || value === 'proxy') return value;
  if (value === 'apps' && capabilities.value?.apps) return value;
  if (value === 'traffic' && capabilities.value?.traffic) return value;
  return 'proxy';
}

/* ---------- 提示条（带撤销） ---------- */
const notice = ref<{ text: string; error: boolean; undo?: string }>();
let noticeTimer: ReturnType<typeof setTimeout> | undefined;
function notify(text: string, error = false, undo?: string) {
  clearTimeout(noticeTimer); notice.value = { text, error, undo };
  noticeTimer = setTimeout(() => { notice.value = undefined; }, error ? 9000 : undo ? 8000 : 4000);
}
function errText(e: unknown) { return String(e instanceof Error ? e.message : e); }
async function run(tag: string, fn: () => Promise<void>) {
  if (busy.value) return; working.value = tag;
  try { await fn(); } catch (e) { notify(errText(e), true); } finally { working.value = ''; }
}

/* ---------- 读取 ---------- */
async function load(syncSettings = false) {
  const [d, a, s] = await Promise.allSettled([api.Dashboard(), capabilities.value?.apps ? api.ListApps() : Promise.resolve([]), capabilities.value?.snapshots === false ? Promise.resolve([]) : api.ListSnapshots()]);
  if (d.status === 'fulfilled') {
    dashboard.value = d.value;
    if (!initialized.value || syncSettings) { Object.assign(draft, { networkService: undefined }, d.value.settings); initialized.value = true; }
  } else dashboard.value = undefined;
  if (a.status === 'fulfilled') apps.value = a.value;
  if (s.status === 'fulfilled') snapshots.value = s.value;
  const bad = [d, a, s].filter((r): r is PromiseRejectedResult => r.status === 'rejected');
  if (bad.length) notify(bad.map(r => String(r.reason)).join('；'), true);
  return d.status === 'fulfilled';
}
async function refresh() {
  if (busy.value) return; loading.value = true;
  try {
    if (!capabilities.value) {
      capabilities.value = await api.Capabilities();
      favorites.value = readFavorites();
      page.value = supportedPage(initialPage);
      if (initialPage && initialPage !== page.value) history.replaceState(null, '', `${location.pathname}${location.search}#${page.value}`);
    }
    await load(); startPlatformFeatures();
  } catch (e) { notify(errText(e), true); }
  finally { loading.value = false; }
}

/* ---------- 代理开关 ---------- */
function isOn(s?: ScopeState) {
  return s?.readable === true && s.enabled === true;
}
const scopes = computed(() => (capabilities.value?.scopes ?? []).map(id => dashboard.value?.scopes.find(s => s.id === id)).filter((s): s is ScopeState => !!s));
const onScopes = computed(() => scopes.value.filter(isOn).map(s => s.id));
const proxyOn = computed(() => onScopes.value.length > 0);
const favorites = ref<string[]>([]);
function defaultScopes() { return (capabilities.value?.scopes ?? []).filter(id => ['windows', 'system', 'git'].includes(id)); }
function readFavorites() {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem('ps-favorites') || 'null');
    const supported = Array.isArray(saved) ? saved.filter((id): id is string => typeof id === 'string' && !!capabilities.value?.scopes.includes(id)) : [];
    if (supported.length) return [...new Set(supported)];
  } catch { /* 无效或不可用的本地偏好不影响启动。 */ }
  return defaultScopes();
}
watch(onScopes, v => {
  if (!v.length) return; favorites.value = v;
  try { localStorage.setItem('ps-favorites', JSON.stringify(v)); } catch { /* 仍保留本次会话的选择。 */ }
});
const settingsChanged = computed(() => !!dashboard.value && (draft.http !== dashboard.value.settings.http || draft.socks !== dashboard.value.settings.socks || draft.preset !== dashboard.value.settings.preset || (draft.networkService || '') !== (dashboard.value.settings.networkService || '')));

function reportOutcome(report: Report, success: string, refreshed: boolean) {
  const results = report.results ?? [], backup = report.backup || undefined;
  if (!results.length) { notify('操作未完成：没有返回处理结果，请刷新状态后检查', true, backup); return; }
  const failed = results.filter(r => r.success !== true);
  if (failed.length) { notify(`未完成：${failed.map(r => `${scopeMeta(r.scope).name} · ${r.message}`).join('；')}`, true, backup); return; }
  notify(refreshed ? success : `${success}；状态刷新失败，请刷新后检查`, !refreshed, backup);
}

async function applyScopes(ids: string[], enabled: boolean) {
  if (readOnly.value) throw new Error('当前入口仅支持只读操作');
  const supported = ids.filter(id => capabilities.value?.scopes.includes(id));
  if (!supported.length) throw new Error('请先选择可用的代理范围');
  if (settingsChanged.value) await api.SaveSettings({ ...draft });
  const report = await api.Apply(supported, enabled, { ...draft });
  const refreshed = await load(true);
  reportOutcome(report, enabled ? `已开启：${supported.map(i => scopeMeta(i).name).join('、')}${supported.includes('environment') ? '。已打开的终端需关掉重开才生效' : ''}` : `已关闭：${supported.map(i => scopeMeta(i).name).join('、')}`, refreshed);
}
function toggleMaster() {
  if (readOnly.value) return;
  if (!dashboard.value) { notify('请先刷新代理状态', true); return; }
  void run('master', async () => {
    if (proxyOn.value) await applyScopes(onScopes.value, false);
    else await applyScopes(favorites.value.length ? favorites.value : defaultScopes(), true);
  });
}
function toggleScope(s: ScopeState) {
  if (readOnly.value || !s.readable || !dashboard.value) return;
  void run(s.id, async () => { await applyScopes([s.id], !isOn(s)); });
}
function undo(backup: string) {
  if (readOnly.value) return;
  notice.value = undefined;
  void run('backup-info', async () => {
    let snapshot = snapshots.value.find(s => s.id === backup);
    if (!snapshot) { snapshots.value = await api.ListSnapshots(); snapshot = snapshots.value.find(s => s.id === backup); }
    if (!snapshot) throw new Error('没有找到该备份，请在「备份与恢复」中检查');
    requestRestore(snapshot, true);
  });
}
function choosePreset(p: { name: string; http: string; socks: string }) { Object.assign(draft, { http: p.http, socks: p.socks, preset: p.name }); }
function saveAddress() {
  if (readOnly.value) return;
  void run('save', async () => {
    if (proxyOn.value) await applyScopes(onScopes.value, true);
    else {
      await api.SaveSettings({ ...draft });
      const refreshed = await load(true); notify(refreshed ? '代理地址已保存' : '代理地址已保存；状态刷新失败，请重试', !refreshed);
    }
  });
}
function selectNetworkService(event: Event) {
  const select = event.target as HTMLSelectElement, id = select.value;
  if (readOnly.value || busy.value || id === draft.networkService) return;
  const name = dashboard.value?.networkServices.find(s => s.id === id)?.name || '所选网络服务';
  void run('network-service', async () => {
    try {
      const settings = { ...draft, networkService: id };
      await api.SaveSettings(settings);
      Object.assign(draft, settings);
      // 保存成功后清空旧服务状态，刷新失败时也不能继续操作旧服务。
      dashboard.value = undefined;
      const refreshed = await load(true);
      if (refreshed) notify(`已切换到 ${name}，代理地址已保存`);
    } finally { select.value = draft.networkService || ''; }
  });
}
/* 自动识别：按「谁在监听端口」识别代理软件，而不是按端口号猜 */
const detecting = ref(false), probeText = ref<{ ok: boolean; text: string }>();
const detected = ref<DetectResult>();
// 只在 HTTP 端口不一致时提示；SOCKS 只是附带信息
const detectedDiffers = computed(() => !!detected.value?.found && detected.value.http !== draft.http);
const heroTitle = computed(() => {
  if (!dashboard.value) return loading.value ? '正在读取…' : '状态读取失败';
  if (scopes.value.some(s => !s.readable)) return '部分状态无法读取';
  if (readOnly.value) return proxyOn.value ? '已检测到代理配置' : '未检测到代理配置';
  if (isMac.value) return proxyOn.value ? '手动代理已开启' : '手动代理已关闭';
  return proxyOn.value ? '代理已开启' : '代理已关闭';
});
const heroSubtitle = computed(() => {
  if (!dashboard.value) return loading.value ? '正在读取代理配置' : '点击右上角刷新重试';
  if (scopes.value.some(s => !s.readable)) return '请检查代理卡片中的错误提示';
  if (readOnly.value) return 'Git / npm 当前用户配置 · 只读';
  if (!proxyOn.value) return '点一下按钮开启';
  if (isMac.value) return `已开启：${onScopes.value.map(id => scopeMeta(id).name).join('、')}`;
  const software = detected.value?.found && detected.value.http === dashboard.value.settings.http ? `${detected.value.software} · ` : '';
  return `正在使用 ${software}${dashboard.value.settings.http}`;
});
function useDetected() {
  const d = detected.value; if (!d?.found) return;
  Object.assign(draft, { http: d.http, socks: d.socks || '', preset: d.software });
}
async function autoDetect(silent = false) {
  if (!capabilities.value?.autoDetect || detecting.value) return; detecting.value = true; if (!silent) probeText.value = undefined;
  try {
    const d = await api.DetectProxy(); detected.value = d;
    if (silent) return;
    if (d.found) useDetected();
    probeText.value = { ok: d.found && d.internet, text: d.message };
  } catch (e) { if (!silent) probeText.value = { ok: false, text: errText(e) }; }
  finally { detecting.value = false; }
}
const presetNames = computed(() => presets.value.map(p => p.name));
function testCurrent() {
  if (!capabilities.value || capabilities.value.probe === false) return;
  if (busy.value || detecting.value) return; detecting.value = true; probeText.value = undefined;
  api.TestHTTPProxy({ ...draft })
    .then(r => { probeText.value = { ok: r.success, text: r.success ? `可以上网 · ${r.durationMs} ms` : `连不上：${r.message}` }; })
    .catch(e => { probeText.value = { ok: false, text: errText(e) }; })
    .finally(() => { detecting.value = false; });
}
async function copyCommand() {
  if (!capabilities.value) return;
  void run('copy', async () => {
    const command = await api.TerminalCommand({ ...draft });
    if (!command) throw new Error('没有生成可用的终端命令');
    try {
      if (win?.ClipboardSetText) {
        if (!await win.ClipboardSetText(command)) throw new Error('copy failed');
      } else await navigator.clipboard.writeText(command);
    } catch { throw new Error('剪贴板不可用'); }
    notify(`已复制，粘贴到 ${capabilities.value?.terminal === 'posix' ? 'zsh / bash' : 'PowerShell'} 即可，仅当前终端会话生效`);
  });
}

/* ---------- 应用 ---------- */
const menuFor = ref(''), editor = ref<ManagedApp>(), launchingId = ref('');
const runningPicker = ref(false), runningPrograms = ref<ProcessNode[]>([]), runningSearch = ref('');
const processPlan = ref<{ preview: PlanPreview; force: boolean; message?: string }>();
const filteredPrograms = computed(() => runningPrograms.value.filter(p => `${p.name} ${p.title} ${p.path}`.toLowerCase().includes(runningSearch.value.toLowerCase())));
const confirmDelete = ref<ManagedApp>();
const showBackups = ref(false);
const confirmRestore = ref<{ snapshot: Snapshot; undo: boolean }>();
const anyDialog = computed(() => !!(editor.value || runningPicker.value || processPlan.value || confirmDelete.value || confirmRestore.value || showBackups.value || showSettings.value || showUpdate.value));

function addApp() {
  if (!capabilities.value?.apps) return;
  void run('add', async () => {
    const path = await api.PickExecutable(); if (!path) return;
    const name = path.split(/[\\/]/).pop()?.replace(/\.exe$/i, '') ?? '应用';
    await api.SaveApp({ Id: '', Name: name, Path: path, Arguments: '', Mode: 'Auto' });
    apps.value = await api.ListApps(); notify(`已添加 ${name}，点「启动」即可带代理打开`);
  });
}
function startApp(app: ManagedApp) {
  if (!capabilities.value?.apps) return;
  void run('start', async () => {
    launchingId.value = app.Id;
    try { await api.StartApp(app.Id, { ...draft }); apps.value = await api.ListApps(); notify(`${app.Name} 已带代理启动`); }
    finally { launchingId.value = ''; }
  });
}
function stopApp(app: ManagedApp) { if (capabilities.value?.apps) void run('stop', async () => { processPlan.value = { preview: await api.PrepareStop(app.Id), force: false }; }); }
function executePlan() {
  const cur = processPlan.value; if (!cur || !capabilities.value?.apps) return;
  void run('plan', async () => {
    const out = await api.ExecuteProcessPlan(cur.preview.token, cur.force);
    if (out.needsForce && out.next) processPlan.value = { preview: out.next, force: true, message: out.message };
    else { processPlan.value = undefined; notify(out.message); }
    apps.value = await api.ListApps();
  });
}
function openRunning() {
  if (!capabilities.value?.apps) return;
  runningPicker.value = true; runningSearch.value = '';
  void run('running', async () => { runningPrograms.value = await api.ListRunningPrograms(); });
}
function importRunning(node: ProcessNode, restart: boolean) {
  if (!capabilities.value?.apps) return;
  void run('import', async () => {
    if (restart) { const p = await api.PrepareRestart(node, { ...draft }); runningPicker.value = false; processPlan.value = { preview: p, force: false }; }
    else { await api.ImportRunning(node); runningPicker.value = false; notify(`已添加 ${node.name}`); }
    apps.value = await api.ListApps();
  });
}
function editApp(app: ManagedApp) { if (capabilities.value?.apps) { menuFor.value = ''; editor.value = { ...app }; } }
async function pickForEditor() {
  if (!capabilities.value?.apps) return;
  try { const p = await api.PickExecutable(); if (p && editor.value) editor.value.Path = p; } catch (e) { notify(errText(e), true); }
}
// 代理方式不再让用户选：一律自动识别，并把所有无害的代理设置都带上
const kindLabels: Record<string, string> = {
  Electron: '桌面应用（ChatGPT / Cursor / VS Code 这类），主界面、内置浏览器和后台进程都会走代理',
  Chromium: '浏览器，整个浏览器都会走代理',
  WebView2: '内嵌网页的桌面应用，网页部分和程序本身都会走代理',
  Env: '普通程序 / 命令行工具，会带上代理环境变量',
};
const detectedKind = ref<string>(), kindDetecting = ref(false);
const kindText = computed(() => !editor.value?.Path ? '选好程序后会自动识别类型，无需设置' : kindDetecting.value ? '正在识别程序类型…' : detectedKind.value ? '已自动识别：' + (kindLabels[detectedKind.value] ?? detectedKind.value) : '会自动选择合适的代理方式');
let kindTimer: ReturnType<typeof setTimeout> | undefined;
watch(() => editor.value?.Path, path => {
  clearTimeout(kindTimer); detectedKind.value = undefined;
  if (!path || !capabilities.value?.apps) return;
  kindTimer = setTimeout(async () => {
    kindDetecting.value = true;
    try { const d = await api.DetectMode(path); if (editor.value?.Path === path) detectedKind.value = d.mode; } catch { /* 识别失败时启动时再判断 */ }
    finally { kindDetecting.value = false; }
  }, 300);
});
function saveEditor() {
  const v = editor.value; if (!v || !capabilities.value?.apps) return;
  void run('save-app', async () => { await api.SaveApp({ ...v, Mode: 'Auto' }); editor.value = undefined; apps.value = await api.ListApps(); notify('已保存，下次启动生效'); });
}
function deleteApp() {
  const app = confirmDelete.value; if (!app || !capabilities.value?.apps) return;
  void run('delete', async () => { await api.DeleteApp(app.Id); confirmDelete.value = undefined; apps.value = await api.ListApps(); notify(`已移除 ${app.Name}`); });
}
function platformName(platform: string) { return platform === 'darwin' ? 'macOS' : platform === 'windows' ? 'Windows' : platform || '未知平台'; }
function snapshotTarget(s: Snapshot) { return `${platformName(s.platform)}${s.networkServiceName ? ` · ${s.networkServiceName}` : ''}`; }
function requestRestore(snapshot: Snapshot, undo = false) {
  if (readOnly.value) return;
  if (snapshot.legacy || !snapshot.compatible) { notify(snapshot.reason || '该备份与当前平台不兼容，无法恢复', true); return; }
  showBackups.value = false; confirmRestore.value = { snapshot, undo };
}
function restore(snapshot: Snapshot) { if (!busy.value) requestRestore(snapshot); }
function executeRestore() {
  if (readOnly.value) return;
  const current = confirmRestore.value; if (!current) return;
  void run('restore', async () => {
    const report = await api.Restore(current.snapshot.id);
    confirmRestore.value = undefined;
    const refreshed = await load(true);
    const target = current.snapshot.networkServiceName ? `（${snapshotTarget(current.snapshot)}）` : '';
    reportOutcome(report, `${current.undo ? '已撤销，恢复到操作前的状态' : '已恢复到该备份'}${target}`, refreshed);
  });
}
function dismiss() {
  if (busy.value) return;
  editor.value = undefined; runningPicker.value = false; processPlan.value = undefined; confirmDelete.value = undefined; confirmRestore.value = undefined; showBackups.value = false; showSettings.value = false; if (!installing.value) showUpdate.value = false;
}

/* ---------- 流量 ---------- */
const traffic = ref<TrafficSession[]>([]);
const speed = reactive({ up: 0, down: 0 });
let previous = new Map<string, { up: number; down: number; time: number }>(), trafficBusy = false;
async function refreshTraffic() {
  if (!capabilities.value?.traffic || trafficBusy) return; trafficBusy = true;
  try {
    const values = await api.Traffic(), now = Date.now(); let up = 0, down = 0; const next = new Map<string, { up: number; down: number; time: number }>();
    for (const s of values) { const k = s.appId + ':' + s.started, l = previous.get(k); if (l && now > l.time) { up += Math.max(0, s.upload - l.up) * 1000 / (now - l.time); down += Math.max(0, s.download - l.down) * 1000 / (now - l.time); } next.set(k, { up: s.upload, down: s.download, time: now }); }
    previous = next; traffic.value = values; speed.up = up; speed.down = down;
  } catch { speed.up = 0; speed.down = 0; } finally { trafficBusy = false; }
}
function dayKey(d: Date) { return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; }
const range = ref<'today' | 'week' | 'month'>('today');
const dailyRows = ref<DailyTraffic[]>([]), historyWarning = ref('');
async function refreshHistory() {
  if (!capabilities.value?.traffic) return;
  const now = new Date(), end = dayKey(now); let start = end;
  if (range.value === 'week') { const d = new Date(); d.setDate(d.getDate() - 6); start = dayKey(d); }
  if (range.value === 'month') start = end.slice(0, 7) + '-01';
  try { const r = await api.TrafficHistory(start, end); dailyRows.value = r.rows; historyWarning.value = r.warning; }
  catch (e) { dailyRows.value = []; historyWarning.value = errText(e); }
}
watch(range, () => void refreshHistory());
watch(page, v => {
  const supported = supportedPage(v);
  if (supported !== v) { page.value = supported; return; }
  if (v === 'traffic') void refreshHistory();
});
const ranking = computed(() => {
  const m = new Map<string, { id: string; name: string; up: number; down: number }>();
  for (const r of dailyRows.value) { const v = m.get(r.appId) ?? { id: r.appId, name: r.name, up: 0, down: 0 }; v.up += r.upload; v.down += r.download; m.set(r.appId, v); }
  return [...m.values()].sort((a, b) => (b.up + b.down) - (a.up + a.down));
});
const total = computed(() => ranking.value.reduce((t, r) => t + r.up + r.down, 0));
const liveOpen = computed(() => traffic.value.some(s => s.open));
const recentLogs = computed(() => traffic.value.flatMap(s => s.logs.map(l => ({ ...l, app: s.name, key: s.appId + s.started + l.id }))).sort((a, b) => Date.parse(b.started) - Date.parse(a.started)).slice(0, 50));
function bytes(n: number) { if (n >= 1073741824) return `${(n / 1073741824).toFixed(2)} GB`; if (n >= 1048576) return `${(n / 1048576).toFixed(1)} MB`; if (n >= 1024) return `${(n / 1024).toFixed(0)} KB`; return `${n.toFixed(0)} B`; }
function date(v?: string) { return v ? new Date(v).toLocaleString('zh-CN', { hour12: false, month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : '—'; }

/* ---------- 设置 / 自动更新 / 托盘 ---------- */
const appVersion = ref('');
const prefs = reactive<Prefs>({ closeToTray: true, autoUpdate: true });
const confirmedPrefs = ref<Prefs>(), savingPrefs = ref(false);
const showSettings = ref(false), showUpdate = ref(false);
const update = ref<UpdateInfo>(), checking = ref(false), checkText = ref<{ ok: boolean; text: string }>();
const installing = ref(false), progress = ref<{ done: number; total: number }>(), updateError = ref('');
/* 把发布说明的简单 Markdown（## 标题、- 列表、**粗体**、`代码`）转成结构化数据渲染，不用 v-html */
type Seg = { t: string; b?: boolean; c?: boolean };
type NoteSection = { title: string; items: Seg[][] };
function inlineSegs(s: string): Seg[] {
  return s.split(/(\*\*[^*]+\*\*|`[^`]+`)/).filter(Boolean).map(p =>
    p.startsWith('**') && p.endsWith('**') && p.length > 4 ? { t: p.slice(2, -2), b: true }
      : p.startsWith('`') && p.endsWith('`') && p.length > 2 ? { t: p.slice(1, -1), c: true } : { t: p });
}
const noteSections = computed<NoteSection[]>(() => {
  const out: NoteSection[] = []; let cur: NoteSection | undefined;
  for (const raw of (update.value?.notes ?? '').split('\n')) {
    const line = raw.trim(); if (!line) continue;
    const h = line.match(/^#{1,6}\s+(.*)$/);
    if (h) { cur = { title: h[1], items: [] }; out.push(cur); continue; }
    if (!cur) { cur = { title: '', items: [] }; out.push(cur); }
    cur.items.push(inlineSegs(line.replace(/^[-*+]\s+/, '')));
  }
  return out.filter(s => s.items.length);
});
const mainNotes = computed(() => noteSections.value.find(s => s.title.includes('更新')) ?? noteSections.value[0]);
const otherNotes = computed(() => noteSections.value.filter(s => s !== mainNotes.value));
const progressPct = computed(() => progress.value && progress.value.total > 0 ? Math.min(100, Math.round(progress.value.done / progress.value.total * 100)) : 0);
async function savePrefs() {
  if (!(capabilities.value?.tray || capabilities.value?.autoUpdate) || savingPrefs.value || !confirmedPrefs.value) return;
  const next = { ...prefs }; savingPrefs.value = true;
  try { await api.SetPrefs(next); confirmedPrefs.value = next; }
  catch (e) { Object.assign(prefs, confirmedPrefs.value); notify(errText(e), true); }
  finally { savingPrefs.value = false; }
}
async function checkUpdate(silent = false) {
  if (!capabilities.value?.autoUpdate || checking.value) return; checking.value = true; if (!silent) checkText.value = undefined;
  try {
    const u = await api.CheckUpdate(); update.value = u;
    if (!silent) checkText.value = u.available ? { ok: true, text: `发现新版本 v${u.latest}` } : { ok: true, text: `已是最新版本（v${u.current}）` };
    // 手动检查：直接弹出；启动自动检查：除非这个版本 24 小时内点过「以后再说」，也自动弹出
    if (u.available && (!silent || !snoozed(u.latest)) && !anyDialog.value) { showSettings.value = false; showUpdate.value = true; }
  } catch (e) { if (!silent) checkText.value = { ok: false, text: errText(e) }; }
  finally { checking.value = false; }
}
function openPage(url: string) { if (win) win.BrowserOpenURL(url); else window.open(url, '_blank'); }
const SNOOZE_KEY = 'ps-update-snooze';
function snoozed(ver: string) {
  try { const s = JSON.parse(localStorage.getItem(SNOOZE_KEY) || 'null'); return s?.ver === ver && Date.now() - s.at < 24 * 3600 * 1000; } catch { return false; }
}
function laterUpdate() {
  if (update.value) localStorage.setItem(SNOOZE_KEY, JSON.stringify({ ver: update.value.latest, at: Date.now() }));
  showUpdate.value = false;
}
function installUpdate() {
  if (!capabilities.value?.autoUpdate) return;
  installing.value = true; updateError.value = ''; progress.value = undefined;
  api.InstallUpdate().catch(e => { updateError.value = errText(e); installing.value = false; });
}
watch([proxyOn, () => capabilities.value?.tray], ([on, tray]) => { if (tray) void api.SetTrayState(on).catch(() => undefined); });
let updateTimer: ReturnType<typeof setInterval> | undefined;
let updateStartupTimer: ReturnType<typeof setTimeout> | undefined;
const offEvents: (() => void)[] = [];

/* ---------- 生命周期 ---------- */
let timer: ReturnType<typeof setInterval> | undefined, tick = 0;
let featuresStarted = false, disposed = false;
function onKey(e: KeyboardEvent) { if (e.key === 'Escape') { menuFor.value = ''; if (anyDialog.value) dismiss(); } }
function onClick() { menuFor.value = ''; }
function startPlatformFeatures() {
  const caps = capabilities.value;
  if (!caps || featuresStarted || disposed) return; featuresStarted = true;
  void syncMax();
  void api.AppVersion().then(v => { appVersion.value = v; }).catch(() => undefined);
  if (caps.autoDetect) void autoDetect(true);
  if (caps.tray || caps.autoUpdate) {
    void api.GetPrefs().then(p => {
      Object.assign(prefs, { closeToTray: p.closeToTray, autoUpdate: p.autoUpdate });
      confirmedPrefs.value = { ...p };
      if (caps.autoUpdate && p.autoUpdate && !disposed) updateStartupTimer = setTimeout(() => void checkUpdate(true), 1500);
    }).catch(() => undefined);
  }
  if (caps.autoUpdate) updateTimer = setInterval(() => { if (prefs.autoUpdate && !update.value?.available) void checkUpdate(true); }, 6 * 3600 * 1000);
  if (win) {
    if (caps.tray) offEvents.push(win.EventsOn('tray:toggle-proxy', () => toggleMaster()));
    if (caps.autoUpdate) offEvents.push(win.EventsOn('update:progress', d => { progress.value = d; }));
  }
  if (caps.traffic) void refreshTraffic();
  if (caps.apps || caps.traffic) timer = setInterval(async () => {
    tick++; if (caps.traffic) void refreshTraffic();
    if (caps.traffic && page.value === 'traffic' && tick % 5 === 0) void refreshHistory();
    if (caps.apps && page.value === 'apps' && tick % 3 === 0 && !busy.value) { try { apps.value = await api.ListApps(); } catch { /* ignore */ } }
  }, 2000);
}
onMounted(() => {
  document.addEventListener('keydown', onKey); document.addEventListener('click', onClick); window.addEventListener('resize', onResize);
  void refresh();
});
onUnmounted(() => { disposed = true; clearTimeout(updateStartupTimer); clearInterval(updateTimer); offEvents.forEach(off => off()); clearInterval(timer); clearTimeout(noticeTimer); document.removeEventListener('keydown', onKey); document.removeEventListener('click', onClick); window.removeEventListener('resize', onResize); });
</script>

<template>
  <div class="shell" :class="{ mac: isMac }">
    <aside class="sidebar" :inert="anyDialog">
      <div class="brand"><span class="logo"><Network :size="18" /></span>ProxyStudio</div>
      <nav class="side-nav">
        <button :class="{ active: page === 'proxy' }" @click="page = 'proxy'"><Power :size="17" />代理开关<span v-if="proxyOn" class="dot-on" /></button>
        <button v-if="capabilities?.apps" :class="{ active: page === 'apps' }" @click="page = 'apps'"><Monitor :size="17" />应用启动<span v-if="apps.some(a => a.PID)" class="dot-on" /></button>
        <button v-if="capabilities?.traffic" :class="{ active: page === 'traffic' }" @click="page = 'traffic'"><Activity :size="17" />流量统计</button>
      </nav>
      <button v-if="capabilities?.autoUpdate && update?.available" class="update-pill" :title="`发现新版本 v${update.latest}`" @click="showUpdate = true">
        <span class="pill-icon"><Gift :size="15" /></span>
        <span class="pill-text"><strong>有新版本</strong><small>v{{ update.latest }}</small></span>
        <span class="pill-dot" />
      </button>
      <nav class="side-nav bottom">
        <button :class="{ active: page === 'help' }" @click="page = 'help'"><CircleHelp :size="17" />使用说明</button>
        <button v-if="capabilities?.snapshots !== false" :disabled="!capabilities" @click="showBackups = true"><History :size="17" />备份与恢复</button>
        <button :disabled="!capabilities" @click="showSettings = true; checkText = undefined"><Settings :size="17" />{{ rustTrayPilot ? '关于与设置' : isMac ? '关于' : '设置' }}</button>
      </nav>
      <p class="version">v{{ appVersion }}</p>
    </aside>

    <div class="column">
      <header class="titlebar">
        <span class="title" />
        <button class="icon" title="刷新状态" :disabled="busy || !!anyDialog" @click="refresh"><RefreshCw :size="15" :class="{ spin: loading }" /></button>
        <div v-if="win && capabilities?.platform === 'windows'" class="win-controls">
          <button title="最小化" @click="win.WindowMinimise()"><Minus :size="16" /></button>
          <button :title="maximised ? '还原' : '最大化'" @click="toggleMax"><Copy v-if="maximised" :size="13" class="flip" /><Square v-else :size="13" /></button>
          <button class="close" title="关闭" @click="win.Quit()"><X :size="17" /></button>
        </div>
      </header>
      <div v-if="preview" class="preview-bar">网页预览模式 · 示例数据，真实操作请使用桌面版</div>
      <div v-else-if="readOnly" class="preview-bar">Rust 只读阶段 · 查看 Git/npm 配置、手动测试代理和复制终端命令；修改请使用原 Go/Wails 入口<span v-if="rustTrayPilot"> · 菜单栏试用已启用</span></div>
      <div v-else-if="rustWritePilot" class="preview-bar">Rust 写入试用 · 每次修改前备份，恢复时核对原网络服务；Go/Wails 入口继续保留<span v-if="rustTrayPilot"> · 菜单栏试用已启用</span></div>

    <main :inert="anyDialog">
      <!-- ============ 代理 ============ -->
      <section v-if="page === 'proxy'" class="page proxy-page">
        <div class="hero" :class="{ on: proxyOn }">
          <button class="power" :disabled="readOnly || busy || !dashboard" :aria-pressed="proxyOn" @click="toggleMaster">
            <LoaderCircle v-if="working === 'master'" :size="44" class="spin" />
            <Power v-else :size="44" />
          </button>
          <h1>{{ heroTitle }}</h1>
          <p class="hero-sub">{{ heroSubtitle }}</p>
          <p v-if="dashboard?.reachabilityChecked !== false" class="hero-port" :class="{ bad: dashboard && !dashboard.httpReachable }">
            <span class="dot" />{{ !dashboard ? '' : dashboard.httpReachable ? '代理端口可连接' : '代理端口未连接，请检查代理软件和地址' }}
          </p>
        </div>

        <div v-if="isMac && capabilities?.scopes.includes('system')" class="card network-service">
          <label class="field"><span>系统代理的网络服务</span>
            <select :value="draft.networkService || ''" :disabled="busy || !dashboard || !dashboard.networkServices.length" @change="selectNetworkService">
              <option v-if="!draft.networkService" value="" disabled>请选择网络服务</option>
              <option v-for="service in dashboard?.networkServices ?? []" :key="service.id" :value="service.id" :disabled="!service.enabled">{{ service.name }}{{ service.enabled ? '' : '（已停用）' }}</option>
            </select>
          </label>
          <p>切换时会保存当前代理地址，随后读取该服务的代理状态。Git 和 npm 使用全局配置。</p>
        </div>

        <h2 class="label">哪些地方走代理 <small>{{ readOnly ? '只读状态' : '点卡片单独开关' }}</small></h2>
        <div class="scope-grid">
          <button v-for="s in scopes" :key="s.id" class="scope" :class="{ on: isOn(s), broken: !s.readable }" :disabled="readOnly || busy || !s.readable" :title="s.error || (readOnly ? '当前入口仅支持只读操作' : undefined)" @click="toggleScope(s)">
            <span class="scope-icon"><component :is="scopeMeta(s.id).icon" :size="20" /></span>
            <span class="scope-text"><strong>{{ scopeMeta(s.id).name }}</strong><small>{{ scopeHint(s) }}</small></span>
            <LoaderCircle v-if="working === s.id" :size="18" class="spin" />
            <span v-else class="switch" :class="{ on: isOn(s) }"><span /></span>
          </button>
        </div>

        <p v-if="isMac && capabilities?.scopes.includes('system')" class="scope-note">系统开关仅控制所选服务的手动 HTTP、HTTPS 和 SOCKS 代理。开启时暂停 PAC 和自动发现，保留 PAC 地址与绕过规则；恢复备份可还原。已配置认证的系统代理不会改写。应用和终端是否遵循系统代理，取决于各自设置。</p>
        <button class="link" @click="page = 'help'"><CircleHelp :size="14" />{{ isMac ? '系统代理、终端或 Git 不生效？查看使用说明' : '开了还是不生效？命令行、Antigravity 登录不了等问题看这里' }}</button>

        <h2 class="label">代理地址 <small>选你用的代理软件</small></h2>
        <div class="card address">
          <div class="chips">
            <button v-if="draft.preset && !presetNames.includes(draft.preset) && draft.preset !== '自定义'" class="chip active">{{ draft.preset }}</button>
            <button v-for="p in presets" :key="p.name" class="chip" :class="{ active: draft.preset === p.name }" :disabled="busy" @click="choosePreset(p)">{{ p.name }}</button>
            <button v-if="capabilities?.autoDetect" class="chip ghost" :disabled="busy || detecting" @click="autoDetect()"><LoaderCircle v-if="detecting" :size="14" class="spin" /><Sparkles v-else :size="14" />自动识别</button>
          </div>
          <div v-if="detectedDiffers" class="detect-tip">
            <Sparkles :size="15" /><span>检测到 <strong>{{ detected!.software }}</strong> 正在运行，端口 {{ detected!.http }}</span>
            <button class="btn primary" :disabled="busy" @click="useDetected">用它</button>
          </div>
          <div class="addr-row">
            <label><span>HTTP</span><input v-model.trim="draft.http" spellcheck="false" placeholder="127.0.0.1:7897" :disabled="busy" @input="draft.preset = '自定义'"></label>
            <label><span>SOCKS5</span><input v-model.trim="draft.socks" spellcheck="false" placeholder="可不填" :disabled="busy" @input="draft.preset = '自定义'"></label>
            <button v-if="capabilities && capabilities.probe !== false" class="btn" :disabled="busy || detecting || preview" @click="testCurrent">测试</button>
            <button v-if="settingsChanged && !readOnly" class="btn primary" :disabled="busy" @click="saveAddress"><Check :size="15" />{{ proxyOn ? '保存并生效' : '保存' }}</button>
          </div>
          <p v-if="probeText" class="probe" :class="{ bad: !probeText.ok }">{{ probeText.text }}</p>
        </div>

        <button class="link" :disabled="busy || !capabilities || preview" @click="copyCommand"><Copy :size="14" />只想让当前终端走代理？复制{{ capabilities?.terminal === 'posix' ? ' zsh / bash ' : ' PowerShell ' }}命令</button>
      </section>

      <!-- ============ 应用 ============ -->
      <section v-else-if="page === 'apps' && capabilities?.apps" class="page">
        <div class="page-head">
          <div><h1>带代理启动应用</h1><p>不改系统设置，只让这个应用走代理</p></div>
          <div class="row-gap">
            <button class="btn" :disabled="busy" @click="openRunning"><Monitor :size="15" />从正在运行的添加</button>
            <button class="btn primary" :disabled="busy" @click="addApp"><Plus :size="16" />添加应用</button>
          </div>
        </div>
        <div v-if="apps.length" class="app-list">
          <div v-for="app in apps" :key="app.Id" class="app" :class="{ running: !!app.PID }">
            <span class="app-icon">{{ app.Name.slice(0, 1).toUpperCase() }}</span>
            <div class="app-info">
              <strong>{{ app.Name }}</strong>
              <small v-if="app.PID" class="ok"><span class="dot" />运行中 · 已走代理 {{ app.Launch?.upstream?.http ?? app.Launch?.settings.http }}</small>
              <small v-else>未运行</small>
            </div>
            <button v-if="app.PID" class="btn" :disabled="busy" @click="stopApp(app)"><Square :size="13" />停止</button>
            <button v-else class="btn primary" :disabled="busy" @click="startApp(app)"><LoaderCircle v-if="launchingId === app.Id" :size="14" class="spin" /><Play v-else :size="14" />启动</button>
            <div class="menu-wrap" @click.stop>
              <button class="icon" :aria-label="`${app.Name} 更多`" @click="menuFor = menuFor === app.Id ? '' : app.Id"><Ellipsis :size="18" /></button>
              <div v-if="menuFor === app.Id" class="menu">
                <button @click="editApp(app)"><Settings :size="14" />设置</button>
                <button :disabled="!!app.PID" @click="menuFor = ''; confirmDelete = app"><X :size="14" />移除</button>
              </div>
            </div>
          </div>
        </div>
        <div v-else class="empty">
          <Terminal :size="34" />
          <h3>还没有应用</h3>
          <p>添加一个 .exe，以后点「启动」就能让它走代理</p>
          <button class="btn primary" :disabled="busy" @click="addApp"><Plus :size="16" />添加应用</button>
        </div>
      </section>

      <!-- ============ 流量 ============ -->
      <section v-else-if="page === 'traffic' && capabilities?.traffic" class="page">
        <div class="page-head">
          <div><h1>流量统计</h1><p>只统计开启了「统计流量」的应用</p></div>
          <div class="seg">
            <button :class="{ active: range === 'today' }" @click="range = 'today'">今天</button>
            <button :class="{ active: range === 'week' }" @click="range = 'week'">近 7 天</button>
            <button :class="{ active: range === 'month' }" @click="range = 'month'">本月</button>
          </div>
        </div>
        <div class="stats">
          <div class="card stat"><span>总用量</span><strong>{{ bytes(total) }}</strong></div>
          <div class="card stat"><span><ArrowUp :size="13" />实时上传</span><strong>{{ liveOpen ? bytes(speed.up) + '/s' : '—' }}</strong></div>
          <div class="card stat"><span><ArrowDown :size="13" />实时下载</span><strong>{{ liveOpen ? bytes(speed.down) + '/s' : '—' }}</strong></div>
        </div>
        <p v-if="historyWarning" class="warn">{{ historyWarning }}</p>
        <div class="card">
          <div v-for="r in ranking" :key="r.id" class="rank">
            <div class="rank-top"><strong>{{ r.name }}</strong><span>{{ bytes(r.up + r.down) }}</span></div>
            <div class="bar"><span :style="{ width: ((r.up + r.down) / Math.max(1, total) * 100) + '%' }" /></div>
            <small>↑ {{ bytes(r.up) }} · ↓ {{ bytes(r.down) }}</small>
          </div>
          <div v-if="!ranking.length" class="empty small">
            <Activity :size="28" />
            <p>这段时间没有记录。<br>在「应用启动」→ 应用的「⋯ 设置」里打开「统计流量」，重新启动后就有数据了。</p>
            <button class="btn" @click="page = 'apps'">去应用页</button>
          </div>
        </div>
        <details v-if="recentLogs.length" class="more">
          <summary>最近连接（{{ recentLogs.length }}）</summary>
          <div class="logs">
            <div v-for="l in recentLogs" :key="l.key" class="log"><span>{{ date(l.started) }}</span><span>{{ l.app }}</span><span class="target" :title="l.target">{{ l.target }}</span><span>{{ bytes(l.upload + l.download) }}</span></div>
          </div>
        </details>
      </section>

      <!-- ============ 使用说明 ============ -->
      <section v-else class="page help">
        <div class="page-head"><div><h1>使用说明</h1><p>一分钟看懂这个软件能做什么</p></div></div>

        <div class="card help-intro">
          <p><strong>ProxyStudio 本身不提供代理</strong>，它是代理软件的「开关面板」：帮你把代理端口填到系统、Git 和 npm 等配置中。</p>
          <p class="sub">请先打开 {{ isMac ? 'Clash Verge / Clash / sing-box' : 'v2rayN / Clash' }} 并连上节点，再来这里开关。</p>
        </div>

        <h2 class="label">能做什么</h2>
        <div class="feature-grid">
          <div class="card feature"><span class="scope-icon"><Power :size="18" /></span><div><strong>一键开关代理</strong><p>{{ isMac ? '分别控制所选网络服务的系统代理、Git 和 npm。' : '系统代理、Git、npm、命令行，可以全部开，也可以只开其中几个。' }}</p></div></div>
          <div v-if="capabilities?.apps" class="card feature"><span class="scope-icon"><Monitor :size="18" /></span><div><strong>单独给某个软件走代理</strong><p>不改系统设置，只让指定程序（如 Antigravity、Cursor）带着代理启动。</p></div></div>
          <div v-if="capabilities?.autoDetect" class="card feature"><span class="scope-icon"><Sparkles :size="18" /></span><div><strong>自动识别代理软件</strong><p>自动找出正在运行的 v2rayN / Clash 及其端口，不用自己查。</p></div></div>
          <div v-if="isMac" class="card feature"><span class="scope-icon"><Terminal :size="18" /></span><div><strong>给当前终端设置代理</strong><p>复制命令后粘贴到 zsh / bash，仅当前会话生效，保留已有的 NO_PROXY。</p></div></div>
          <div class="card feature"><span class="scope-icon"><Undo2 :size="18" /></span><div><strong>改坏了能撤销</strong><p>每次修改前自动备份，可一键撤销或恢复到任意一次之前的状态。</p></div></div>
        </div>

        <h2 class="label">常见问题</h2>
        <div class="faq">
          <details open>
            <summary>开启代理后，命令行还是不生效？</summary>
            <ul>
              <template v-if="isMac">
                <li>终端工具不一定读取系统代理。请在「代理开关」页复制 zsh / bash 命令，粘贴到需要使用代理的终端。</li>
                <li>命令仅对当前会话及随后从该终端启动的程序生效，不会修改 shell 配置文件。新终端需要重新粘贴。</li>
                <li>已有的 <code>NO_PROXY</code> 会保留；命中的地址仍会直接连接。</li>
              </template>
              <template v-else>
                <li><b>已经打开的终端不会生效</b>：开启「命令行」后，要把终端（包括 VS Code、IDEA 里的终端）<b>完全关掉再重新打开</b>。</li>
                <li>只开「系统代理」对命令行<b>无效</b>，命令行工具一般只认「命令行」这一项（环境变量）。</li>
                <li>不想重开终端：在「代理开关」页底部「复制 PowerShell 命令」，粘贴到当前窗口立即生效。</li>
              </template>
              <li><code>ping</code> 永远不走代理，用它测不出代理是否可用，请用 <code>curl -I https://www.google.com</code>。</li>
            </ul>
          </details>
          <details v-if="capabilities?.apps">
            <summary>Antigravity（反重力）、Cursor、Claude 等登录不了？</summary>
            <ul>
              <li>这类软件很多不读系统代理，要<b>用 ProxyStudio 来启动</b>。小技巧：先正常打开反重力 →「应用启动」→「从正在运行的添加」→ 点「<b>带代理重启</b>」，路径和参数自动读取，它和后台子进程都会走代理，不会漏。</li><li>自己重新启动时，一定要先<b>完全关掉</b>（含托盘图标）。这类软件只允许开一个，旧的还在后台的话代理不会生效。</li>
              <li>登录时会跳到浏览器，浏览器那一步也要能访问 Google，确保「系统代理」是开着的。</li>
              <li>还不行：检查节点地区，Google / Anthropic 的服务<b>不支持香港等地区节点</b>，换成美国、日本、新加坡等节点。</li>
              <li>终极办法：在 v2rayN / Clash 里开启 <b>TUN 模式</b>（虚拟网卡），可让所有程序强制走代理。</li>
            </ul>
          </details>
          <details v-if="isMac">
            <summary>网络服务、PAC 和系统认证代理会怎样处理？</summary>
            <ul>
              <li>系统代理只作用于选中的网络服务，例如 Wi-Fi。切换到其他网络服务后，要选择对应服务查看和设置。</li>
              <li>开启手动 HTTP、HTTPS、SOCKS 代理时，会暂停 PAC 和自动发现，保留 PAC 地址与绕过规则。普通关闭只停用手动代理；要还原操作前的完整设置，请使用备份。</li>
              <li>已配置认证的系统代理不会改写。需要先在系统设置中确认该代理是否仍应保留。</li>
              <li>系统代理不保证所有应用遵循；请同时检查应用自身的代理设置。</li>
            </ul>
          </details>
          <details>
            <summary>Git 还是很慢 / 连不上 GitHub？</summary>
            <ul>
              <li>开启「Git」只对 <code>https://</code> 地址生效；<code>git@github.com:</code> 这种 SSH 地址不走这里的代理。</li>
              <li>可以把仓库地址改成 https，或在 <code>~/.ssh/config</code> 里单独配置代理。</li>
            </ul>
          </details>
          <details>
            <summary>浏览器打不开 / 部分网站不走代理？</summary>
            <ul>
              <li>{{ isMac ? 'Safari、Chrome、Edge 通常读取当前网络服务的系统代理；Firefox 需在设置里选择「使用系统代理设置」。' : 'Chrome、Edge 使用「系统代理」；Firefox 需在设置里选「使用系统代理设置」。' }}</li>
              <li>装了 SwitchyOmega 等代理插件时，以插件设置为准。</li>
            </ul>
          </details>
          <details>
            <summary>突然全部断网了？</summary>
            <ul>
              <li>检查是否是<b>代理软件被关掉了，但代理开关还开着</b>。可以关闭对应代理开关，或重新打开代理软件。</li>
            </ul>
          </details>
          <details v-if="capabilities?.tray">
            <summary>点 × 之后软件去哪了？</summary>
            <ul>
              <li>{{ rustTrayPilot ? '菜单栏试用中，关闭窗口后继续运行；点击菜单栏 PS 可显示窗口或退出，不会直接切换代理。' : '默认最小化到右下角托盘继续运行：单击托盘图标打开，右键可以快速开关代理或退出。' }}</li>
              <li>{{ rustTrayPilot ? '可在「关于与设置」关闭本次运行的隐藏行为；未使用 --enable-tray 启动时，关闭窗口仍会退出。' : '不想这样可以在左下角「设置」里关掉「关闭窗口时最小化到托盘」。' }}</li>
            </ul>
          </details>
          <details>
            <summary>关掉 ProxyStudio，代理还在吗？</summary>
            <ul>
              <li>在。这里的开关是写进系统设置的，关掉本软件不会影响；想关闭代理请点大按钮。</li>
              <li v-if="capabilities?.traffic">例外：开启了「统计流量」的应用，流量要经过本软件转发，关掉本软件这些应用会断网。</li>
            </ul>
          </details>
        </div>
      </section>
    </main>
    </div>

    <!-- 提示条 -->
    <Transition name="toast">
      <div v-if="notice" class="toast" :class="{ error: notice.error }" role="status">
        <TriangleAlert v-if="notice.error" :size="16" /><Check v-else :size="16" />
        <span>{{ notice.text }}</span>
        <button v-if="notice.undo" class="toast-undo" :disabled="busy" @click="undo(notice.undo)"><Undo2 :size="14" />撤销</button>
        <button class="icon" aria-label="关闭" @click="notice = undefined"><X :size="14" /></button>
      </div>
    </Transition>

    <!-- 应用设置 -->
    <div v-if="editor" class="backdrop" @click.self="dismiss">
      <form class="dialog" @submit.prevent="saveEditor">
        <div class="dialog-head"><h2>应用设置</h2><button type="button" class="icon" @click="dismiss"><X :size="18" /></button></div>
        <label class="field"><span>名称</span><input v-model.trim="editor.Name" required :disabled="busy"></label>
        <label class="field"><span>程序位置</span><span class="path"><input v-model.trim="editor.Path" required :disabled="busy"><button type="button" class="btn" :disabled="busy" @click="pickForEditor"><FolderOpen :size="15" />浏览</button></span></label>
        <label class="toggle-line"><span><strong>统计流量</strong><small>可以在「流量」页看用量；关闭本软件时该应用会断网</small></span><input v-model="editor.Monitor" type="checkbox" class="sw" :disabled="busy"></label>
        <div class="auto-kind"><Sparkles :size="15" /><span>{{ kindText }}</span></div>
        <details class="more">
          <summary>高级选项</summary>
          <label class="field"><span>启动参数</span><input v-model="editor.Arguments" placeholder="一般不用填" :disabled="busy"></label>
        </details>
        <div class="dialog-actions"><button type="button" class="btn" @click="dismiss">取消</button><button class="btn primary" :disabled="busy">保存</button></div>
      </form>
    </div>

    <!-- 从运行中添加 -->
    <div v-if="runningPicker" class="backdrop" @click.self="dismiss">
      <section class="dialog wide">
        <div class="dialog-head"><h2>选择正在运行的应用</h2><button class="icon" @click="dismiss"><X :size="18" /></button></div>
        <input v-model="runningSearch" class="search" placeholder="搜索名称">
        <div class="pick-list">
          <div v-for="n in filteredPrograms" :key="`${n.pid}-${n.birth}`" class="pick">
            <span class="app-icon">{{ n.name.slice(0, 1).toUpperCase() }}</span>
            <div class="app-info"><strong>{{ n.name }}</strong><small :title="n.path">{{ n.title || n.path }}</small></div>
            <button class="btn" :disabled="busy" @click="importRunning(n, false)">添加</button>
            <button class="btn primary" :disabled="busy" @click="importRunning(n, true)">带代理重启</button>
          </div>
          <div v-if="!filteredPrograms.length" class="empty small"><p>{{ working === 'running' ? '正在读取…' : '没有找到' }}</p></div>
        </div>
      </section>
    </div>

    <!-- 关闭/重启确认 -->
    <div v-if="processPlan" class="backdrop" @click.self="dismiss">
      <section class="dialog" role="alertdialog">
        <div class="dialog-head"><h2>{{ processPlan.force ? '应用没有响应，强制结束？' : processPlan.preview.action === 'restart' ? `重启 ${processPlan.preview.name}？` : `关闭 ${processPlan.preview.name}？` }}</h2></div>
        <p class="dialog-text">{{ processPlan.force ? '强制结束会丢失未保存的内容。' : processPlan.preview.action === 'restart' ? '会先正常关闭，再带代理重新打开。请先保存好工作。' : '会像点右上角 × 一样正常关闭，请先保存好工作。' }}</p>
        <p v-if="processPlan.message" class="dialog-text">{{ processPlan.message }}</p>
        <details class="more"><summary>涉及 {{ processPlan.preview.nodes.length }} 个进程</summary><div class="logs"><div v-for="n in processPlan.preview.nodes" :key="`${n.pid}-${n.birth}`" class="log"><span>PID {{ n.pid }}</span><span class="target">{{ n.name }}</span></div></div></details>
        <div class="dialog-actions">
          <button class="btn" :disabled="busy" @click="dismiss">取消</button>
          <button class="btn" :class="processPlan.force ? 'danger' : 'primary'" :disabled="busy" @click="executePlan"><LoaderCircle v-if="working === 'plan'" :size="15" class="spin" />{{ working === 'plan' ? '等待退出…' : processPlan.force ? '强制结束' : '确定' }}</button>
        </div>
      </section>
    </div>

    <!-- 移除确认 -->
    <div v-if="confirmDelete" class="backdrop" @click.self="dismiss">
      <section class="dialog" role="alertdialog">
        <div class="dialog-head"><h2>移除 {{ confirmDelete.Name }}？</h2></div>
        <p class="dialog-text">只从列表里移除，不会删除程序文件。</p>
        <div class="dialog-actions"><button class="btn" @click="dismiss">取消</button><button class="btn danger" :disabled="busy" @click="deleteApp">移除</button></div>
      </section>
    </div>

    <!-- 设置 -->
    <div v-if="showSettings" class="backdrop" @click.self="dismiss">
      <section class="dialog">
        <div class="dialog-head"><h2>{{ isMac ? '关于 ProxyStudio' : '设置' }}</h2><button class="icon" @click="dismiss"><X :size="18" /></button></div>
        <p v-if="isMac" class="dialog-text">macOS 代理配置工具</p>
        <label v-if="capabilities?.tray" class="toggle-line"><span><strong>{{ rustTrayPilot ? '关闭窗口后留在菜单栏（本次运行）' : '关闭窗口时最小化到托盘' }}</strong><small>{{ rustTrayPilot ? '从菜单栏 PS 可恢复或退出；此选项不保存到配置文件' : '点 × 后在右下角托盘继续运行；右键托盘图标可退出' }}</small></span><input v-model="prefs.closeToTray" :disabled="savingPrefs || !confirmedPrefs" type="checkbox" class="sw" @change="savePrefs"></label>
        <label v-if="capabilities?.autoUpdate" class="toggle-line gap"><span><strong>自动检查更新</strong><small>每次打开软件自动检查新版本，有更新会直接弹出提示</small></span><input v-model="prefs.autoUpdate" type="checkbox" class="sw" @change="savePrefs"></label>
        <div class="version-line">
          <span>当前版本 <strong>v{{ appVersion }}</strong></span>
          <button v-if="capabilities?.autoUpdate" class="btn" :disabled="checking" @click="checkUpdate()"><LoaderCircle v-if="checking" :size="14" class="spin" /><RefreshCw v-else :size="14" />检查更新</button>
        </div>
        <p v-if="checkText" class="probe" :class="{ bad: !checkText.ok }">{{ checkText.text }}<button v-if="update?.available" class="link inline" @click="showSettings = false; showUpdate = true">查看</button></p>
      </section>
    </div>

    <!-- 更新 -->
    <div v-if="capabilities?.autoUpdate && showUpdate && update" class="backdrop" @click.self="dismiss">
      <section class="dialog">
        <div class="dialog-head"><h2>发现新版本 v{{ update.latest }}</h2><button class="icon" :disabled="installing" @click="dismiss"><X :size="18" /></button></div>
        <div class="ver-flow">
          <span class="ver old">v{{ update.current }}</span><span class="arrow">→</span><span class="ver new">v{{ update.latest }}</span>
          <small v-if="update.size">约 {{ bytes(update.size) }}</small>
        </div>
        <div v-if="mainNotes" class="notes">
          <ul>
            <li v-for="(item, i) in mainNotes.items" :key="i"><template v-for="(seg, j) in item" :key="j"><strong v-if="seg.b">{{ seg.t }}</strong><code v-else-if="seg.c">{{ seg.t }}</code><template v-else>{{ seg.t }}</template></template></li>
          </ul>
          <details v-for="sec in otherNotes" :key="sec.title" class="note-more">
            <summary>{{ sec.title || '更多说明' }}</summary>
            <ul><li v-for="(item, i) in sec.items" :key="i"><template v-for="(seg, j) in item" :key="j"><strong v-if="seg.b">{{ seg.t }}</strong><code v-else-if="seg.c">{{ seg.t }}</code><template v-else>{{ seg.t }}</template></template></li></ul>
          </details>
        </div>
        <div v-if="installing" class="update-progress">
          <div class="bar"><span :style="{ width: progressPct + '%' }" /></div>
          <small>{{ progress && progress.total > 0 && progressPct >= 100 ? '下载完成，正在重启…' : progress ? `正在下载 ${progressPct}%` : '正在连接…' }}</small>
        </div>
        <p v-if="updateError" class="warn">{{ updateError }}<br><button class="link inline" @click="openPage(update.page)">去 GitHub 手动下载</button></p>
        <p v-else class="dialog-text small">会自动下载、校验并重启，代理设置不受影响。开启了「统计流量」的应用会短暂断网。</p>
        <div class="dialog-actions">
          <button class="btn" :disabled="installing" @click="laterUpdate">以后再说</button>
          <button class="btn primary" :disabled="installing" @click="installUpdate"><LoaderCircle v-if="installing" :size="15" class="spin" /><Download v-else :size="15" />{{ installing ? '更新中…' : '立即更新' }}</button>
        </div>
      </section>
    </div>

    <!-- 备份与恢复 -->
    <div v-if="showBackups" class="backdrop" @click.self="dismiss">
      <section class="dialog">
        <div class="dialog-head"><h2>备份与恢复</h2><button class="icon" @click="dismiss"><X :size="18" /></button></div>
        <p class="dialog-text">每次开关代理前都会自动备份，改坏了可以一键恢复。</p>
        <div class="pick-list">
          <div v-for="(s, i) in snapshots" :key="s.id" class="pick">
            <div class="app-info"><strong>{{ date(s.createdAt) }}<em v-if="i === 0">最近</em></strong><small :title="snapshotTarget(s)">{{ snapshotTarget(s) }}</small><small v-if="s.reason || s.legacy" :title="s.reason">{{ s.reason || '旧版备份，请用旧版工具恢复' }}</small></div>
            <button class="btn" :disabled="busy || s.legacy || !s.compatible" @click="restore(s)"><Undo2 :size="14" />恢复</button>
          </div>
          <div v-if="!snapshots.length" class="empty small"><p>还没有备份</p></div>
        </div>
      </section>
    </div>

    <!-- 恢复确认：目标来自备份，可能与当前所选网络服务不同。 -->
    <div v-if="confirmRestore" class="backdrop" @click.self="dismiss">
      <section class="dialog" role="alertdialog" aria-labelledby="restore-title">
        <div class="dialog-head"><h2 id="restore-title">{{ confirmRestore.undo ? '撤销这次修改？' : '恢复这份备份？' }}</h2></div>
        <p class="dialog-text">备份时间：{{ date(confirmRestore.snapshot.createdAt) }}<br>恢复目标：<strong>{{ snapshotTarget(confirmRestore.snapshot) }}</strong></p>
        <p class="dialog-text">将恢复备份中包含的代理设置，当前状态会先另存为备份。{{ confirmRestore.snapshot.networkServiceName ? '若备份包含系统代理，将恢复到上面列出的网络服务。' : '' }}备份包含 Git 或 npm 时，恢复会对当前用户全局生效。</p>
        <div class="dialog-actions"><button class="btn" :disabled="busy" @click="dismiss">取消</button><button class="btn primary" :disabled="busy || !confirmRestore.snapshot.compatible" @click="executeRestore"><LoaderCircle v-if="working === 'restore'" :size="15" class="spin" />确认{{ confirmRestore.undo ? '撤销' : '恢复' }}</button></div>
      </section>
    </div>
  </div>
</template>
