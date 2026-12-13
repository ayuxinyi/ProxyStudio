<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import {
  Activity,
  CircleHelp,
  Clock,
  Copy,
  Cpu,
  Ellipsis,
  Gauge,
  Gift,
  Globe2,
  Layers3,
  LoaderCircle,
  Minus,
  Moon,
  Network,
  PanelLeft,
  Play,
  Plus,
  Power,
  RefreshCw,
  Search,
  Settings,
  Shield,
  Sparkles,
  Square,
  Sun,
  Terminal,
  TriangleAlert,
  Undo2,
  X,
} from 'lucide-vue-next';
import {
  api,
  preview,
  type Capabilities,
  type DailyTraffic,
  type Dashboard,
  type DetectResult,
  type ManagedApp,
  type PlanPreview,
  type Prefs,
  type ProcessNode,
  type ProcessTree,
  type Report,
  type ScopeState,
  type Settings as ProxySettings,
  type Snapshot,
  type TrafficSession,
  type UpdateInfo,
} from './api';
import BypassSimulatorPane from './components/BypassSimulatorPane.vue';
import StudioModals, { type SpotlightAction } from './components/StudioModals.vue';
import ToolchainWorkspacePane from './components/ToolchainWorkspacePane.vue';
import {
  CORE_PRESETS_MAC,
  CORE_PRESETS_WIN,
  DEFAULT_BYPASS_GROUPS,
  DEFAULT_CA_CONFIG,
  DEFAULT_WORKSPACES,
  TROUBLESHOOT_GUIDES,
} from './studio/catalog';
import {
  buildShellSnippet,
  extractHostFromInput,
  flattenBypassRules,
} from './studio/recipes';
import { loadCaConfig, loadStudioJson, saveCaConfig, saveStudioJson } from './studio/storage';
import type {
  BypassGroup,
  CaCertConfig,
  DiagTab,
  ShellFlavor,
  StudioView,
  ThemeMode,
  WorkspaceProfile,
} from './studio/types';

/* ---------- Native Window Runtime (Windows Frameless Controls; macOS Native TitleBar) ---------- */
type WailsRuntime = {
  WindowMinimise(): void;
  WindowToggleMaximise(): void;
  WindowIsMaximised(): Promise<boolean>;
  Quit(): void;
  BrowserOpenURL(url: string): void;
  ClipboardSetText?(text: string): Promise<boolean>;
  EventsOn(name: string, cb: (data: any) => void): () => void;
};
const win = (window as unknown as { runtime?: WailsRuntime }).runtime;
const maximised = ref(false);
async function syncMax() {
  if (win && capabilities.value?.platform === 'windows') {
    try {
      maximised.value = await win.WindowIsMaximised();
    } catch {
      /* ignore */
    }
  }
}
function toggleMax() {
  win?.WindowToggleMaximise();
  setTimeout(syncMax, 150);
}
function onResize() {
  void syncMax();
  syncNavGlider();
}

/* ---------- Core Platform Contract State (Preserves 100% of platform-contract.test.mjs) ---------- */
type Page = 'proxy' | 'apps' | 'traffic' | 'help';
const initialPage = location.hash.slice(1);
const page = ref<Page>('proxy');
const activeView = ref<StudioView>('overview');
const diagTab = ref<DiagTab>('traffic');

const capabilities = ref<Capabilities>();
const readOnly = computed(() => capabilities.value?.readOnly === true);
const rustWritePilot = computed(() => capabilities.value?.readOnly === false);
const rustTrayPilot = computed(
  () => capabilities.value?.platform === 'darwin' && capabilities.value.tray && capabilities.value.readOnly !== undefined,
);
const isMac = computed(() => capabilities.value?.platform === 'darwin');

const dashboard = ref<Dashboard>();
const apps = ref<ManagedApp[]>([]);
const snapshots = ref<Snapshot[]>([]);
const loading = ref(false);
const working = ref('');
const initialized = ref(false);
const busy = computed(() => loading.value || !!working.value);
const draft = reactive<ProxySettings>({ http: '127.0.0.1:7897', socks: '127.0.0.1:7898', preset: 'Clash Verge' });

/* ---------- Studio Persistent Local Extensions (Theme, Sidebar, Bypass, CA, Workspaces) ---------- */
const theme = ref<ThemeMode>(loadStudioJson<ThemeMode>('theme', 'dark'));
const sidebarCollapsed = ref<boolean>(loadStudioJson<boolean>('sidebar-collapsed', false));
const gitDomainScoped = ref<boolean>(loadStudioJson<boolean>('git-domain-scoped', false));
const bypassGroups = ref<BypassGroup[]>(loadStudioJson<BypassGroup[]>('bypass-groups', DEFAULT_BYPASS_GROUPS));
const caConfig = reactive<CaCertConfig>(loadCaConfig(DEFAULT_CA_CONFIG));
const workspaces = ref<WorkspaceProfile[]>(loadStudioJson<WorkspaceProfile[]>('workspaces', DEFAULT_WORKSPACES));

function applyTheme(next: ThemeMode) {
  theme.value = next;
  saveStudioJson('theme', next);
  document.documentElement?.setAttribute?.('data-theme', next);
}

function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value;
  saveStudioJson('sidebar-collapsed', sidebarCollapsed.value);
}

/* ---------- Presets & Scope Metadata ---------- */
const presets = computed(() => (isMac.value ? CORE_PRESETS_MAC : CORE_PRESETS_WIN));
const scopeInfo: Record<string, { name: string; hint: string; tone: string; icon: typeof Globe2 }> = {
  windows: { name: '系统网络代理', hint: '浏览器和大多数桌面软件（保留本地绕过规则）', tone: 'blue', icon: Globe2 },
  system: { name: '系统手动代理', hint: '所选网络服务的手动 HTTP / HTTPS / SOCKS 代理', tone: 'blue', icon: Globe2 },
  git: { name: 'Git HTTPS 代理', hint: 'git clone / pull / push 远程仓库配置', tone: 'orange', icon: Network },
  npm: { name: 'Node (npm / pnpm)', hint: '包管理器 proxy 与 https-proxy 配置', tone: 'teal', icon: Layers3 },
  environment: { name: '命令行环境变量', hint: '用户环境变量（已打开的终端需重开生效）', tone: 'purple', icon: Terminal },
};
function scopeMeta(id: string) {
  return scopeInfo[id] ?? { name: id, hint: '', tone: 'slate', icon: Network };
}
function scopeHint(s: ScopeState) {
  return !s.readable ? s.error || '读取失败' : s.summary || scopeMeta(s.id).hint;
}

function supportedPage(value: string): Page {
  if (value === 'help' || value === 'proxy') return value;
  if (value === 'apps' && capabilities.value?.apps) return value;
  if (value === 'traffic' && capabilities.value?.traffic) return value;
  return 'proxy';
}

function syncViewFromPage(p: Page) {
  if (p === 'apps') activeView.value = 'apps';
  else if (p === 'traffic') {
    activeView.value = 'diagnostics';
    diagTab.value = 'traffic';
  } else if (p === 'help') {
    activeView.value = 'diagnostics';
    diagTab.value = 'guide';
  } else if (activeView.value === 'apps' || activeView.value === 'diagnostics') {
    activeView.value = 'overview';
  }
}

/* ---------- HUD Toast Notification (with Undo Snapshot Support) ---------- */
const notice = ref<{ text: string; error: boolean; undo?: string }>();
let noticeTimer: ReturnType<typeof setTimeout> | undefined;
function notify(text: string, error = false, undo?: string) {
  clearTimeout(noticeTimer);
  notice.value = { text, error, undo };
  noticeTimer = setTimeout(() => {
    notice.value = undefined;
  }, error ? 9000 : undo ? 8000 : 3800);
}
function errText(e: unknown) {
  return String(e instanceof Error ? e.message : e);
}
async function run(tag: string, fn: () => Promise<void>) {
  if (busy.value) return;
  working.value = tag;
  try {
    await fn();
  } catch (e) {
    notify(errText(e), true);
  } finally {
    working.value = '';
  }
}

/* ---------- Backend Load & Refresh ---------- */
async function load(syncSettings = false) {
  const [d, a, s] = await Promise.allSettled([
    api.Dashboard(),
    capabilities.value?.apps ? api.ListApps() : Promise.resolve([]),
    capabilities.value?.snapshots === false ? Promise.resolve([]) : api.ListSnapshots(),
  ]);
  if (d.status === 'fulfilled') {
    dashboard.value = d.value;
    if (!initialized.value || syncSettings) {
      Object.assign(draft, { networkService: undefined }, d.value.settings);
      initialized.value = true;
    }
  } else {
    dashboard.value = undefined;
  }
  if (a.status === 'fulfilled') apps.value = a.value;
  if (s.status === 'fulfilled') snapshots.value = s.value;
  const bad = [d, a, s].filter((r): r is PromiseRejectedResult => r.status === 'rejected');
  if (bad.length) notify(bad.map(r => String(r.reason)).join('；'), true);
  return d.status === 'fulfilled';
}

async function refresh() {
  if (busy.value) return;
  loading.value = true;
  try {
    if (!capabilities.value) {
      capabilities.value = await api.Capabilities();
      favorites.value = readFavorites();
      page.value = supportedPage(initialPage);
      syncViewFromPage(page.value);
      if (initialPage && initialPage !== page.value) {
        history.replaceState(null, '', `${location.pathname}${location.search}#${page.value}`);
      }
    }
    await load();
    startPlatformFeatures();
    void nextTick(syncNavGlider);
  } catch (e) {
    notify(errText(e), true);
  } finally {
    loading.value = false;
  }
}

/* ---------- Proxy Scopes, Master Switch & Favorites ---------- */
function isOn(s?: ScopeState) {
  return s?.readable === true && s.enabled === true;
}
const scopes = computed(() =>
  (capabilities.value?.scopes ?? [])
    .map(id => dashboard.value?.scopes.find(s => s.id === id))
    .filter((s): s is ScopeState => !!s),
);
const onScopes = computed(() => scopes.value.filter(isOn).map(s => s.id));
const proxyOn = computed(() => onScopes.value.length > 0);
const favorites = ref<string[]>([]);

function defaultScopes() {
  return (capabilities.value?.scopes ?? []).filter(id => ['windows', 'system', 'git'].includes(id));
}
function readFavorites() {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem('ps-favorites') || 'null');
    const supported = Array.isArray(saved)
      ? saved.filter((id): id is string => typeof id === 'string' && !!capabilities.value?.scopes.includes(id))
      : [];
    if (supported.length) return [...new Set(supported)];
  } catch {
    /* invalid local preference does not block startup */
  }
  return defaultScopes();
}
watch(onScopes, v => {
  if (!v.length) return;
  favorites.value = v;
  try {
    localStorage.setItem('ps-favorites', JSON.stringify(v));
  } catch {
    /* keep in-memory favorites */
  }
});

const settingsChanged = computed(
  () =>
    !!dashboard.value &&
    (draft.http !== dashboard.value.settings.http ||
      draft.socks !== dashboard.value.settings.socks ||
      draft.preset !== dashboard.value.settings.preset ||
      (draft.networkService || '') !== (dashboard.value.settings.networkService || '')),
);

function reportOutcome(report: Report, success: string, refreshed: boolean) {
  const results = report.results ?? [];
  const backup = report.backup || undefined;
  if (!results.length) {
    notify('操作未完成：没有返回处理结果，请刷新状态后检查', true, backup);
    return;
  }
  const failed = results.filter(r => r.success !== true);
  if (failed.length) {
    notify(`未完成：${failed.map(r => `${scopeMeta(r.scope).name} · ${r.message}`).join('；')}`, true, backup);
    return;
  }
  notify(refreshed ? success : `${success}；状态刷新失败，请刷新后检查`, !refreshed, backup);
}

async function applyScopes(ids: string[], enabled: boolean) {
  if (readOnly.value) throw new Error('当前入口仅支持只读操作');
  const supported = ids.filter(id => capabilities.value?.scopes.includes(id));
  if (!supported.length) throw new Error('请先选择可用的代理范围');
  if (settingsChanged.value) await api.SaveSettings({ ...draft });
  const report = await api.Apply(supported, enabled, { ...draft });
  const refreshed = await load(true);
  reportOutcome(
    report,
    enabled
      ? `已开启：${supported.map(i => scopeMeta(i).name).join('、')}${supported.includes('environment') ? '。已打开的终端需关掉重开才生效' : ''}`
      : `已关闭：${supported.map(i => scopeMeta(i).name).join('、')}`,
    refreshed,
  );
}

function toggleMaster() {
  if (readOnly.value) return;
  if (!dashboard.value) {
    notify('请先刷新代理状态', true);
    return;
  }
  void run('master', async () => {
    if (proxyOn.value) await applyScopes(onScopes.value, false);
    else await applyScopes(favorites.value.length ? favorites.value : defaultScopes(), true);
  });
}

function toggleScope(s: ScopeState) {
  if (readOnly.value || !s.readable || !dashboard.value) return;
  void run(s.id, async () => {
    await applyScopes([s.id], !isOn(s));
  });
}

function enableAllSupportedScopes() {
  if (readOnly.value || !dashboard.value) return;
  const readableIds = scopes.value.filter(s => s.readable).map(s => s.id);
  if (!readableIds.length) return;
  void run('master', async () => {
    await applyScopes(readableIds, true);
  });
}

function clearAllActiveScopes() {
  if (readOnly.value || !dashboard.value || !onScopes.value.length) return;
  void run('master', async () => {
    await applyScopes(onScopes.value, false);
  });
}

function undo(backup: string) {
  if (readOnly.value) return;
  notice.value = undefined;
  void run('backup-info', async () => {
    let snapshot = snapshots.value.find(s => s.id === backup);
    if (!snapshot) {
      snapshots.value = await api.ListSnapshots();
      snapshot = snapshots.value.find(s => s.id === backup);
    }
    if (!snapshot) throw new Error('没有找到该备份，请在「配置快照」中检查');
    requestRestore(snapshot, true);
  });
}

function choosePreset(p: { name: string; http: string; socks: string }) {
  Object.assign(draft, { http: p.http, socks: p.socks, preset: p.name });
}

function saveAddress() {
  if (readOnly.value) return;
  void run('save', async () => {
    if (proxyOn.value) {
      await applyScopes(onScopes.value, true);
    } else {
      await api.SaveSettings({ ...draft });
      const refreshed = await load(true);
      notify(refreshed ? '代理地址已保存' : '代理地址已保存；状态刷新失败，请重试', !refreshed);
    }
  });
}

function selectNetworkService(event: Event) {
  const select = event.target as HTMLSelectElement;
  const id = select.value;
  if (readOnly.value || busy.value || id === draft.networkService) return;
  const name = dashboard.value?.networkServices.find(s => s.id === id)?.name || '所选网络服务';
  void run('network-service', async () => {
    try {
      const settings = { ...draft, networkService: id };
      await api.SaveSettings(settings);
      Object.assign(draft, settings);
      dashboard.value = undefined;
      const refreshed = await load(true);
      if (refreshed) notify(`已切换到 ${name}，代理地址已保存`);
    } finally {
      select.value = draft.networkService || '';
    }
  });
}

/* ---------- Auto-Detect Listening Proxy Software & Explicit HTTP Probe ---------- */
const detecting = ref(false);
const probeText = ref<{ ok: boolean; text: string }>();
const lastProbeMs = ref<number>();
const detected = ref<DetectResult>();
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
  const software =
    detected.value?.found && detected.value.http === dashboard.value.settings.http
      ? `${detected.value.software} · `
      : '';
  return `正在使用 ${software}${dashboard.value.settings.http}`;
});

function useDetected() {
  const d = detected.value;
  if (!d?.found) return;
  Object.assign(draft, { http: d.http, socks: d.socks || '', preset: d.software });
}

async function autoDetect(silent = false) {
  if (!capabilities.value?.autoDetect || detecting.value) return;
  detecting.value = true;
  if (!silent) probeText.value = undefined;
  try {
    const d = await api.DetectProxy();
    detected.value = d;
    if (silent) return;
    if (d.found) useDetected();
    probeText.value = { ok: d.found && d.internet, text: d.message };
  } catch (e) {
    if (!silent) probeText.value = { ok: false, text: errText(e) };
  } finally {
    detecting.value = false;
  }
}

function testCurrent() {
  if (!capabilities.value || capabilities.value.probe === false) return;
  if (busy.value || detecting.value) return;
  detecting.value = true;
  probeText.value = undefined;
  api
    .TestHTTPProxy({ ...draft })
    .then(r => {
      lastProbeMs.value = r.durationMs;
      probeText.value = { ok: r.success, text: r.success ? `可以上网 · ${r.durationMs} ms` : `连不上：${r.message}` };
    })
    .catch(e => {
      probeText.value = { ok: false, text: errText(e) };
    })
    .finally(() => {
      detecting.value = false;
    });
}

/* ---------- Clipboard Helpers (Strict Native Wails Priority -> Browser Fallback) ---------- */
async function writeClipboardStrict(text: string): Promise<void> {
  try {
    if (win?.ClipboardSetText) {
      if (!(await win.ClipboardSetText(text))) throw new Error('copy failed');
    } else {
      await navigator.clipboard.writeText(text);
    }
  } catch {
    throw new Error('剪贴板不可用');
  }
}

async function copyCommand() {
  if (!capabilities.value) return;
  void run('copy', async () => {
    const command = await api.TerminalCommand({ ...draft });
    if (!command) throw new Error('没有生成可用的终端命令');
    await writeClipboardStrict(command);
    notify(`已复制，粘贴到 ${capabilities.value?.terminal === 'posix' ? 'zsh / bash' : 'PowerShell'} 即可，仅当前终端会话生效`);
  });
}

async function copyArbitraryText(text: string, label = '已复制到剪贴板') {
  try {
    await writeClipboardStrict(text);
    notify(label);
  } catch (e) {
    notify(errText(e), true);
  }
}

/* ---------- Shell Snippet Switcher ---------- */
const shellFlavor = ref<ShellFlavor>('posix');
const shellIdx = computed(() =>
  shellFlavor.value === 'posix' ? 0 : shellFlavor.value === 'fish' ? 1 : shellFlavor.value === 'pwsh' ? 2 : 3,
);
const currentShellSnippet = computed(() =>
  buildShellSnippet(shellFlavor.value, draft, bypassGroups.value, caConfig),
);

/* ---------- Sandbox Applications & Process Tree ---------- */
const menuFor = ref('');
const editor = ref<ManagedApp>();
const launchingId = ref('');
const selectedAppId = ref('');
const selectedAppTree = ref<ProcessTree>();
const runningPicker = ref(false);
const runningPrograms = ref<ProcessNode[]>([]);
const processPlan = ref<{ preview: PlanPreview; force: boolean; message?: string }>();
const confirmDelete = ref<ManagedApp>();
const showBackups = ref(false);
const confirmRestore = ref<{ snapshot: Snapshot; undo: boolean }>();
const showSpotlight = ref(false);
const showGuideModal = ref(false);

const selectedApp = computed<ManagedApp | undefined>(
  () => apps.value.find(a => a.Id === selectedAppId.value) ?? apps.value[0],
);

watch(
  selectedApp,
  async app => {
    if (!app || !app.PID || !capabilities.value?.apps) {
      selectedAppTree.value = undefined;
      return;
    }
    try {
      selectedAppTree.value = await api.AppTree(app.Id);
    } catch {
      selectedAppTree.value = undefined;
    }
  },
  { immediate: true },
);

function addApp() {
  if (!capabilities.value?.apps) return;
  if (preview) {
    editor.value = { Id: '', Name: '', Path: '', Arguments: '', Mode: 'Auto', Monitor: true };
    return;
  }
  void run('add', async () => {
    const path = await api.PickExecutable();
    if (!path) return;
    const name = path.split(/[\\/]/).pop()?.replace(/\.(exe|app)$/i, '') ?? '应用';
    await api.SaveApp({ Id: '', Name: name, Path: path, Arguments: '', Mode: 'Auto' });
    apps.value = await api.ListApps();
    notify(`已添加 ${name}，点「启动」即可带代理打开`);
  });
}

function startApp(app: ManagedApp) {
  if (!capabilities.value?.apps) return;
  void run('start', async () => {
    launchingId.value = app.Id;
    try {
      await api.StartApp(app.Id, { ...draft });
      apps.value = await api.ListApps();
      notify(`${app.Name} 已带代理启动`);
    } finally {
      launchingId.value = '';
    }
  });
}

function stopApp(app: ManagedApp) {
  if (capabilities.value?.apps) {
    void run('stop', async () => {
      processPlan.value = { preview: await api.PrepareStop(app.Id), force: false };
    });
  }
}

function executePlan() {
  const cur = processPlan.value;
  if (!cur || !capabilities.value?.apps) return;
  void run('plan', async () => {
    const out = await api.ExecuteProcessPlan(cur.preview.token, cur.force);
    if (out.needsForce && out.next) {
      processPlan.value = { preview: out.next, force: true, message: out.message };
    } else {
      processPlan.value = undefined;
      notify(out.message);
    }
    apps.value = await api.ListApps();
  });
}

function openRunning() {
  if (!capabilities.value?.apps) return;
  runningPicker.value = true;
  void run('running', async () => {
    runningPrograms.value = await api.ListRunningPrograms();
  });
}

function importRunning(node: ProcessNode, restart: boolean) {
  if (!capabilities.value?.apps) return;
  void run('import', async () => {
    if (restart) {
      const p = await api.PrepareRestart(node, { ...draft });
      runningPicker.value = false;
      processPlan.value = { preview: p, force: false };
    } else {
      await api.ImportRunning(node);
      runningPicker.value = false;
      notify(`已添加 ${node.name}`);
    }
    apps.value = await api.ListApps();
  });
}

function editApp(app: ManagedApp) {
  if (capabilities.value?.apps) {
    menuFor.value = '';
    editor.value = { ...app };
  }
}

async function pickForEditor() {
  if (!capabilities.value?.apps) return;
  try {
    const p = await api.PickExecutable();
    if (p && editor.value) editor.value.Path = p;
  } catch (e) {
    notify(errText(e), true);
  }
}

const kindLabels: Record<string, string> = {
  Electron: 'Electron 桌面应用（Cursor / Antigravity / VS Code 等），自动双注入 --proxy-server 与 NODE_USE_ENV_PROXY=1',
  Chromium: 'Chromium 内核应用，全窗口与后台网络线程均走代理',
  WebView2: 'WebView2 应用，内嵌网页层与宿主进程均走代理',
  Env: '标准程序 / CLI 工具，自动注入全套 HTTP_PROXY / ALL_PROXY / NO_PROXY 环境变量',
};
const detectedKind = ref<string>();
const kindDetecting = ref(false);
const kindText = computed(() =>
  !editor.value?.Path
    ? '选择可执行程序后将自动识别架构，无需手动挑选注入模式'
    : kindDetecting.value
      ? '正在分析程序二进制特征…'
      : detectedKind.value
        ? `已自动识别：${kindLabels[detectedKind.value] ?? detectedKind.value}`
        : '启动时将自动匹配最佳无害代理注入方式',
);
let kindTimer: ReturnType<typeof setTimeout> | undefined;
watch(
  () => editor.value?.Path,
  path => {
    clearTimeout(kindTimer);
    detectedKind.value = undefined;
    if (!path || !capabilities.value?.apps) return;
    kindTimer = setTimeout(async () => {
      kindDetecting.value = true;
      try {
        const d = await api.DetectMode(path);
        if (editor.value?.Path === path) detectedKind.value = d.mode;
      } catch {
        /* fallback on launch */
      } finally {
        kindDetecting.value = false;
      }
    }, 300);
  },
);

function saveEditor() {
  const v = editor.value;
  if (!v || !capabilities.value?.apps) return;
  void run('save-app', async () => {
    await api.SaveApp({ ...v, Mode: 'Auto' });
    editor.value = undefined;
    apps.value = await api.ListApps();
    notify('已保存，下次启动生效');
  });
}

function deleteApp() {
  const app = confirmDelete.value;
  if (!app || !capabilities.value?.apps) return;
  void run('delete', async () => {
    await api.DeleteApp(app.Id);
    confirmDelete.value = undefined;
    apps.value = await api.ListApps();
    notify(`已移除 ${app.Name}`);
  });
}

/* ---------- Snapshots & Safe Rollback ---------- */
const selectedSnapId = ref('');
const selectedSnapshot = computed<Snapshot | undefined>(
  () => snapshots.value.find(s => s.id === selectedSnapId.value) ?? snapshots.value[0],
);

function platformName(platform: string) {
  return platform === 'darwin' ? 'macOS' : platform === 'windows' ? 'Windows' : platform || '未知平台';
}
function snapshotTarget(s: Snapshot) {
  return `${platformName(s.platform)}${s.networkServiceName ? ` · ${s.networkServiceName}` : ''}`;
}
function requestRestore(snapshot: Snapshot, undoSnapshot = false) {
  if (readOnly.value) return;
  if (snapshot.legacy || !snapshot.compatible) {
    notify(snapshot.reason || '该备份与当前平台不兼容，无法恢复', true);
    return;
  }
  showBackups.value = false;
  confirmRestore.value = { snapshot, undo: undoSnapshot };
}
function restore(snapshot: Snapshot) {
  if (!busy.value) requestRestore(snapshot);
}
function executeRestore() {
  if (readOnly.value) return;
  const current = confirmRestore.value;
  if (!current) return;
  void run('restore', async () => {
    const report = await api.Restore(current.snapshot.id);
    confirmRestore.value = undefined;
    const refreshed = await load(true);
    const target = current.snapshot.networkServiceName ? `（${snapshotTarget(current.snapshot)}）` : '';
    reportOutcome(report, `${current.undo ? '已撤销，恢复到操作前的状态' : '已恢复到该备份'}${target}`, refreshed);
  });
}

/* ---------- Live Traffic Waveform, History Ranking & IME-Safe Connection Table ---------- */
const traffic = ref<TrafficSession[]>([]);
const speed = reactive({ up: 0, down: 0 });
const downSeries = ref<number[]>(Array.from({ length: 24 }, (_, i) => (preview ? Number((1.4 + Math.sin(i * 0.5) * 0.8 + 0.6).toFixed(2)) : 0)));
const upSeries = ref<number[]>(Array.from({ length: 24 }, (_, i) => (preview ? Number((0.25 + Math.cos(i * 0.4) * 0.15 + 0.1).toFixed(2)) : 0)));
const hoverWaveIdx = ref<number | null>(null);

let previous = new Map<string, { up: number; down: number; time: number }>();
let trafficBusy = false;
async function refreshTraffic() {
  if (!capabilities.value?.traffic || trafficBusy) return;
  trafficBusy = true;
  try {
    const values = await api.Traffic();
    const now = Date.now();
    let up = 0;
    let down = 0;
    const next = new Map<string, { up: number; down: number; time: number }>();
    for (const s of values) {
      const k = `${s.appId}:${s.started}`;
      const l = previous.get(k);
      if (l && now > l.time) {
        up += (Math.max(0, s.upload - l.up) * 1000) / (now - l.time);
        down += (Math.max(0, s.download - l.down) * 1000) / (now - l.time);
      }
      next.set(k, { up: s.upload, down: s.download, time: now });
    }
    previous = next;
    traffic.value = values;
    speed.up = up;
    speed.down = down;
    // Update 24-point live waveform series in-place (MB/s)
    downSeries.value = [...downSeries.value.slice(1), Number((down / 1048576).toFixed(2))];
    upSeries.value = [...upSeries.value.slice(1), Number((up / 1048576).toFixed(2))];
  } catch {
    speed.up = 0;
    speed.down = 0;
  } finally {
    trafficBusy = false;
  }
}

function dayKey(d: Date) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}
const range = ref<'today' | 'week' | 'month'>('today');
const rangeIdx = computed(() => (range.value === 'today' ? 0 : range.value === 'week' ? 1 : 2));
const dailyRows = ref<DailyTraffic[]>([]);
const historyWarning = ref('');

async function refreshHistory() {
  if (!capabilities.value?.traffic) return;
  const now = new Date();
  const end = dayKey(now);
  let start = end;
  if (range.value === 'week') {
    const d = new Date();
    d.setDate(d.getDate() - 6);
    start = dayKey(d);
  }
  if (range.value === 'month') start = `${end.slice(0, 7)}-01`;
  historyWarning.value = '';
  try {
    const r = await api.TrafficHistory(start, end);
    dailyRows.value = r.rows;
    historyWarning.value = r.warning;
  } catch (e) {
    dailyRows.value = [];
    historyWarning.value = errText(e);
  }
}

watch(range, () => void refreshHistory());
watch(page, v => {
  const supported = supportedPage(v);
  if (supported !== v) {
    page.value = supported;
    return;
  }
  syncViewFromPage(v);
  if (v === 'traffic') void refreshHistory();
});

const ranking = computed(() => {
  const m = new Map<string, { id: string; name: string; up: number; down: number }>();
  for (const r of dailyRows.value) {
    const v = m.get(r.appId) ?? { id: r.appId, name: r.name, up: 0, down: 0 };
    v.up += r.upload;
    v.down += r.download;
    m.set(r.appId, v);
  }
  return [...m.values()].sort((a, b) => b.up + b.down - (a.up + a.down));
});
const total = computed(() => ranking.value.reduce((t, r) => t + r.up + r.down, 0));
const liveOpen = computed(() => traffic.value.some(s => s.open));
const recentLogs = computed(() =>
  traffic.value
    .flatMap(s => s.logs.map(l => ({ ...l, app: s.name, upstream: s.upstream, key: `${s.appId}:${s.started}:${l.id}` })))
    .sort((a, b) => Date.parse(b.started) - Date.parse(a.started))
    .slice(0, 60),
);

/* IME-safe reactive connection filter & accurate empty-state selection! */
const connQuery = ref('');
const selectedConnKey = ref('');
const filteredLogs = computed(() => {
  const kw = connQuery.value.trim().toLowerCase();
  return kw
    ? recentLogs.value.filter(l => `${l.app} ${l.target} ${l.method} ${l.status}`.toLowerCase().includes(kw))
    : recentLogs.value;
});
const selectedConn = computed(() => {
  if (!filteredLogs.value.length) return undefined;
  return filteredLogs.value.find(l => l.key === selectedConnKey.value) ?? filteredLogs.value[0];
});

function bytes(n: number) {
  if (n >= 1073741824) return `${(n / 1073741824).toFixed(2)} GB`;
  if (n >= 1048576) return `${(n / 1048576).toFixed(1)} MB`;
  if (n >= 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${n.toFixed(0)} B`;
}
function date(v?: string) {
  return v
    ? new Date(v).toLocaleString('zh-CN', { hour12: false, month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
    : '—';
}

/* ---------- Preferences, Tray & GitHub SHA-256 Auto-Updater ---------- */
const appVersion = ref('');
const prefs = reactive<Prefs>({ closeToTray: true, autoUpdate: true });
const confirmedPrefs = ref<Prefs>();
const savingPrefs = ref(false);
const showSettings = ref(false);
const showUpdate = ref(false);
const update = ref<UpdateInfo>();
const checking = ref(false);
const checkText = ref<{ ok: boolean; text: string }>();
const installing = ref(false);
const progress = ref<{ done: number; total: number }>();
const updateError = ref('');

type Seg = { t: string; b?: boolean; c?: boolean };
type NoteSection = { title: string; items: Seg[][] };
function inlineSegs(s: string): Seg[] {
  return s
    .split(/(\*\*[^*]+\*\*|`[^`]+`)/)
    .filter(Boolean)
    .map(p =>
      p.startsWith('**') && p.endsWith('**') && p.length > 4
        ? { t: p.slice(2, -2), b: true }
        : p.startsWith('`') && p.endsWith('`') && p.length > 2
          ? { t: p.slice(1, -1), c: true }
          : { t: p },
    );
}
const noteSections = computed<NoteSection[]>(() => {
  const out: NoteSection[] = [];
  let cur: NoteSection | undefined;
  for (const raw of (update.value?.notes ?? '').split('\n')) {
    const line = raw.trim();
    if (!line) continue;
    const h = line.match(/^#{1,6}\s+(.*)$/);
    if (h) {
      cur = { title: h[1], items: [] };
      out.push(cur);
      continue;
    }
    if (!cur) {
      cur = { title: '', items: [] };
      out.push(cur);
    }
    cur.items.push(inlineSegs(line.replace(/^[-*+]\s+/, '')));
  }
  return out.filter(s => s.items.length);
});
const mainNotes = computed(() => noteSections.value.find(s => s.title.includes('更新')) ?? noteSections.value[0]);
const otherNotes = computed(() => noteSections.value.filter(s => s !== mainNotes.value));
const progressPct = computed(() =>
  progress.value && progress.value.total > 0 ? Math.min(100, Math.round((progress.value.done / progress.value.total) * 100)) : 0,
);

const anyDialog = computed(
  () =>
    !!(
      editor.value ||
      runningPicker.value ||
      processPlan.value ||
      confirmDelete.value ||
      confirmRestore.value ||
      showBackups.value ||
      showSettings.value ||
      showUpdate.value ||
      showSpotlight.value ||
      showGuideModal.value
    ),
);

async function savePrefs() {
  if (!(capabilities.value?.tray || capabilities.value?.autoUpdate) || savingPrefs.value || !confirmedPrefs.value) return;
  const next = { ...prefs };
  savingPrefs.value = true;
  try {
    await api.SetPrefs(next);
    confirmedPrefs.value = next;
  } catch (e) {
    Object.assign(prefs, confirmedPrefs.value);
    notify(errText(e), true);
  } finally {
    savingPrefs.value = false;
  }
}

function togglePrefKey(key: 'closeToTray' | 'autoUpdate') {
  if (savingPrefs.value || !confirmedPrefs.value) return;
  prefs[key] = !prefs[key];
  void savePrefs();
}

async function checkUpdate(silent = false) {
  if (!capabilities.value?.autoUpdate || checking.value) return;
  checking.value = true;
  if (!silent) checkText.value = undefined;
  try {
    const u = await api.CheckUpdate();
    update.value = u;
    if (!silent) {
      checkText.value = u.available ? { ok: true, text: `发现新版本 v${u.latest}` } : { ok: true, text: `已是最新版本（v${u.current}）` };
    }
    if (u.available && (!silent || !snoozed(u.latest)) && !anyDialog.value) {
      showSettings.value = false;
      showUpdate.value = true;
    }
  } catch (e) {
    if (!silent) checkText.value = { ok: false, text: errText(e) };
  } finally {
    checking.value = false;
  }
}

function openPage(url: string) {
  if (win) win.BrowserOpenURL(url);
  else window.open(url, '_blank');
}
const SNOOZE_KEY = 'ps-update-snooze';
function snoozed(ver: string) {
  try {
    const s = JSON.parse(localStorage.getItem(SNOOZE_KEY) || 'null');
    return s?.ver === ver && Date.now() - s.at < 24 * 3600 * 1000;
  } catch {
    return false;
  }
}
function laterUpdate() {
  if (update.value) localStorage.setItem(SNOOZE_KEY, JSON.stringify({ ver: update.value.latest, at: Date.now() }));
  showUpdate.value = false;
}
function installUpdate() {
  if (!capabilities.value?.autoUpdate) return;
  installing.value = true;
  updateError.value = '';
  progress.value = undefined;
  api.InstallUpdate().catch(e => {
    updateError.value = errText(e);
    installing.value = false;
  });
}
watch([proxyOn, () => capabilities.value?.tray], ([on, tray]) => {
  if (tray) void api.SetTrayState(on).catch(() => undefined);
});

function dismiss() {
  if (busy.value) return;
  editor.value = undefined;
  runningPicker.value = false;
  processPlan.value = undefined;
  confirmDelete.value = undefined;
  confirmRestore.value = undefined;
  showBackups.value = false;
  showSettings.value = false;
  showSpotlight.value = false;
  showGuideModal.value = false;
  if (!installing.value) showUpdate.value = false;
}

/* ---------- Navigation, Gliding Pill, Popovers & Context Menu ---------- */
const navTrackRef = ref<HTMLElement | null>(null);
const navGliderY = ref(24);
function syncNavGlider() {
  const activeEl = navTrackRef.value?.querySelector?.(`[data-nav="${activeView.value}"]`) as HTMLElement | null;
  if (activeEl) navGliderY.value = activeEl.offsetTop;
}

function navigateView(view: StudioView) {
  activeView.value = view;
  quickEndpointOpen.value = false;
  ctxMenu.open = false;
  if (view === 'apps' && capabilities.value?.apps) page.value = 'apps';
  else if (view === 'diagnostics' && capabilities.value?.traffic && diagTab.value === 'traffic') page.value = 'traffic';
  else if (page.value !== 'proxy') page.value = 'proxy';
  void nextTick(syncNavGlider);
}

watch(activeView, () => void nextTick(syncNavGlider));

/* Quick Endpoint Popover & Desktop Right-Click Context Menu */
const quickEndpointOpen = ref(false);
const quickBtnRef = ref<HTMLElement | null>(null);
const quickPopPos = reactive({ top: 52, right: 120 });

function toggleQuickEndpointPopover() {
  ctxMenu.open = false;
  if (!quickEndpointOpen.value && quickBtnRef.value?.getBoundingClientRect) {
    const r = quickBtnRef.value.getBoundingClientRect();
    quickPopPos.top = Math.round(r.bottom + 6);
    quickPopPos.right = Math.max(12, Math.round((window.innerWidth || 1080) - r.right));
  }
  quickEndpointOpen.value = !quickEndpointOpen.value;
}

const ctxMenu = reactive<{
  open: boolean;
  x: number;
  y: number;
  items: Array<{ label: string; hint?: string; run: () => void }>;
}>({ open: false, x: 0, y: 0, items: [] });

function openContextMenu(e: MouseEvent, items: Array<{ label: string; hint?: string; run: () => void }>) {
  quickEndpointOpen.value = false;
  const maxW = (window.innerWidth || 1080) - 236;
  const maxH = (window.innerHeight || 720) - (items.length * 32 + 16);
  ctxMenu.x = Math.max(8, Math.min(maxW, e.clientX));
  ctxMenu.y = Math.max(8, Math.min(maxH, e.clientY));
  ctxMenu.items = items;
  ctxMenu.open = true;
}

/* Bypass, CA & Workspace Mutation Handlers */
function toggleBypassGroup(id: string) {
  const g = bypassGroups.value.find(x => x.id === id);
  if (!g) return;
  g.enabled = !g.enabled;
  saveStudioJson('bypass-groups', bypassGroups.value);
  notify(`${g.name} 已${g.enabled ? '启用' : '停用'}`);
}
function addBypassRules(groupId: string, rules: string[]) {
  const g = bypassGroups.value.find(x => x.id === groupId) ?? bypassGroups.value[0];
  if (!g) return;
  let added = 0;
  for (const r of rules) {
    if (!g.rules.includes(r)) {
      g.rules.push(r);
      added++;
    }
  }
  if (added > 0) {
    g.enabled = true;
    saveStudioJson('bypass-groups', bypassGroups.value);
    notify(`已向「${g.name}」加入 ${added} 条直连规则`);
  }
}
function removeBypassRule(groupId: string, rule: string) {
  const g = bypassGroups.value.find(x => x.id === groupId);
  if (!g) return;
  g.rules = g.rules.filter(r => r !== rule);
  saveStudioJson('bypass-groups', bypassGroups.value);
}
function whitelistHostQuick(rawTarget: string) {
  const host = extractHostFromInput(rawTarget);
  if (!host) return;
  addBypassRules('corp', [host]);
}
function updateCaConfig(patch: Partial<CaCertConfig>) {
  Object.assign(caConfig, patch);
  saveCaConfig({ ...caConfig });
}
function addWorkspaceProfile(ws: WorkspaceProfile) {
  workspaces.value.unshift(ws);
  saveStudioJson('workspaces', workspaces.value);
  notify(`已添加局部项目工作区「${ws.name}」`);
}
function updateWorkspaceProfile(id: string, patch: Partial<WorkspaceProfile>) {
  const ws = workspaces.value.find(w => w.id === id);
  if (!ws) return;
  Object.assign(ws, patch);
  saveStudioJson('workspaces', workspaces.value);
}
function removeWorkspaceProfile(id: string) {
  workspaces.value = workspaces.value.filter(w => w.id !== id);
  saveStudioJson('workspaces', workspaces.value);
}
function setGitDomainScoped(v: boolean) {
  gitDomainScoped.value = v;
  saveStudioJson('git-domain-scoped', v);
}

/* ---------- Live Waveform SVG Path Builder ---------- */
const waveformPaths = computed(() => {
  const w = 520;
  const h = 84;
  const padTop = 22;
  const padBot = 6;
  const usableH = h - padTop - padBot;
  const maxVal = Math.max(2.5, ...downSeries.value, ...upSeries.value);
  const toPts = (arr: number[]) =>
    arr.map((v, i) => [(i / Math.max(1, arr.length - 1)) * w, padTop + usableH - (v / maxVal) * usableH] as const);

  const curve = (pts: ReadonlyArray<readonly [number, number]>) => {
    let d = `M ${pts[0][0].toFixed(1)} ${pts[0][1].toFixed(1)}`;
    for (let i = 0; i < pts.length - 1; i++) {
      const xc = ((pts[i][0] + pts[i + 1][0]) / 2).toFixed(1);
      const yc = ((pts[i][1] + pts[i + 1][1]) / 2).toFixed(1);
      d += ` Q ${pts[i][0].toFixed(1)} ${pts[i][1].toFixed(1)}, ${xc} ${yc}`;
    }
    const last = pts[pts.length - 1];
    return `${d} T ${last[0].toFixed(1)} ${last[1].toFixed(1)}`;
  };

  const ptsD = toPts(downSeries.value);
  const ptsU = toPts(upSeries.value);
  const dLine = curve(ptsD);
  return {
    w,
    h,
    padTop,
    ptsD,
    dLine,
    dArea: `${dLine} L ${w} ${h} L 0 ${h} Z`,
    uLine: curve(ptsU),
  };
});

function onWaveMove(e: PointerEvent) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
  const ratio = Math.max(0, Math.min(1, (e.clientX - r.left) / Math.max(1, r.width)));
  hoverWaveIdx.value = Math.round(ratio * (downSeries.value.length - 1));
}

/* ---------- 6-Step Real-Time Doctor Checks ---------- */
const doctorSteps = computed(() => [
  {
    id: 'd-core',
    title: '本地代理端口 TCP 监听探测',
    ok: !dashboard.value ? false : dashboard.value.reachabilityChecked === false ? true : dashboard.value.httpReachable,
    desc: !dashboard.value
      ? '尚未读取到代理配置状态'
      : dashboard.value.httpReachable
        ? `HTTP 端口 ${dashboard.value.settings.http} 监听在线${dashboard.value.socksReachable ? ` · SOCKS ${dashboard.value.settings.socks} 在线` : ''}`
        : `本地端口 ${dashboard.value.settings.http} 未响应连接，请确认 Clash / Sing-box / v2rayN 已启动`,
    actionLabel: capabilities.value?.autoDetect ? '自动嗅探端口' : '前往端口设置',
    action: () => (capabilities.value?.autoDetect ? void autoDetect() : navigateView('network')),
  },
  {
    id: 'd-https',
    title: '显式 HTTPS CONNECT 外网连通性校验',
    ok: probeText.value ? probeText.value.ok : !!dashboard.value?.httpReachable,
    desc: probeText.value
      ? `${probeText.value.text}（目标 www.gstatic.com:443）`
      : '尚未执行显式 HTTP CONNECT 握手测试，点击右侧按钮即刻实测真实延迟',
    actionLabel: '立即测试连通',
    action: () => testCurrent(),
  },
  {
    id: 'd-scopes',
    title: '系统与研发工具链配置可读性核验',
    ok: !!dashboard.value && scopes.value.every(s => s.readable),
    desc: !dashboard.value
      ? '等待状态刷新'
      : scopes.value.every(s => s.readable)
        ? `全部 ${scopes.value.length} 项受管配置读取正常（已启用 ${onScopes.value.length} 项）`
        : `部分配置读取异常：${scopes.value.filter(s => !s.readable).map(s => `${scopeMeta(s.id).name}(${s.error})`).join('；')}`,
    actionLabel: '查看工具链',
    action: () => navigateView('toolchain'),
  },
  {
    id: 'd-ca',
    title: '自签名 CA 证书链与 Git SSH 443 穿透准备度',
    ok: true,
    desc: caConfig.enabled
      ? `已启用 CA 证书信任链 (${caConfig.certPath})，Node / Python / Git / Cargo 命令已同步注入`
      : '默认使用系统标准根证书；若开启抓包工具或企业网关遇 TLS 报错可一键注入 PEM 根证书',
    actionLabel: '配置 CA 证书',
    action: () => navigateView('toolchain'),
  },
  {
    id: 'd-bypass',
    title: '内网域名与局域网 CIDR 直连防环路保护',
    ok: flattenBypassRules(bypassGroups.value).length >= 3,
    desc: `当前共有 ${flattenBypassRules(bypassGroups.value).length} 条 NO_PROXY 直连白名单生效，保护内网与本地容器直连`,
    actionLabel: '路由仿真',
    action: () => navigateView('bypass'),
  },
  {
    id: 'd-snap',
    title: '原子写入锁与事务前备份锚点',
    ok: capabilities.value?.snapshots === false ? true : snapshots.value.some(s => s.compatible && !s.legacy),
    desc:
      capabilities.value?.snapshots === false
        ? '当前为只读安全模式，禁止任何磁盘配置改写'
        : `已锚定 ${snapshots.value.length} 份历史备份快照，随时可一键无损回滚`,
    actionLabel: '查看快照',
    action: () => navigateView('snapshots'),
  },
]);

const doctorWarnCount = computed(() => doctorSteps.value.filter(d => !d.ok).length);

/* ---------- Spotlight Actions ---------- */
const spotlightActions = computed<SpotlightAction[]>(() => [
  ...(!readOnly.value
    ? [{ id: 'sp-master', title: proxyOn.value ? '关闭全部已开启的代理（恢复直连）' : '一键开启常用代理组合', hint: 'Master', run: () => toggleMaster() }]
    : []),
  ...(capabilities.value?.probe !== false
    ? [{ id: 'sp-probe', title: `实测当前代理端口 (${draft.http}) 外网连通性`, hint: 'Probe', run: () => testCurrent() }]
    : []),
  ...(capabilities.value?.autoDetect
    ? [{ id: 'sp-detect', title: '自动嗅探本机正在运行的代理软件与端口', hint: 'Detect', run: () => void autoDetect() }]
    : []),
  { id: 'sp-copy', title: '复制当前终端会话代理命令', hint: 'Copy', run: () => void copyCommand() },
  { id: 'sp-theme', title: `切换界面主题至${theme.value === 'dark' ? '浅色 Tahoe' : '深色 Sequoia'}`, hint: 'Theme', run: () => applyTheme(theme.value === 'dark' ? 'light' : 'dark') },
  { id: 'sp-toolchain', title: '前往：开发工具链 / 项目局部代理 / CA 证书注入', hint: '⌘3', run: () => navigateView('toolchain') },
  { id: 'sp-bypass', title: '前往：分流白名单与 URL 路由决策仿真', hint: '⌘5', run: () => navigateView('bypass') },
  { id: 'sp-guide', title: '打开场景化代理排障锦囊', hint: '?', run: () => { showGuideModal.value = true; } },
  { id: 'sp-prefs', title: '打开偏好设置与版本更新中心', hint: '⌘,', run: () => { showSettings.value = true; checkText.value = undefined; } },
]);

const VIEW_TITLES: Record<StudioView, string> = {
  overview: '概览',
  network: '内核与网络',
  toolchain: '开发工具链',
  apps: '应用沙箱',
  bypass: '分流白名单',
  diagnostics: '连接与诊断',
  snapshots: '配置快照',
};

const overviewSceneIdx = computed(() => {
  if (!proxyOn.value) return 2;
  if (scopes.value.length > 0 && onScopes.value.length === scopes.value.filter(s => s.readable).length) return 1;
  return 0;
});

/* ---------- Lifecycle & Global Keyboard Shortcuts ---------- */
let updateTimer: ReturnType<typeof setInterval> | undefined;
let updateStartupTimer: ReturnType<typeof setTimeout> | undefined;
const offEvents: (() => void)[] = [];
let timer: ReturnType<typeof setInterval> | undefined;
let tick = 0;
let featuresStarted = false;
let disposed = false;

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    menuFor.value = '';
    quickEndpointOpen.value = false;
    ctxMenu.open = false;
    if (anyDialog.value) dismiss();
    return;
  }
  const mod = e.metaKey || e.ctrlKey;
  if (mod && e.key.toLowerCase() === 'k') {
    e.preventDefault();
    showSpotlight.value = !showSpotlight.value;
  } else if (mod && e.key === ',') {
    e.preventDefault();
    showSettings.value = true;
    checkText.value = undefined;
  } else if (mod && e.key === '\\') {
    e.preventDefault();
    toggleSidebar();
  } else if (mod && /^[1-7]$/.test(e.key)) {
    e.preventDefault();
    const order: StudioView[] = ['overview', 'network', 'toolchain', 'apps', 'bypass', 'diagnostics', 'snapshots'];
    navigateView(order[Number(e.key) - 1]);
  }
}

function onGlobalClick() {
  menuFor.value = '';
  quickEndpointOpen.value = false;
  ctxMenu.open = false;
}

function startPlatformFeatures() {
  const caps = capabilities.value;
  if (!caps || featuresStarted || disposed) return;
  featuresStarted = true;
  shellFlavor.value = caps.terminal === 'powershell' ? 'pwsh' : 'posix';
  void syncMax();
  void api
    .AppVersion()
    .then(v => {
      appVersion.value = v;
    })
    .catch(() => undefined);
  if (caps.autoDetect) void autoDetect(true);
  if (caps.tray || caps.autoUpdate) {
    void api
      .GetPrefs()
      .then(p => {
        Object.assign(prefs, { closeToTray: p.closeToTray, autoUpdate: p.autoUpdate });
        confirmedPrefs.value = { ...p };
        if (caps.autoUpdate && p.autoUpdate && !disposed) {
          updateStartupTimer = setTimeout(() => void checkUpdate(true), 1500);
        }
      })
      .catch(() => undefined);
  }
  if (caps.autoUpdate) {
    updateTimer = setInterval(() => {
      if (prefs.autoUpdate && !update.value?.available) void checkUpdate(true);
    }, 6 * 3600 * 1000);
  }
  if (win) {
    if (caps.tray) offEvents.push(win.EventsOn('tray:toggle-proxy', () => toggleMaster()));
    if (caps.autoUpdate) {
      offEvents.push(
        win.EventsOn('update:progress', d => {
          progress.value = d;
        }),
      );
    }
  }
  if (caps.traffic) void refreshTraffic();
  if (caps.apps || caps.traffic) {
    timer = setInterval(async () => {
      tick++;
      if (caps.traffic) void refreshTraffic();
      if (caps.traffic && page.value === 'traffic' && tick % 5 === 0) void refreshHistory();
      if (caps.apps && page.value === 'apps' && tick % 3 === 0 && !busy.value) {
        try {
          apps.value = await api.ListApps();
        } catch {
          /* ignore */
        }
      }
    }, 2000);
  }
}

onMounted(() => {
  applyTheme(theme.value);
  document.addEventListener('keydown', onKey);
  document.addEventListener('click', onGlobalClick);
  window.addEventListener('resize', onResize);
  void refresh();
});

onUnmounted(() => {
  disposed = true;
  clearTimeout(updateStartupTimer);
  clearInterval(updateTimer);
  offEvents.forEach(off => off());
  clearInterval(timer);
  clearTimeout(noticeTimer);
  clearTimeout(kindTimer);
  document.removeEventListener('keydown', onKey);
  document.removeEventListener('click', onGlobalClick);
  window.removeEventListener('resize', onResize);
});
</script>

<template>
  <div class="app-shell" :class="{ 'sidebar-collapsed': sidebarCollapsed }">
    <!-- ==================== 1. Left Vibrancy Source-List Sidebar ==================== -->
    <aside class="app-sidebar" :inert="anyDialog" aria-label="主导航侧边栏">
      <div class="sidebar-head">
        <div class="brand-lockup">
          <span class="squircle sq-blue" style="width:24px;height:24px;border-radius:6px;">
            <Network :size="14" />
          </span>
          <span class="brand-title">ProxyStudio</span>
        </div>

        <button
          type="button"
          class="tb-icon-btn"
          title="偏好设置与版本更新 (⌘,)"
          aria-label="偏好设置"
          :disabled="!capabilities"
          @click.stop="showSettings = true; checkText = undefined"
        >
          <Settings :size="14" />
        </button>
      </div>

      <!-- Active Endpoint Summary Card -->
      <button
        type="button"
        class="core-summary-card"
        title="点击管理本地代理端口与网络服务"
        @click="navigateView('network')"
      >
        <span class="squircle sq-blue"><Cpu :size="15" /></span>
        <div style="min-width:0;flex:1;">
          <div style="display:flex;align-items:center;justify-content:space-between;gap:4px;">
            <strong style="font-size:var(--fs-xs);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
              {{ draft.preset || '自定义端点' }}
            </strong>
            <span
              class="chip-tag mono"
              style="height:18px;padding:0 5px;"
              :class="dashboard?.httpReachable ? 'tag-ok' : 'tag-warn'"
            >
              {{ lastProbeMs !== undefined ? `${lastProbeMs}ms` : dashboard?.httpReachable ? '在线' : '待检测' }}
            </span>
          </div>
          <div class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
            {{ draft.http }}
          </div>
        </div>
      </button>

      <!-- Gliding Sidebar Navigation -->
      <nav ref="navTrackRef" class="nav-track" aria-label="功能模块导航">
        <div class="nav-glider" :style="{ transform: `translate3d(0, ${navGliderY}px, 0)` }" />

        <div class="nav-section-label">控制台</div>
        <div class="nav-group">
          <button
            type="button"
            class="nav-row"
            data-nav="overview"
            :aria-current="activeView === 'overview' ? 'page' : undefined"
            @click="navigateView('overview')"
          >
            <Gauge :size="15" />
            <span>概览与波形</span>
            <span class="nav-badge">{{ onScopes.length }}/{{ scopes.length || 0 }}</span>
          </button>
          <button
            type="button"
            class="nav-row"
            data-nav="network"
            :aria-current="activeView === 'network' ? 'page' : undefined"
            @click="navigateView('network')"
          >
            <Cpu :size="15" />
            <span>内核与网络</span>
            <span class="nav-badge">{{ dashboard?.httpReachable ? 'OK' : '!' }}</span>
          </button>
        </div>

        <div class="nav-section-label">分流与沙箱</div>
        <div class="nav-group">
          <button
            type="button"
            class="nav-row"
            data-nav="toolchain"
            :aria-current="activeView === 'toolchain' ? 'page' : undefined"
            @click="navigateView('toolchain')"
          >
            <Terminal :size="15" />
            <span>开发工具链</span>
            <span class="nav-badge">{{ caConfig.enabled ? 'CA' : '10' }}</span>
          </button>
          <button
            type="button"
            class="nav-row"
            data-nav="apps"
            :aria-current="activeView === 'apps' ? 'page' : undefined"
            @click="navigateView('apps')"
          >
            <Layers3 :size="15" />
            <span>应用沙箱</span>
            <span class="nav-badge">{{ capabilities?.apps ? apps.filter(a => a.PID).length || apps.length : '模板' }}</span>
          </button>
          <button
            type="button"
            class="nav-row"
            data-nav="bypass"
            :aria-current="activeView === 'bypass' ? 'page' : undefined"
            @click="navigateView('bypass')"
          >
            <Shield :size="15" />
            <span>分流白名单</span>
            <span class="nav-badge">{{ flattenBypassRules(bypassGroups).length }}</span>
          </button>
        </div>

        <div class="nav-section-label">可观测与安全</div>
        <div class="nav-group">
          <button
            type="button"
            class="nav-row"
            data-nav="diagnostics"
            :aria-current="activeView === 'diagnostics' ? 'page' : undefined"
            @click="navigateView('diagnostics')"
          >
            <Activity :size="15" />
            <span>连接与诊断</span>
            <span class="nav-badge">{{ doctorWarnCount ? `${doctorWarnCount} 告警` : recentLogs.length || '6/6' }}</span>
          </button>
          <button
            type="button"
            class="nav-row"
            data-nav="snapshots"
            :aria-current="activeView === 'snapshots' ? 'page' : undefined"
            @click="navigateView('snapshots')"
          >
            <Clock :size="15" />
            <span>配置快照</span>
            <span class="nav-badge">{{ snapshots.length }}</span>
          </button>
        </div>
      </nav>

      <!-- Sidebar Footer: Update Notification Pill & Spotlight Shortcut -->
      <div class="sidebar-footer">
        <button
          v-if="capabilities?.autoUpdate && update?.available"
          type="button"
          class="update-banner-pill"
          @click="showUpdate = true"
        >
          <span style="display:inline-flex;align-items:center;gap:6px;font-weight:600;color:var(--accent);">
            <Gift :size="14" />发现 v{{ update.latest }}
          </span>
          <span class="status-dot warn" />
        </button>

        <button
          type="button"
          class="btn"
          style="width:100%;justify-content:space-between;"
          @click.stop="showSpotlight = true"
        >
          <span style="display:inline-flex;align-items:center;gap:6px;"><Search :size="13" />快捷命令</span>
          <span class="mono" style="color:var(--text-muted);">⌘K</span>
        </button>
      </div>
    </aside>

    <!-- ==================== 2. Right Main Workspace ==================== -->
    <section class="app-main" :inert="anyDialog" aria-label="主工作区">
      <!-- Unified 48px Native Draggable Toolbar -->
      <header class="app-toolbar">
        <div class="tb-left">
          <button
            type="button"
            class="tb-icon-btn"
            title="折叠 / 展开侧边栏 (⌘\)"
            aria-label="切换侧边栏"
            @click="toggleSidebar"
          >
            <PanelLeft :size="15" />
          </button>

          <button
            v-if="sidebarCollapsed"
            type="button"
            class="tb-icon-btn"
            title="偏好设置 (⌘,)"
            aria-label="打开偏好设置"
            @click.stop="showSettings = true; checkText = undefined"
          >
            <Settings :size="14" />
          </button>

          <span
            class="tb-title"
            :class="{ 'has-center-seg': (activeView === 'overview' && !readOnly) || activeView === 'diagnostics' }"
          >
            {{ VIEW_TITLES[activeView] }}
          </span>

          <!-- Sliding Center Segmented Controls -->
          <div
            v-if="activeView === 'overview' && !readOnly"
            class="segmented"
            role="group"
            aria-label="代理场景快速切换"
            :style="{ '--seg-count': 3, '--seg-idx': overviewSceneIdx }"
          >
            <div class="seg-slider" />
            <button
              type="button"
              class="seg-item"
              :class="{ active: overviewSceneIdx === 0 }"
              :disabled="busy || !dashboard"
              @click="applyScopes(favorites.length ? favorites : defaultScopes(), true)"
            >
              常用组合
            </button>
            <button
              type="button"
              class="seg-item"
              :class="{ active: overviewSceneIdx === 1 }"
              :disabled="busy || !dashboard"
              @click="enableAllSupportedScopes"
            >
              全量接管
            </button>
            <button
              type="button"
              class="seg-item"
              :class="{ active: overviewSceneIdx === 2 }"
              :disabled="busy || !dashboard || !proxyOn"
              @click="clearAllActiveScopes"
            >
              直连关闭
            </button>
          </div>

          <div
            v-else-if="activeView === 'diagnostics'"
            class="segmented"
            role="tablist"
            aria-label="连接与诊断子视图"
            :style="{ '--seg-count': 3, '--seg-idx': diagTab === 'traffic' ? 0 : diagTab === 'doctor' ? 1 : 2 }"
          >
            <div class="seg-slider" />
            <button type="button" role="tab" class="seg-item" :aria-selected="diagTab === 'traffic'" @click="diagTab = 'traffic'; if (capabilities?.traffic) page = 'traffic'">
              流量与连接
            </button>
            <button type="button" role="tab" class="seg-item" :aria-selected="diagTab === 'doctor'" @click="diagTab = 'doctor'">
              全链路自检<span class="doctor-summary"> ({{ doctorWarnCount ? `${doctorWarnCount}告警` : '正常' }})</span>
            </button>
            <button type="button" role="tab" class="seg-item" :aria-selected="diagTab === 'guide'" @click="diagTab = 'guide'">
              排障锦囊
            </button>
          </div>
        </div>

        <div class="tb-right">
          <button
            ref="quickBtnRef"
            type="button"
            class="btn quick-endpoint-btn"
            aria-label="快捷切换代理预设"
            :aria-expanded="quickEndpointOpen"
            title="任意页面快速切换本地代理预设与测试连通性"
            @click.stop="toggleQuickEndpointPopover"
          >
            <span class="status-dot" :class="!proxyOn ? '' : dashboard?.httpReachable === false ? 'warn' : 'on'" />
            <span class="mono quick-endpoint-label"><span class="quick-endpoint-preset">{{ draft.preset || '自定义' }} · </span>:{{ draft.http.split(':').pop() }}</span>
            <span style="opacity:0.6;">▾</span>
          </button>

          <select
            v-if="isMac && capabilities?.scopes.includes('system') && dashboard?.networkServices?.length"
            class="btn mono tb-optional"
            style="padding:0 7px;outline:none;max-width:146px;"
            aria-label="macOS 系统网络服务选择"
            :value="draft.networkService || ''"
            :disabled="readOnly || busy"
            @change="selectNetworkService"
          >
            <option v-for="svc in dashboard.networkServices" :key="svc.id" :value="svc.id" :disabled="!svc.enabled">
              {{ svc.name }}{{ svc.enabled ? '' : ' (停用)' }}
            </option>
          </select>

          <button
            type="button"
            class="tb-icon-btn tb-optional"
            title="场景化代理排障锦囊"
            aria-label="打开排障锦囊"
            @click.stop="showGuideModal = true"
          >
            <CircleHelp :size="15" />
          </button>

          <button
            type="button"
            class="tb-icon-btn tb-optional"
            :title="theme === 'dark' ? '切换至浅色模式' : '切换至深色模式'"
            aria-label="切换深浅主题"
            @click="applyTheme(theme === 'dark' ? 'light' : 'dark')"
          >
            <Sun v-if="theme === 'dark'" :size="14" />
            <Moon v-else :size="14" />
          </button>

          <button
            type="button"
            class="tb-icon-btn"
            title="刷新实时状态"
            aria-label="刷新状态"
            :disabled="busy"
            @click="refresh"
          >
            <RefreshCw :size="14" :class="{ spin: loading }" />
          </button>

          <!-- Master Switch Capsule -->
          <button
            type="button"
            class="master-capsule"
            :class="{ on: proxyOn }"
            :aria-pressed="proxyOn"
            :disabled="readOnly || busy || !dashboard"
            @click="toggleMaster"
          >
            <LoaderCircle v-if="working === 'master'" :size="13" class="spin" />
            <Power v-else :size="13" />
            <span>{{ readOnly ? (proxyOn ? '只读已开启' : '只读未开启') : proxyOn ? `运行中 (${onScopes.length})` : '已关闭' }}</span>
          </button>

          <!-- Windows 11 Native Frameless Window Controls (Never clips toolbar!) -->
          <div v-if="win && capabilities?.platform === 'windows'" class="win-caption-group">
            <button type="button" class="win-cap-btn" title="最小化" aria-label="最小化" @click="win.WindowMinimise()">
              <Minus :size="14" />
            </button>
            <button type="button" class="win-cap-btn" :title="maximised ? '还原' : '最大化'" aria-label="最大化" @click="toggleMax">
              <Copy v-if="maximised" :size="12" style="transform:scaleX(-1);" />
              <Square v-else :size="12" />
            </button>
            <button type="button" class="win-cap-btn close" title="关闭窗口" aria-label="关闭" @click="win.Quit()">
              <X :size="15" />
            </button>
          </div>
        </div>
      </header>

      <!-- Runtime Safety / Preview Strip -->
      <div v-if="preview" class="mode-strip">
        <span>网页交互预览模式 · 当前展示示例遥测数据，真实配置读写请在桌面客户端中运行</span>
        <span class="chip-tag tag-blue mono">Preview</span>
      </div>
      <div v-else-if="readOnly" class="mode-strip readonly">
        <span>Rust 只读安全模式 · 支持状态核验、显式连通测试与终端命令生成；配置写入已锁定{{ rustTrayPilot ? ' · 菜单栏驻留已启用' : '' }}</span>
        <span class="chip-tag tag-warn mono">Read-Only</span>
      </div>
      <div v-else-if="rustWritePilot" class="mode-strip">
        <span>Rust 事务写入模式 · 每次变更前自动生成快照备份并校验原网络服务{{ rustTrayPilot ? ' · 菜单栏驻留已启用' : '' }}</span>
        <span class="chip-tag tag-ok mono">Write-Pilot</span>
      </div>

      <!-- ==================== Active Module View Stage ==================== -->
      <div class="view-stage">
        <!-- VIEW 1: OVERVIEW & LIVE WAVEFORM -->
        <div v-if="activeView === 'overview'" class="hsplit">
          <div class="pane-scroll">
            <!-- Proactive Smart Banners -->
            <div v-if="detectedDiffers && detected" class="smart-banner info">
              <div style="display:flex;align-items:center;gap:8px;font-size:var(--fs-xs);">
                <Sparkles :size="15" style="color:var(--accent);flex-shrink:0;" />
                <span>嗅探到本机 <strong>{{ detected.software }}</strong> 正在监听 <code class="mono">{{ detected.http }}</code>（与当前设置不一致）</span>
              </div>
              <div style="display:flex;gap:6px;">
                <button type="button" class="btn btn-primary" style="height:24px;" :disabled="busy" @click="useDetected(); if (!readOnly) saveAddress()">
                  一键采用并同步
                </button>
              </div>
            </div>

            <div
              v-else-if="dashboard && dashboard.reachabilityChecked !== false && !dashboard.httpReachable"
              class="smart-banner"
            >
              <div style="display:flex;align-items:center;gap:8px;font-size:var(--fs-xs);">
                <TriangleAlert :size="15" style="color:var(--warn);flex-shrink:0;" />
                <span>本地代理端口 <code class="mono">{{ dashboard.settings.http }}</code> 暂未响应连接，开启开关前请确认代理内核已启动</span>
              </div>
              <button
                type="button"
                class="btn btn-primary"
                style="height:24px;"
                @click="capabilities?.autoDetect ? autoDetect() : navigateView('network')"
              >
                {{ capabilities?.autoDetect ? '自动嗅探运行中端口' : '检查端口配置' }}
              </button>
            </div>

            <!-- Telemetry Hero Card + 60s Interactive Waveform -->
            <div class="telemetry-hero">
              <div class="kpi-grid">
                <div class="kpi-cell">
                  <span class="kpi-label">{{ heroTitle }}</span>
                  <div class="kpi-num" :style="{ color: proxyOn ? 'var(--ok)' : 'var(--text)' }">
                    {{ onScopes.length }}<small style="font-size:var(--fs-xs);font-weight:500;color:var(--text-sec);">/{{ scopes.length }} 项生效</small>
                  </div>
                </div>
                <div class="kpi-cell">
                  <span class="kpi-label">实时下行速率</span>
                  <div class="kpi-num" style="color:var(--accent);">
                    {{ hoverWaveIdx !== null ? `${downSeries[hoverWaveIdx].toFixed(2)} MB/s` : capabilities?.traffic ? `${bytes(speed.down)}/s` : draft.http.split(':').pop() }}
                  </div>
                </div>
                <div class="kpi-cell">
                  <span class="kpi-label">实时上行速率</span>
                  <div class="kpi-num" style="color:var(--ok);">
                    {{ hoverWaveIdx !== null ? `${(upSeries[hoverWaveIdx] * 1024).toFixed(0)} KB/s` : capabilities?.traffic ? `${bytes(speed.up)}/s` : draft.socks ? `:${draft.socks.split(':').pop()}` : 'HTTP' }}
                  </div>
                </div>
                <div class="kpi-cell">
                  <span class="kpi-label">端口与握手状态</span>
                  <div class="kpi-num">
                    {{ lastProbeMs !== undefined ? `${lastProbeMs}ms` : dashboard?.httpReachable ? '可连接' : '未连接' }}
                  </div>
                </div>
              </div>

              <div
                class="chart-stage"
                @pointermove="onWaveMove"
                @pointerleave="hoverWaveIdx = null"
              >
                <div class="chart-legend">
                  <span style="color:var(--text-muted);">
                    {{ hoverWaveIdx !== null ? `采样回看 (-${(downSeries.length - 1 - hoverWaveIdx) * 2}s)` : `${heroSubtitle}` }}
                  </span>
                  <span class="mono" style="display:inline-flex;gap:10px;color:var(--text-sec);">
                    <span><i style="color:var(--accent);">●</i> 下行</span>
                    <span><i style="color:var(--ok);">●</i> 上行</span>
                  </span>
                </div>

                <svg
                  :viewBox="`0 0 ${waveformPaths.w} ${waveformPaths.h}`"
                  preserveAspectRatio="none"
                  style="width:100%;height:100%;display:block;"
                  aria-label="60秒吞吐实时波形"
                >
                  <defs>
                    <linearGradient id="psWaveFill" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stop-color="var(--accent)" stop-opacity="0.36" />
                      <stop offset="100%" stop-color="var(--accent)" stop-opacity="0.02" />
                    </linearGradient>
                  </defs>
                  <path :d="waveformPaths.dArea" fill="url(#psWaveFill)" />
                  <path :d="waveformPaths.dLine" fill="none" stroke="var(--accent)" stroke-width="2" stroke-linecap="round" />
                  <path :d="waveformPaths.uLine" fill="none" stroke="var(--ok)" stroke-width="1.4" stroke-opacity="0.88" stroke-linecap="round" />
                  <template v-if="hoverWaveIdx !== null && waveformPaths.ptsD[hoverWaveIdx]">
                    <line
                      :x1="waveformPaths.ptsD[hoverWaveIdx][0]"
                      :y1="waveformPaths.padTop"
                      :x2="waveformPaths.ptsD[hoverWaveIdx][0]"
                      :y2="waveformPaths.h"
                      stroke="var(--accent)"
                      stroke-width="1"
                      stroke-dasharray="2 2"
                    />
                    <circle
                      :cx="waveformPaths.ptsD[hoverWaveIdx][0]"
                      :cy="waveformPaths.ptsD[hoverWaveIdx][1]"
                      r="3.8"
                      fill="var(--accent)"
                      stroke="#fff"
                      stroke-width="1.3"
                    />
                  </template>
                </svg>
              </div>
            </div>

            <!-- Whole-Row Clickable Native Scope Switches -->
            <div class="group-block">
              <div class="group-header">
                <span class="group-header-title">核心接管范围（单击整行即可开关，右键打开更多操作）</span>
                <button type="button" class="btn" style="height:23px;padding:0 8px;" @click="navigateView('toolchain')">
                  全部 10 项工具与局部代理 →
                </button>
              </div>

              <div class="inset-card">
                <div
                  v-for="s in scopes"
                  :key="s.id"
                  class="row-item interactive-row"
                  :class="{ broken: !s.readable }"
                  :style="{ cursor: readOnly || !s.readable ? 'default' : 'pointer' }"
                  @click="toggleScope(s)"
                  @contextmenu.prevent="openContextMenu($event, [
                    ...(!readOnly && s.readable ? [{ label: `${isOn(s) ? '关闭' : '开启'} ${scopeMeta(s.id).name}`, hint: 'Switch', run: () => toggleScope(s) }] : []),
                    { label: '查看实时配置回读详情', hint: 'Inspect', run: () => navigateView('toolchain') },
                  ])"
                >
                  <div class="row-lead">
                    <span class="squircle" :class="`sq-${scopeMeta(s.id).tone}`">
                      <component :is="scopeMeta(s.id).icon" :size="15" />
                    </span>
                    <div class="row-copy">
                      <strong>{{ scopeMeta(s.id).name }}</strong>
                      <small :style="{ color: !s.readable ? 'var(--err)' : undefined }">{{ scopeHint(s) }}</small>
                    </div>
                  </div>

                  <div class="row-trail" @click.stop>
                    <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);">
                      {{ !s.readable ? '异常' : isOn(s) ? `:${draft.http.split(':').pop()}` : '直连' }}
                    </span>
                    <LoaderCircle v-if="working === s.id" :size="16" class="spin" />
                    <button
                      v-else
                      type="button"
                      role="switch"
                      class="ios-switch"
                      :aria-checked="isOn(s)"
                      :aria-label="`切换 ${scopeMeta(s.id).name}`"
                      :disabled="readOnly || busy || !s.readable"
                      @click="toggleScope(s)"
                    />
                  </div>
                </div>
              </div>
            </div>
          </div>

          <div class="split-divider" />

          <!-- Overview Right Inspector: Explicit HTTP Probe & Sliding Shell Command -->
          <aside class="pane-inspector" aria-label="连通探测与终端快捷命令">
            <div class="group-block">
              <div class="group-header">
                <span>显式代理握手探测</span>
                <button
                  v-if="capabilities?.probe !== false"
                  type="button"
                  class="btn"
                  style="height:23px;padding:0 8px;"
                  :disabled="busy || detecting"
                  @click="testCurrent"
                >
                  <LoaderCircle v-if="detecting" :size="12" class="spin" />
                  <RefreshCw v-else :size="12" />
                  立即测试
                </button>
              </div>

              <div class="inset-card">
                <div class="row-item" style="min-height:36px;">
                  <span class="kv-label">HTTP 代理端点</span>
                  <span class="chip-tag mono" :class="dashboard?.httpReachable ? 'tag-ok' : 'tag-warn'">
                    {{ draft.http }}
                  </span>
                </div>
                <div class="row-item" style="min-height:36px;">
                  <span class="kv-label">SOCKS5 端点</span>
                  <span class="chip-tag mono" :class="draft.socks && dashboard?.socksReachable ? 'tag-ok' : ''">
                    {{ draft.socks || '未单独配置' }}
                  </span>
                </div>
                <div v-if="probeText" class="row-item" style="min-height:36px;">
                  <span class="kv-label">CONNECT 实测</span>
                  <span class="kv-val" :style="{ color: probeText.ok ? 'var(--ok)' : 'var(--err)' }">{{ probeText.text }}</span>
                </div>
              </div>
            </div>

            <div class="group-block" style="margin-top:auto;">
              <div class="group-header">
                <span>终端会话命令 {{ caConfig.enabled ? '· 含 CA 证书' : '' }}</span>
                <div style="display:flex;gap:4px;">
                  <button
                    type="button"
                    class="btn btn-primary"
                    style="height:23px;padding:0 8px;"
                    :disabled="busy || !capabilities"
                    @click="copyArbitraryText(currentShellSnippet, `已复制 ${shellFlavor} 终端代理命令`)"
                  >
                    <Copy :size="11" />复制
                  </button>
                </div>
              </div>

              <div class="segmented" style="width:100%;" :style="{ '--seg-count': 4, '--seg-idx': shellIdx }">
                <div class="seg-slider" />
                <button type="button" class="seg-item" :class="{ active: shellFlavor === 'posix' }" @click="shellFlavor = 'posix'">zsh/bash</button>
                <button type="button" class="seg-item" :class="{ active: shellFlavor === 'fish' }" @click="shellFlavor = 'fish'">fish</button>
                <button type="button" class="seg-item" :class="{ active: shellFlavor === 'pwsh' }" @click="shellFlavor = 'pwsh'">pwsh</button>
                <button type="button" class="seg-item" :class="{ active: shellFlavor === 'px' }" @click="shellFlavor = 'px'">px 函数</button>
              </div>

              <pre
                class="code-pane selectable"
                style="max-height:145px;"
                title="单击代码块即刻复制"
                @click="copyArbitraryText(currentShellSnippet, `已复制 ${shellFlavor} 终端代理命令`)"
              >{{ currentShellSnippet }}</pre>
            </div>
          </aside>
        </div>

        <!-- VIEW 2: CORES, PORT SNIFFER & NETWORK SERVICES -->
        <div v-else-if="activeView === 'network'" class="hsplit">
          <div class="pane-scroll">
            <div class="group-block">
              <div class="group-header">
                <span class="group-header-title">主流代理内核预设端口</span>
                <button
                  v-if="capabilities?.autoDetect"
                  type="button"
                  class="btn btn-primary"
                  style="height:24px;"
                  :disabled="busy || detecting"
                  @click="autoDetect()"
                >
                  <LoaderCircle v-if="detecting" :size="12" class="spin" />
                  <Sparkles v-else :size="12" />
                  自动嗅探本机代理进程
                </button>
              </div>

              <div class="preset-grid">
                <button
                  v-for="p in presets"
                  :key="p.name"
                  type="button"
                  class="preset-tile"
                  :class="{ active: draft.preset === p.name && draft.http === p.http }"
                  @click="choosePreset(p)"
                >
                  <div style="min-width:0;">
                    <strong style="font-size:var(--fs-sm);display:block;">{{ p.name }}</strong>
                    <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);">
                      HTTP {{ p.http }}{{ p.socks ? ` · SOCKS ${p.socks.split(':').pop()}` : '' }}
                    </span>
                  </div>
                  <span class="chip-tag tag-blue">{{ p.badge }}</span>
                </button>
              </div>
            </div>

            <!-- Sniffed Local Listening Candidates (DetectProxy) -->
            <div v-if="detected?.candidates?.length" class="group-block">
              <div class="group-header">
                <span>本机实时监听候选进程 ({{ detected.candidates.length }})</span>
                <span class="chip-tag tag-ok">按监听套接字精准识别</span>
              </div>
              <div class="inset-card">
                <div v-for="cand in detected.candidates" :key="`${cand.pid}-${cand.port}`" class="row-item">
                  <div class="row-lead">
                    <span class="squircle sq-teal"><Cpu :size="15" /></span>
                    <div class="row-copy">
                      <strong>{{ cand.software }} <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);">({{ cand.process }} · PID {{ cand.pid }})</span></strong>
                      <small class="mono">127.0.0.1:{{ cand.port }} · {{ cand.http ? 'HTTP' : '' }} {{ cand.socks ? 'SOCKS5' : '' }} · {{ cand.internet ? `外网可用 ${cand.latencyMs}ms` : '未连通外网' }}</small>
                    </div>
                  </div>
                  <button
                    type="button"
                    class="btn"
                    :class="draft.http === `127.0.0.1:${cand.port}` ? 'btn-primary' : ''"
                    @click="Object.assign(draft, { http: `127.0.0.1:${cand.port}`, socks: cand.socks ? `127.0.0.1:${cand.port}` : draft.socks, preset: cand.software })"
                  >
                    {{ draft.http === `127.0.0.1:${cand.port}` ? '当前已选' : '采用此端口' }}
                  </button>
                </div>
              </div>
            </div>

            <!-- macOS Multi-NetworkService Binding & PAC Protection Info -->
            <div v-if="isMac || dashboard?.networkServices?.length" class="group-block">
              <div class="group-header">
                <span>macOS 网络服务绑定与 PAC / 认证代理安全保护</span>
              </div>
              <div class="inset-card">
                <div
                  v-for="svc in dashboard?.networkServices ?? []"
                  :key="svc.id"
                  class="row-item"
                >
                  <div class="row-lead">
                    <span class="squircle" :class="draft.networkService === svc.id ? 'sq-blue' : 'sq-slate'">
                      <Globe2 :size="15" />
                    </span>
                    <div class="row-copy">
                      <strong>{{ svc.name }}</strong>
                      <small>{{ svc.enabled ? '物理链路已启用 · 独立维护手动代理与 PAC 状态' : '该网络接口当前已停用' }}</small>
                    </div>
                  </div>
                  <button
                    type="button"
                    class="btn"
                    :class="draft.networkService === svc.id ? 'btn-primary' : ''"
                    :disabled="readOnly || busy || !svc.enabled || draft.networkService === svc.id"
                    @click="selectNetworkService({ target: { value: svc.id } } as unknown as Event)"
                  >
                    {{ draft.networkService === svc.id ? '当前选定网卡' : '切换至此网卡' }}
                  </button>
                </div>
                <div class="row-item" style="background:var(--well-bg);">
                  <span style="font-size:var(--fs-xs);color:var(--text-sec);line-height:1.55;">
                    安全机制：开启手动代理时仅暂停自动发现与 PAC，完整保留原 PAC URL 与系统绕过规则；遇到已配置账密认证的系统代理自动拒绝覆盖。
                  </span>
                </div>
              </div>
            </div>
          </div>

          <div class="split-divider" />

          <!-- Custom Port Mapping & Save -->
          <aside class="pane-inspector" aria-label="自定义端口与热同步">
            <div class="group-header">
              <span>代理端点精确配置</span>
              <span v-if="settingsChanged" class="chip-tag tag-warn">有未保存修改</span>
            </div>

            <div class="inset-card">
              <div class="row-item">
                <label for="inHttpAddr" class="kv-label">HTTP 代理</label>
                <input
                  id="inHttpAddr"
                  v-model.trim="draft.http"
                  class="field-input mono"
                  style="width:168px;"
                  spellcheck="false"
                  placeholder="127.0.0.1:7897"
                  :disabled="busy"
                  @input="draft.preset = '自定义'"
                />
              </div>
              <div class="row-item">
                <label for="inSocksAddr" class="kv-label">SOCKS5 代理</label>
                <input
                  id="inSocksAddr"
                  v-model.trim="draft.socks"
                  class="field-input mono"
                  style="width:168px;"
                  spellcheck="false"
                  placeholder="可选，如 127.0.0.1:7898"
                  :disabled="busy"
                  @input="draft.preset = '自定义'"
                />
              </div>
            </div>

            <div style="display:flex;gap:8px;">
              <button
                v-if="capabilities?.probe !== false"
                type="button"
                class="btn"
                style="flex:1;"
                :disabled="busy || detecting"
                @click="testCurrent"
              >
                <LoaderCircle v-if="detecting" :size="13" class="spin" />
                测试端口连通
              </button>
              <button
                v-if="!readOnly"
                type="button"
                class="btn btn-primary"
                style="flex:1;"
                :disabled="busy || !settingsChanged"
                @click="saveAddress"
              >
                {{ proxyOn ? '保存并热同步' : '保存地址' }}
              </button>
            </div>

            <div v-if="probeText" class="smart-banner" :class="{ info: probeText.ok }">
              <span style="font-size:var(--fs-xs);" :style="{ color: probeText.ok ? 'var(--ok)' : 'var(--err)' }">
                {{ probeText.text }}
              </span>
            </div>

            <div class="inset-card" style="margin-top:auto;">
              <div class="row-item" style="min-height:34px;">
                <span class="kv-label">数据存储目录</span>
                <span class="kv-val mono" :title="dashboard?.dataDir">{{ dashboard?.dataDir || '—' }}</span>
              </div>
            </div>
          </aside>
        </div>

        <!-- VIEW 3: DEVELOPER TOOLCHAIN, WORKSPACE LOCAL PROXY & CA TRUST CHAIN -->
        <ToolchainWorkspacePane
          v-else-if="activeView === 'toolchain'"
          :is-mac="isMac"
          :read-only="readOnly"
          :busy="busy"
          :working="working"
          :supported-scopes="capabilities?.scopes ?? []"
          :scopes="scopes"
          :settings="draft"
          :bypass-groups="bypassGroups"
          :ca-config="caConfig"
          :workspaces="workspaces"
          :git-domain-scoped="gitDomainScoped"
          @toggle-scope="toggleScope"
          @enable-supported="enableAllSupportedScopes"
          @clear-all="clearAllActiveScopes"
          @copy-text="copyArbitraryText"
          @update:git-domain-scoped="setGitDomainScoped"
          @update-ca="updateCaConfig"
          @add-workspace="addWorkspaceProfile"
          @update-workspace="updateWorkspaceProfile"
          @remove-workspace="removeWorkspaceProfile"
          @open-context="openContextMenu"
        />

        <!-- VIEW 4: APPLICATION SANDBOX & DESCENDANT PROCESS TREE -->
        <div v-else-if="activeView === 'apps'" class="hsplit master-narrow">
          <template v-if="capabilities?.apps">
            <div class="pane-scroll">
              <div class="group-header">
                <span class="group-header-title">受管桌面应用 ({{ apps.length }})</span>
                <div style="display:flex;gap:5px;">
                  <button type="button" class="btn" style="height:24px;padding:0 7px;" :disabled="busy" @click="openRunning">
                    运行中导入
                  </button>
                  <button type="button" class="btn btn-primary" style="height:24px;padding:0 8px;" :disabled="busy" @click="addApp">
                    <Plus :size="12" />添加
                  </button>
                </div>
              </div>

              <div v-if="apps.length" class="inset-card">
                <div
                  v-for="app in apps"
                  :key="app.Id"
                  class="row-item interactive-row"
                  :class="{ selected: selectedApp?.Id === app.Id }"
                  style="cursor:pointer;"
                  @click="selectedAppId = app.Id"
                >
                  <div class="row-lead">
                    <span class="squircle sq-indigo">{{ app.Name.slice(0, 1).toUpperCase() }}</span>
                    <div class="row-copy">
                      <strong>{{ app.Name }}</strong>
                      <small class="mono">{{ app.PID ? `PID ${app.PID} · ${app.Launch?.upstream?.http ?? app.Launch?.settings.http ?? draft.http}` : '未运行' }}</small>
                    </div>
                  </div>
                  <span class="status-dot" :class="app.PID ? 'on' : ''" />
                </div>
              </div>
              <div v-else class="inset-card empty-state">
                <span>尚未添加沙箱应用，可从正在运行的程序中一键导入并带代理重启。</span>
                <div style="display:flex;gap:6px;">
                  <button type="button" class="btn" @click="openRunning">从正在运行的添加</button>
                  <button type="button" class="btn btn-primary" @click="addApp">浏览添加程序</button>
                </div>
              </div>
            </div>

            <div class="split-divider" />

            <aside class="pane-inspector" style="background:var(--content-bg);" aria-label="应用沙箱详情与进程树">
              <template v-if="selectedApp">
                <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
                  <div style="display:flex;align-items:center;gap:11px;min-width:0;">
                    <span class="squircle sq-lg sq-indigo">{{ selectedApp.Name.slice(0, 1).toUpperCase() }}</span>
                    <div style="min-width:0;">
                      <strong style="font-size:var(--fs-lg);display:block;">{{ selectedApp.Name }}</strong>
                      <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">
                        {{ selectedApp.Path }}
                      </span>
                    </div>
                  </div>

                  <div style="display:flex;gap:6px;align-items:center;">
                    <button
                      v-if="selectedApp.PID"
                      type="button"
                      class="btn btn-danger"
                      :disabled="busy"
                      @click="stopApp(selectedApp)"
                    >
                      <Square :size="12" />停止进程树
                    </button>
                    <button
                      v-else
                      type="button"
                      class="btn btn-primary"
                      :disabled="busy"
                      @click="startApp(selectedApp)"
                    >
                      <LoaderCircle v-if="launchingId === selectedApp.Id" :size="13" class="spin" />
                      <Play v-else :size="13" />
                      带代理启动
                    </button>
                    <button type="button" class="btn" @click="editApp(selectedApp)">
                      <Ellipsis :size="14" />设置
                    </button>
                    <button
                      type="button"
                      class="btn"
                      :disabled="!!selectedApp.PID"
                      title="停止运行后可移除"
                      @click="confirmDelete = selectedApp"
                    >
                      移除
                    </button>
                  </div>
                </div>

                <div class="inset-card">
                  <div class="row-item" style="min-height:36px;">
                    <span class="kv-label">注入架构与环境</span>
                    <span class="kv-val mono">{{ selectedApp.Launch?.mode || selectedApp.Mode || 'Auto' }} · --proxy-server + NODE_USE_ENV_PROXY=1</span>
                  </div>
                  <div class="row-item" style="min-height:36px;">
                    <span class="kv-label">应用级流量统计</span>
                    <span class="chip-tag" :class="selectedApp.Monitor ? 'tag-ok' : ''">
                      {{ selectedApp.Monitor ? '已开启透明计量' : '未开启（可在设置中打开）' }}
                    </span>
                  </div>
                </div>

                <div class="group-header">
                  <span>衍生子进程追踪树 ({{ selectedAppTree?.nodes.length ?? 0 }} 个进程节点)</span>
                  <span v-if="selectedApp.PID" class="chip-tag tag-ok">Job 句柄追踪中</span>
                </div>

                <div class="table-shell">
                  <table class="pro-table" aria-label="受管应用进程树">
                    <thead>
                      <tr><th>PID</th><th>进程名称</th><th>窗口标题 / 注入参数</th></tr>
                    </thead>
                    <tbody>
                      <template v-if="selectedAppTree?.nodes?.length">
                        <tr v-for="n in selectedAppTree.nodes" :key="`${n.pid}-${n.birth}`" class="data-row">
                          <td class="mono">{{ n.pid }}</td>
                          <td><strong>{{ '  '.repeat(Math.min(3, n.depth)) }}{{ n.name }}</strong></td>
                          <td class="mono" style="color:var(--text-sec);">{{ n.title || n.path }}</td>
                        </tr>
                      </template>
                      <tr v-else>
                        <td colspan="3" style="text-align:center;padding:28px;color:var(--text-muted);">
                          {{ selectedApp.PID ? selectedAppTree?.note || '进程运行中，暂无额外衍生子节点记录' : '应用当前未运行，点击右上角「带代理启动」拉起受管进程树' }}
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </template>
            </aside>
          </template>

          <!-- macOS Quick App Proxy Launcher Recipes when native Job sandbox is Windows-only -->
          <div v-else class="pane-scroll" style="grid-column:1 / -1;">
            <div class="smart-banner info">
              <span style="font-size:var(--fs-xs);">
                当前平台入口暂未启用后台进程树托管；可使用下方 <strong>macOS 单应用带代理启动命令</strong> 一键拉起 Antigravity / Cursor / Claude Desktop（启动前请先完全退出原应用）。
              </span>
            </div>

            <div class="preset-grid">
              <div
                v-for="item in [
                  { name: 'Cursor', app: 'Cursor', cmd: `HTTPS_PROXY='http://${draft.http}' HTTP_PROXY='http://${draft.http}' NODE_USE_ENV_PROXY=1 open -n -a 'Cursor' --args --proxy-server='http://${draft.http}'` },
                  { name: 'Antigravity', app: 'Antigravity', cmd: `HTTPS_PROXY='http://${draft.http}' HTTP_PROXY='http://${draft.http}' NODE_USE_ENV_PROXY=1 open -n -a 'Antigravity' --args --proxy-server='http://${draft.http}'` },
                  { name: 'Claude Desktop', app: 'Claude', cmd: `HTTPS_PROXY='http://${draft.http}' HTTP_PROXY='http://${draft.http}' open -n -a 'Claude' --args --proxy-server='http://${draft.http}'` },
                  { name: 'Visual Studio Code', app: 'Visual Studio Code', cmd: `HTTPS_PROXY='http://${draft.http}' HTTP_PROXY='http://${draft.http}' NODE_USE_ENV_PROXY=1 open -n -a 'Visual Studio Code' --args --proxy-server='http://${draft.http}'` },
                ]"
                :key="item.name"
                class="inset-card"
                style="padding:12px;display:flex;flex-direction:column;gap:8px;"
              >
                <div style="display:flex;align-items:center;justify-content:space-between;">
                  <strong>{{ item.name }}</strong>
                  <button type="button" class="btn btn-primary" style="height:24px;" @click="copyArbitraryText(item.cmd, `已复制 ${item.name} 带代理启动命令`)">
                    <Copy :size="12" />复制启动命令
                  </button>
                </div>
                <pre class="code-pane selectable" @click="copyArbitraryText(item.cmd, `已复制 ${item.name} 带代理启动命令`)">{{ item.cmd }}</pre>
              </div>
            </div>
          </div>
        </div>

        <!-- VIEW 5: BYPASS WHITELIST & URL ROUTE SIMULATOR -->
        <BypassSimulatorPane
          v-else-if="activeView === 'bypass'"
          :groups="bypassGroups"
          :proxy-on="proxyOn"
          :http-endpoint="draft.http"
          @toggle-group="toggleBypassGroup"
          @add-rules="addBypassRules"
          @remove-rule="removeBypassRule"
          @copy-text="copyArbitraryText"
        />

        <!-- VIEW 6: CONNECTIONS, HISTORICAL TRAFFIC, 6-STEP DOCTOR & TROUBLESHOOTING GUIDE -->
        <template v-else-if="activeView === 'diagnostics'">
          <!-- Sub-tab 1: Traffic History Ranking + Live Recent Connections -->
          <div v-if="diagTab === 'traffic'" class="hsplit">
            <div style="display:flex;flex-direction:column;padding:12px 14px;gap:10px;min-width:0;min-height:0;">
              <!-- Historical App Usage Ranking Strip -->
              <div class="inset-card" style="padding:10px 12px;display:flex;flex-direction:column;gap:8px;flex-shrink:0;">
                <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;">
                  <div style="display:flex;align-items:center;gap:8px;">
                    <strong style="font-size:var(--fs-xs);color:var(--text-sec);">应用累计流量统计</strong>
                    <span class="chip-tag tag-blue mono">总计 {{ bytes(total) }}</span>
                  </div>
                  <div class="segmented" :style="{ '--seg-count': 3, '--seg-idx': rangeIdx }">
                    <div class="seg-slider" />
                    <button type="button" class="seg-item" :class="{ active: range === 'today' }" @click="range = 'today'">今天</button>
                    <button type="button" class="seg-item" :class="{ active: range === 'week' }" @click="range = 'week'">近 7 天</button>
                    <button type="button" class="seg-item" :class="{ active: range === 'month' }" @click="range = 'month'">本月</button>
                  </div>
                </div>

                <div v-if="historyWarning" class="smart-banner warning" role="alert">
                  <TriangleAlert :size="14" style="flex-shrink:0;color:var(--warn);" />
                  <span>{{ historyWarning }}</span>
                </div>

                <div v-if="ranking.length" style="display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:8px;">
                  <div
                    v-for="r in ranking.slice(0, 3)"
                    :key="r.id"
                    style="padding:7px 9px;border-radius:8px;background:var(--well-bg);display:flex;flex-direction:column;gap:4px;"
                  >
                    <div style="display:flex;justify-content:space-between;font-size:var(--fs-xs);">
                      <strong>{{ r.name }}</strong>
                      <span class="mono">{{ bytes(r.up + r.down) }}</span>
                    </div>
                    <div class="usage-bar">
                      <span :style="{ '--bar-scale': ((r.up + r.down) / Math.max(1, total)).toFixed(2) }" />
                    </div>
                    <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);">
                      ↑ {{ bytes(r.up) }} · ↓ {{ bytes(r.down) }}
                    </span>
                  </div>
                </div>
                <span v-else-if="!historyWarning" style="font-size:var(--fs-xs);color:var(--text-muted);">
                  {{ capabilities?.traffic ? '所选时段暂无记录（在「应用沙箱 → 设置」开启「统计流量」后即可自动汇总）' : '当前运行模式未启用本地透明流量转发计量' }}
                </span>
              </div>

              <!-- IME-Safe Connection Filter Input (Never destroys <input> DOM!) -->
              <div style="display:flex;gap:8px;align-items:center;flex-shrink:0;">
                <div style="position:relative;flex:1;">
                  <Search :size="13" style="position:absolute;left:9px;top:7px;color:var(--text-muted);pointer-events:none;" />
                  <input
                    v-model="connQuery"
                    class="field-input"
                    style="padding-left:28px;"
                    aria-label="过滤最近连接记录"
                    placeholder="过滤应用或目标域名（支持中文输入法；右键任意连接可一键加入直连白名单）…"
                  />
                </div>
                <button v-if="connQuery" type="button" class="btn" @click="connQuery = ''">清空</button>
              </div>

              <!-- Live Recent Connections Table with Proper Empty State -->
              <div class="table-shell">
                <table v-if="filteredLogs.length" class="pro-table" aria-label="最近连接明细表">
                  <thead>
                    <tr><th>时间</th><th>应用</th><th>目标端点</th><th>状态</th><th>流量</th></tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="log in filteredLogs"
                      :key="log.key"
                      class="data-row"
                      :class="{ selected: selectedConn?.key === log.key }"
                      style="cursor:pointer;"
                      @click="selectedConnKey = log.key"
                      @contextmenu.prevent="openContextMenu($event, [
                        { label: `将 ${extractHostFromInput(log.target)} 加入直连白名单`, hint: 'DIRECT', run: () => whitelistHostQuick(log.target) },
                        { label: `复制目标地址 (${log.target})`, hint: 'Copy', run: () => copyArbitraryText(log.target, `已复制 ${log.target}`) },
                      ])"
                    >
                      <td class="mono" style="color:var(--text-muted);">{{ date(log.started) }}</td>
                      <td><strong>{{ log.app }}</strong></td>
                      <td class="mono" style="max-width:210px;overflow:hidden;text-overflow:ellipsis;" :title="log.target">{{ log.target }}</td>
                      <td><span class="chip-tag tag-ok mono">{{ log.status || log.method }}</span></td>
                      <td class="mono">{{ bytes(log.upload + log.download) }}</td>
                    </tr>
                  </tbody>
                </table>

                <div v-else class="empty-state" style="height:100%;">
                  <strong>{{ connQuery ? `未找到匹配「${connQuery}」的活动连接` : '暂无实时连接记录' }}</strong>
                  <span>{{ connQuery ? '请尝试缩短关键词或清空筛选条件' : '为沙箱应用开启「统计流量」后，握手请求会实时流式展示在此处' }}</span>
                  <button v-if="connQuery" type="button" class="btn" @click="connQuery = ''">清空筛选条件</button>
                </div>
              </div>
            </div>

            <div class="split-divider" />

            <!-- Accurate Connection Inspector (Clears cleanly when filter matches 0 rows!) -->
            <aside class="pane-inspector" aria-label="连接握手链路检查器">
              <template v-if="selectedConn">
                <div class="group-header">
                  <span>连接握手链路透视</span>
                  <button
                    type="button"
                    class="btn"
                    style="height:22px;padding:0 7px;"
                    @click="whitelistHostQuick(selectedConn.target)"
                  >
                    设为直连白名单
                  </button>
                </div>

                <div class="inset-card">
                  <div class="row-item" style="min-height:34px;">
                    <span class="kv-label">发起应用</span>
                    <strong class="kv-val">{{ selectedConn.app }}</strong>
                  </div>
                  <div class="row-item" style="min-height:34px;">
                    <span class="kv-label">目标端点</span>
                    <span class="kv-val mono" :title="selectedConn.target">{{ selectedConn.target }}</span>
                  </div>
                  <div class="row-item" style="min-height:34px;">
                    <span class="kv-label">转发上游</span>
                    <span class="kv-val mono">{{ selectedConn.upstream || draft.http }}</span>
                  </div>
                  <div class="row-item" style="min-height:34px;">
                    <span class="kv-label">耗时与状态</span>
                    <span class="chip-tag tag-ok mono">{{ selectedConn.durationMs }}ms · {{ selectedConn.status }}</span>
                  </div>
                </div>

                <pre
                  class="code-pane selectable"
                  @click="copyArbitraryText(selectedConn.target, `已复制 ${selectedConn.target}`)"
                >[{{ date(selectedConn.started) }}] {{ selectedConn.app }}
  ├─ 请求方法: {{ selectedConn.method }} {{ selectedConn.target }}
  ├─ 上游代理: {{ selectedConn.upstream || draft.http }}
  └─ 累计传输: ↑ {{ bytes(selectedConn.upload) }} / ↓ {{ bytes(selectedConn.download) }}</pre>
              </template>

              <div v-else class="inset-card empty-state" style="margin:auto 0;">
                <span>在左侧选择任意连接记录以检视详细握手链路，或右键将其一键加入直连白名单。</span>
              </div>
            </aside>
          </div>

          <!-- Sub-tab 2: 6-Step Full-Chain Doctor -->
          <div v-else-if="diagTab === 'doctor'" class="hsplit single">
            <div class="pane-scroll">
              <div class="group-header">
                <span>6 步全链路连通性与安全自检 ({{ doctorWarnCount ? `发现 ${doctorWarnCount} 项待处理` : '6/6 全部健康' }})</span>
                <button
                  v-if="capabilities?.probe !== false"
                  type="button"
                  class="btn btn-primary"
                  style="height:24px;"
                  :disabled="busy || detecting"
                  @click="testCurrent(); refresh()"
                >
                  <RefreshCw :size="12" :class="{ spin: detecting || loading }" />重新执行全链路诊断
                </button>
              </div>

              <div class="inset-card">
                <div v-for="step in doctorSteps" :key="step.id" class="row-item">
                  <div class="row-lead">
                    <span class="squircle" :class="step.ok ? 'sq-green' : 'sq-orange'">
                      <Shield v-if="step.ok" :size="15" />
                      <TriangleAlert v-else :size="15" />
                    </span>
                    <div class="row-copy">
                      <strong>{{ step.title }}</strong>
                      <small>{{ step.desc }}</small>
                    </div>
                  </div>
                  <div class="row-trail">
                    <span class="chip-tag" :class="step.ok ? 'tag-ok' : 'tag-warn'">{{ step.ok ? '正常' : '建议检查' }}</span>
                    <button type="button" class="btn" style="height:24px;" @click="step.action">{{ step.actionLabel }}</button>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- Sub-tab 3: Embedded Troubleshooting Knowledge Base -->
          <div v-else class="hsplit single">
            <div class="pane-scroll">
              <div class="group-header">
                <span>研发代理高频疑难排障锦囊（单击命令可直接复制）</span>
              </div>
              <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:10px;">
                <div
                  v-for="g in TROUBLESHOOT_GUIDES"
                  :key="g.id"
                  class="inset-card"
                  style="padding:12px;display:flex;flex-direction:column;gap:7px;"
                >
                  <strong style="font-size:var(--fs-sm);">{{ g.title }}</strong>
                  <span style="font-size:var(--fs-xs);color:var(--text-sec);">{{ g.summary }}</span>
                  <ul style="margin:0;padding-left:16px;font-size:var(--fs-xs);line-height:1.6;display:flex;flex-direction:column;gap:3px;">
                    <li v-for="(b, idx) in g.bullets" :key="idx">{{ b }}</li>
                  </ul>
                  <pre
                    v-if="g.quickCmd"
                    class="code-pane selectable"
                    style="margin-top:auto;"
                    @click="copyArbitraryText(g.quickCmd!, '已复制排障测试命令')"
                  >{{ g.quickCmd }}</pre>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- VIEW 7: ATOMIC SNAPSHOTS & ROLLBACK TIMELINE -->
        <div v-else-if="activeView === 'snapshots'" class="hsplit master-narrow">
          <div class="pane-scroll">
            <div class="group-header">
              <span class="group-header-title">事务前自动备份时间轴 ({{ snapshots.length }})</span>
              <button type="button" class="btn" style="height:24px;" :disabled="busy" @click="refresh">
                <RefreshCw :size="12" />刷新
              </button>
            </div>

            <div v-if="snapshots.length" class="inset-card">
              <div
                v-for="(s, idx) in snapshots"
                :key="s.id"
                class="row-item interactive-row"
                :class="{ selected: selectedSnapshot?.id === s.id }"
                style="cursor:pointer;"
                @click="selectedSnapId = s.id"
              >
                <div class="row-lead">
                  <span class="squircle" :class="s.compatible && !s.legacy ? 'sq-purple' : 'sq-slate'">
                    <Clock :size="15" />
                  </span>
                  <div class="row-copy">
                    <strong>{{ date(s.createdAt) }} <span v-if="idx === 0" class="chip-tag tag-blue" style="height:17px;padding:0 5px;margin-left:4px;">最新</span></strong>
                    <small class="mono">{{ snapshotTarget(s) }}</small>
                  </div>
                </div>
              </div>
            </div>
            <div v-else class="inset-card empty-state">
              <span>{{ capabilities?.snapshots === false ? '当前只读模式不产生配置写入快照' : '暂无历史备份快照，首次修改代理开关前会自动创建原子快照' }}</span>
            </div>
          </div>

          <div class="split-divider" />

          <!-- Snapshot Inspector with Non-Wrapping Aligned Action Bar -->
          <aside class="pane-inspector" aria-label="快照元数据与回滚检查器">
            <template v-if="selectedSnapshot">
              <div style="display:flex;align-items:flex-start;justify-content:space-between;gap:10px;">
                <div style="min-width:0;flex:1;">
                  <strong style="font-size:var(--fs-lg);display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
                    快照 {{ date(selectedSnapshot.createdAt) }}
                  </strong>
                  <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
                    {{ selectedSnapshot.id }}
                  </span>
                </div>
                <button
                  type="button"
                  class="btn btn-primary"
                  style="flex-shrink:0;"
                  :disabled="readOnly || busy || selectedSnapshot.legacy || !selectedSnapshot.compatible"
                  @click="restore(selectedSnapshot)"
                >
                  <Undo2 :size="13" />还原到此快照…
                </button>
              </div>

              <div class="inset-card">
                <div class="row-item" style="min-height:36px;">
                  <span class="kv-label">目标平台与网卡</span>
                  <span class="kv-val">{{ snapshotTarget(selectedSnapshot) }}</span>
                </div>
                <div class="row-item" style="min-height:36px;">
                  <span class="kv-label">兼容性校验</span>
                  <span class="chip-tag" :class="selectedSnapshot.compatible && !selectedSnapshot.legacy ? 'tag-ok' : 'tag-warn'">
                    {{ selectedSnapshot.legacy ? '旧版格式不可自动还原' : selectedSnapshot.compatible ? '校验通过 · 可安全还原' : selectedSnapshot.reason || '平台不兼容' }}
                  </span>
                </div>
              </div>

              <pre class="code-pane selectable" style="flex:1;"># 原子备份恢复安全保障
snapshot_id = "{{ selectedSnapshot.id }}"
target_env  = "{{ snapshotTarget(selectedSnapshot) }}"
created_at  = "{{ selectedSnapshot.createdAt }}"

# 安全不变量:
# 1. 校验普通文件描述符与目录锚点，拒绝符号链接或跨目录篡改
# 2. 仅回滚快照记录的受管字段，保留用户其他 Git / npm 配置项与文件权限</pre>
            </template>
            <div v-else class="inset-card empty-state" style="margin:auto 0;">
              <span>每次开启或关闭代理前都会自动保存快照备份，选择左侧快照可查看详情并一键回滚。</span>
            </div>
          </aside>
        </div>
      </div>
    </section>

    <!-- ==================== 3. Bottom 26px Native Status Bar ==================== -->
    <footer class="app-statusbar">
      <div class="sb-group">
        <span class="sb-item">
          <span class="status-dot" :class="!proxyOn ? '' : dashboard?.httpReachable === false ? 'warn' : 'on'" />
          <span>{{ heroTitle }} · HTTP {{ draft.http }}{{ draft.socks ? ` / SOCKS ${draft.socks}` : '' }}</span>
        </span>
        <span class="sb-item sb-optional" style="color:var(--text-muted);">
          {{ caConfig.enabled ? `CA 证书注入已开启 (${caConfig.preset})` : '快捷键: ⌘K 命令面板 · ⌘1~7 切模块 · ⌘\\ 折叠侧栏' }}
        </span>
      </div>

      <div class="sb-group mono">
        <span v-if="capabilities?.traffic && liveOpen">↓ {{ bytes(speed.down) }}/s · ↑ {{ bytes(speed.up) }}/s</span>
        <span>快照: {{ snapshots.length }}</span>
        <span>{{ appVersion === 'preview' ? '预览版' : `v${appVersion || 'dev'}` }}</span>
      </div>
    </footer>

    <!-- ==================== Origin-Anchored Quick Endpoint Popover ==================== -->
    <Transition name="pop">
      <div
        v-if="quickEndpointOpen"
        class="anchored-popover"
        :style="{ top: quickPopPos.top + 'px', right: quickPopPos.right + 'px', width: '286px' }"
        role="region"
        aria-label="快捷代理预设与连通探测"
        @click.stop
      >
        <div style="display:flex;align-items:center;justify-content:space-between;">
          <strong style="font-size:var(--fs-xs);color:var(--text-sec);">快捷切换代理预设</strong>
          <button
            v-if="capabilities?.probe !== false"
            type="button"
            class="btn"
            style="height:22px;padding:0 7px;"
            :disabled="busy || detecting"
            @click="testCurrent"
          >
            <RefreshCw :size="11" :class="{ spin: detecting }" />测速
          </button>
        </div>

        <div class="inset-card">
          <button
            v-for="p in presets"
            :key="p.name"
            type="button"
            class="row-item interactive-row"
            :class="{ selected: draft.preset === p.name && draft.http === p.http }"
            style="width:100%;text-align:left;min-height:38px;"
            @click="choosePreset(p); quickEndpointOpen = false; if (!readOnly) saveAddress()"
          >
            <div class="row-copy">
              <strong>{{ p.name }}</strong>
              <small class="mono">{{ p.http }}</small>
            </div>
            <span class="chip-tag tag-blue">{{ p.badge }}</span>
          </button>
        </div>

        <div v-if="capabilities?.autoDetect" style="display:flex;gap:6px;">
          <button type="button" class="btn" style="flex:1;" :disabled="busy || detecting" @click="autoDetect(); quickEndpointOpen = false">
            <Sparkles :size="12" />嗅探本机端口
          </button>
          <button type="button" class="btn" style="flex:1;" @click="quickEndpointOpen = false; navigateView('network')">
            自定义端口…
          </button>
        </div>
      </div>
    </Transition>

    <!-- ==================== Native Right-Click Context Menu ==================== -->
    <Transition name="pop">
      <div
        v-if="ctxMenu.open"
        class="anchored-popover ctx-menu"
        :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px', right: 'auto' }"
        role="menu"
        aria-label="上下文快捷菜单"
        @click.stop
      >
        <button
          v-for="(it, idx) in ctxMenu.items"
          :key="idx"
          type="button"
          role="menuitem"
          class="ctx-item"
          @click="ctxMenu.open = false; it.run()"
        >
          <span>{{ it.label }}</span>
          <span v-if="it.hint" class="mono" style="opacity:0.65;">{{ it.hint }}</span>
        </button>
      </div>
    </Transition>

    <!-- ==================== High-Opacity Modal Sheets & Command Palette ==================== -->
    <StudioModals
      :capabilities="capabilities"
      :is-mac="isMac"
      :rust-tray-pilot="rustTrayPilot"
      :busy="busy"
      :working="working"
      :theme="theme"
      :app-version="appVersion"
      :show-spotlight="showSpotlight"
      :spotlight-actions="spotlightActions"
      :show-settings="showSettings"
      :prefs="prefs"
      :confirmed-prefs="confirmedPrefs"
      :saving-prefs="savingPrefs"
      :checking-update="checking"
      :check-text="checkText"
      :show-update="showUpdate"
      :update="update"
      :installing="installing"
      :progress-pct="progressPct"
      :progress="progress"
      :update-error="updateError"
      :main-notes="mainNotes"
      :other-notes="otherNotes"
      :editor="editor"
      :kind-text="kindText"
      :running-picker="runningPicker"
      :running-programs="runningPrograms"
      :process-plan="processPlan"
      :confirm-delete="confirmDelete"
      :confirm-restore="confirmRestore"
      :snapshot-target-text="confirmRestore ? snapshotTarget(confirmRestore.snapshot) : ''"
      :show-guide-modal="showGuideModal"
      @dismiss="dismiss"
      @close-spotlight="showSpotlight = false"
      @close-guide="showGuideModal = false"
      @set-theme="applyTheme"
      @toggle-pref="togglePrefKey"
      @check-update="checkUpdate()"
      @open-update="showSettings = false; showUpdate = true"
      @install-update="installUpdate"
      @later-update="laterUpdate"
      @open-url="openPage"
      @pick-for-editor="pickForEditor"
      @save-editor="saveEditor"
      @import-running="importRunning"
      @execute-plan="executePlan"
      @delete-app="deleteApp"
      @execute-restore="executeRestore"
      @copy-text="copyArbitraryText"
    />

    <!-- ==================== HUD Toast with One-Click Undo ==================== -->
    <Transition name="toast">
      <div v-if="notice" class="hud-toast" :class="{ error: notice.error }" role="status">
        <TriangleAlert v-if="notice.error" :size="15" style="color:var(--err);flex-shrink:0;" />
        <span v-else class="status-dot on" />
        <span style="line-height:1.4;">{{ notice.text }}</span>
        <button
          v-if="notice.undo && !readOnly"
          type="button"
          class="btn"
          style="height:22px;padding:0 8px;"
          :disabled="busy"
          @click="undo(notice.undo!)"
        >
          <Undo2 :size="12" />撤销
        </button>
        <button type="button" class="tb-icon-btn" style="width:22px;height:22px;" aria-label="关闭通知" @click="notice = undefined">
          <X :size="13" />
        </button>
      </div>
    </Transition>
  </div>
</template>
