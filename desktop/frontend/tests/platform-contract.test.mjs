import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { setImmediate } from 'node:timers/promises';
import vm from 'node:vm';
import { compileScript, parse } from '@vue/compiler-sfc';
import ts from 'typescript';
import * as vue from 'vue';

// Run the real consumer with Vue reactivity; Wails, timers and clipboard stay synthetic.
// This does not mount the DOM, execute shell commands or change machine configuration.
const filename = new URL('../src/App.vue', import.meta.url);
const { descriptor, errors } = parse(readFileSync(filename, 'utf8'));
assert.deepEqual(errors, []);
const script = ts.transpileModule(compileScript(descriptor, { id: 'platform-contract' }).content, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText;

test('toolbar exposes the quick preset, network selector, help, theme and refresh controls', () => {
  const controls = [];
  function visit(node, inToolbar = false) {
    if (inToolbar && (node.tag === 'button' || node.tag === 'select')) {
      controls.push(node.props.find(p => p.name === 'aria-label')?.value?.content);
    }
    for (const child of node.children ?? []) visit(child, inToolbar || node.tag === 'header');
  }
  visit(descriptor.template.ast);
  for (const label of ['快捷切换代理预设', 'macOS 系统网络服务选择', '打开排障锦囊', '切换深浅主题', '刷新状态']) {
    assert.ok(controls.includes(label), 'Missing toolbar control: ' + label);
  }
});

const MAC = { platform: 'darwin', scopes: ['system', 'git', 'npm'], apps: false, traffic: false, tray: false, autoUpdate: false, autoDetect: false, terminal: 'posix' };
const WINDOWS = { platform: 'windows', scopes: ['windows', 'git', 'npm', 'environment'], apps: true, traffic: true, tray: true, autoUpdate: true, autoDetect: true, terminal: 'powershell' };
const RUST = JSON.parse(readFileSync(new URL('./fixtures/tauri-capabilities.json', import.meta.url), 'utf8'));
const RUST_WRITE = JSON.parse(readFileSync(new URL('./fixtures/tauri-write-capabilities.json', import.meta.url), 'utf8'));
const COMMAND = 'synthetic command supplied by TerminalCommand';
const wire = value => value === undefined ? undefined : JSON.parse(JSON.stringify(value));

function deferred() {
  let resolve, reject;
  const promise = new Promise((a, b) => { resolve = a; reject = b; });
  return { promise, resolve, reject };
}

async function settle() {
  await vue.nextTick();
  await setImmediate();
  await vue.nextTick();
}

function harness(t, caps = MAC, options = {}) {
  const calls = [], runtimeCalls = [], mounted = [], unmounted = [], events = new Map();
  const intervals = new Map(), timeouts = new Map(), copied = { native: [], browser: [] };
  const storage = new Map([['ps-favorites', options.favorites ?? 'null']]);
  const snapshot = { id: 'snapshot.json', createdAt: '2026-12-06T02:00:00Z', legacy: false, platform: caps.platform, compatible: true, ...(caps.platform === 'darwin' ? { networkServiceName: 'Wi-Fi' } : {}) };
  const data = {
    settings: { http: '127.0.0.1:7897', socks: '', preset: 'Clash', ...(caps.platform === 'darwin' ? { networkService: 'wifi-id' } : {}) },
    scopes: caps.scopes.map(id => ({ id, readable: true, enabled: false, values: {}, ...(id === 'system' ? { summary: '手动代理已关闭；PAC 已启用' } : {}) })),
    networkServices: caps.platform === 'darwin' ? [{ id: 'wifi-id', name: 'Wi-Fi', enabled: true }, { id: 'ethernet-id', name: 'Ethernet', enabled: true }] : [],
    httpReachable: true, socksReachable: false, updatedAt: snapshot.createdAt, dataDir: '/synthetic',
  };
  const snapshots = options.snapshots ?? [snapshot];
  const reports = { Restore: { backup: '', results: [{ scope: 'git', success: true, message: 'updated' }] } };
  const handlers = {
    Capabilities: () => caps,
    Dashboard: () => data,
    ListSnapshots: () => snapshots,
    ListApps: () => [],
    AppVersion: () => 'test',
    GetPrefs: () => ({ closeToTray: true, autoUpdate: options.autoUpdate ?? false }),
    SetTrayState: () => {},
    Traffic: () => [],
    TrafficHistory: () => ({ rows: [], warning: '', timezone: 'local' }),
    DetectProxy: () => ({ found: false, software: '', http: '', socks: '', internet: false, latencyMs: 0, message: '', candidates: [] }),
    CheckUpdate: () => ({ current: 'test', latest: '', available: false, notes: '', page: '', size: 0 }),
    TerminalCommand: () => COMMAND,
    SaveSettings: settings => { data.settings = settings; },
    Apply: (ids, enabled) => {
      for (const scope of data.scopes) if (ids.includes(scope.id)) scope.enabled = enabled;
      return reports.Apply ?? { backup: snapshot.id, results: ids.map(scope => ({ scope, success: true, message: 'updated' })) };
    },
    Restore: () => reports.Restore,
    ...options.handlers,
  };
  const api = new Proxy({}, { get: (_, method) => async (...input) => {
    const args = wire(input);
    calls.push({ method, args });
    assert.equal(typeof handlers[method], 'function', `Unexpected API call: ${method}`);
    return wire(await handlers[method](...args));
  } });
  const runtime = {
    WindowIsMaximised: async () => { runtimeCalls.push('WindowIsMaximised'); return false; },
    EventsOn: (name, callback) => { events.set(name, callback); return () => events.delete(name); },
  };
  const nativeClipboard = options.nativeClipboard === undefined ? () => true : options.nativeClipboard;
  if (nativeClipboard !== null) runtime.ClipboardSetText = async command => { copied.native.push(command); return nativeClipboard(command); };
  let nextTimer = 0;
  const addTimer = timers => (callback, delay) => { const id = ++nextTimer; timers.set(id, { callback, delay }); return id; };
  const location = { hash: options.hash ?? '#proxy', pathname: '/', search: '' };
  const moduleCache = new Map();
  const loadStudioTs = (relPath, baseUrl = filename) => {
    const targetUrl = new URL(relPath.endsWith('.ts') ? relPath : `${relPath}.ts`, baseUrl);
    if (moduleCache.has(targetUrl.href)) return moduleCache.get(targetUrl.href);
    const modExports = {};
    moduleCache.set(targetUrl.href, modExports);
    const code = ts.transpileModule(readFileSync(targetUrl, 'utf8'), {
      compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
    }).outputText;
    vm.runInNewContext(code, {
      exports: modExports,
      module: { exports: modExports },
      localStorage: { getItem: key => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) },
      URL,
      encodeURIComponent,
      require: sub => loadStudioTs(sub, targetUrl),
    }, { filename: targetUrl.pathname });
    return modExports;
  };
  const exports = {};
  const context = {
    exports, module: { exports }, location,
    require: name => {
      if (name === 'vue') return { ...vue, onMounted: fn => mounted.push(fn), onUnmounted: fn => unmounted.push(fn) };
      if (name === './api') return { api, preview: false };
      if (name === 'lucide-vue-next') return new Proxy({}, { get: (_, icon) => icon });
      if (name.startsWith('./components/') && name.endsWith('.vue')) return { name };
      if (name.startsWith('./studio/')) return loadStudioTs(name);
      throw new Error(`Unexpected import: ${name}`);
    },
    window: { runtime: options.noWailsRuntime ? undefined : runtime, addEventListener() {}, removeEventListener() {} },
    document: { addEventListener() {}, removeEventListener() {} },
    history: { replaceState: (_, __, url) => { location.hash = `#${url.split('#')[1]}`; } },
    localStorage: { getItem: key => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) },
    navigator: { clipboard: { writeText: async command => { copied.browser.push(command); await options.browserClipboard?.(command); } } },
    setTimeout: addTimer(timeouts), clearTimeout: id => timeouts.delete(id),
    setInterval: addTimer(intervals), clearInterval: id => intervals.delete(id),
  };
  vm.runInNewContext(script, context, { filename: filename.pathname });
  const scope = vue.effectScope();
  const state = scope.run(() => context.module.exports.default.setup({}, { expose() {} }));
  t.after(() => { unmounted.forEach(fn => fn()); scope.stop(); });
  return {
    state, data, snapshot, snapshots, reports, handlers, calls, runtimeCalls, events, intervals, timeouts, copied, location,
    count: method => calls.filter(call => call.method === method).length,
    mount: () => mounted.forEach(fn => fn()),
    async fire(timers, delay) { for (const timer of [...timers.values()]) if (timer.delay === delay) await timer.callback(); await settle(); },
  };
}

async function boot(t, caps = MAC, options = {}) {
  const h = harness(t, caps, options);
  h.mount(); await settle();
  assert.equal(h.state.busy.value, false);
  return h;
}

test('Rust readonly startup skips backups, system features and platform side effects', async t => {
  const h = await boot(t, RUST, { hash: '#apps', favorites: '["system","git","npm"]' });
  assert.equal(h.state.readOnly.value, true);
  assert.equal(h.state.page.value, 'proxy');
  assert.deepEqual(wire(h.state.scopes.value.map(scope => scope.id)), ['git', 'npm']);
  assert.deepEqual(wire(h.state.favorites.value), ['git', 'npm']);
  assert.deepEqual(h.calls.map(call => call.method), ['Capabilities', 'Dashboard', 'AppVersion']);
  assert.deepEqual(h.runtimeCalls, []);
  assert.equal(h.events.size, 0); assert.equal(h.intervals.size, 0);
});

test('Rust readonly guards every direct proxy write and restore action', async t => {
  const h = await boot(t, RUST), before = h.calls.length;
  h.state.draft.http = '127.0.0.1:8888';
  h.state.toggleMaster(); h.state.toggleScope(h.state.scopes.value[0]); h.state.saveAddress();
  h.state.undo(h.snapshot.id); h.state.restore(h.snapshot); h.state.requestRestore(h.snapshot);
  h.state.confirmRestore.value = { snapshot: h.snapshot, undo: false };
  h.state.executeRestore(); h.state.selectNetworkService({ target: { value: 'other' } });
  await assert.rejects(h.state.applyScopes(['git'], true), /只读/);
  await settle();
  assert.equal(h.calls.length, before);
  assert.equal(h.state.settingsChanged.value, true);
});

test('Rust readonly keeps refresh and terminal copy using the current draft', async t => {
  const h = await boot(t, RUST, { nativeClipboard: null });
  h.state.draft.http = '127.0.0.1:8888';
  await h.state.copyCommand(); await settle();
  await h.state.refresh(); await settle();
  assert.equal(h.calls.find(call => call.method === 'TerminalCommand').args[0].http, '127.0.0.1:8888');
  assert.deepEqual(h.copied.browser, [COMMAND]);
  assert.equal(h.count('Dashboard'), 2);
  for (const method of ['SaveSettings', 'Apply', 'Restore', 'ListSnapshots', 'TestHTTPProxy']) assert.equal(h.count(method), 0, method);
});

test('Rust manual test uses the draft once without saving or changing proxy settings', async t => {
  for (const caps of [RUST, RUST_WRITE]) {
    const gate = deferred();
    const h = await boot(t, caps, { handlers: { TestHTTPProxy: () => gate.promise } });
    assert.equal(h.count('TestHTTPProxy'), 0);
    const before = wire(h.data.settings);
    h.state.draft.http = '127.0.0.1:8888';
    h.state.testCurrent(); h.state.testCurrent();
    await settle();
    assert.equal(h.count('TestHTTPProxy'), 1);
    assert.equal(h.calls.find(call => call.method === 'TestHTTPProxy').args[0].http, '127.0.0.1:8888');
    assert.equal(h.state.detecting.value, true);
    gate.resolve({ success: false, message: '本地夹具拒绝 CONNECT', durationMs: 1 });
    await settle();
    assert.equal(h.state.detecting.value, false);
    assert.equal(h.state.probeText.value.ok, false);
    assert.match(h.state.probeText.value.text, /本地夹具拒绝/);
    assert.deepEqual(wire(h.data.settings), before);
    assert.equal(h.count('SaveSettings'), 0); assert.equal(h.count('Apply'), 0);
  }
});

test('manual test stays closed without capabilities and supports older probe-false backends', async t => {
  const h = harness(t, RUST);
  h.state.testCurrent(); await settle(); assert.equal(h.count('TestHTTPProxy'), 0);
  const old = await boot(t, { ...RUST, probe: false });
  old.state.testCurrent(); await settle(); assert.equal(old.count('TestHTTPProxy'), 0);
});

test('manual test renders success and transport failure and clears its busy state', async t => {
  const h = await boot(t, RUST, { handlers: { TestHTTPProxy: () => ({ success: true, durationMs: 15 }) } });
  h.state.testCurrent(); await settle();
  assert.equal(h.state.probeText.value.text, '可以上网 · 15 ms');
  h.handlers.TestHTTPProxy = () => { throw new Error('fixture transport error'); };
  h.state.testCurrent(); await settle();
  assert.equal(h.state.probeText.value.ok, false);
  assert.match(h.state.probeText.value.text, /fixture transport error/);
  assert.equal(h.state.detecting.value, false);
});

test('Rust write pilot restores system selection, backups and guarded writes', async t => {
  const h = await boot(t, RUST_WRITE);
  assert.equal(h.state.rustWritePilot.value, true);
  assert.equal(h.state.readOnly.value, false);
  assert.equal(h.count('ListSnapshots'), 1);
  assert.deepEqual(wire(h.state.scopes.value.map(scope => scope.id)), ['system', 'git', 'npm']);
  h.state.toggleScope(h.state.scopes.value.find(scope => scope.id === 'git')); await settle();
  assert.equal(h.count('Apply'), 1);
  h.state.restore(h.snapshot); assert.equal(h.count('Restore'), 0);
  h.state.executeRestore(); await settle();
  assert.equal(h.count('Restore'), 1);
  assert.equal(h.count('TestHTTPProxy'), 0);
});

test('Capabilities resolves before any other API or platform startup work', async t => {
  const gate = deferred(), h = harness(t, MAC, { handlers: { Capabilities: () => gate.promise } });
  h.mount(); await settle();
  assert.deepEqual(h.calls.map(call => call.method), ['Capabilities']);
  assert.equal(h.intervals.size, 0);
  gate.resolve(MAC); await settle();
  assert.equal(h.count('Dashboard'), 1);
});

test('failed capability lookup leaves actions and platform startup closed', async t => {
  const h = await boot(t, MAC, { handlers: { Capabilities: () => { throw new Error('capability failure'); } } });
  h.state.toggleMaster(); await settle();
  assert.deepEqual(h.calls.map(call => call.method), ['Capabilities']);
  assert.equal(h.state.notice.value.error, true);
});

test('macOS skips unsupported startup APIs, events, timers and direct feature actions', async t => {
  const h = await boot(t);
  const before = h.calls.length;
  h.state.addApp(); h.state.openRunning(); h.state.installUpdate();
  await h.state.autoDetect(); await h.state.refreshTraffic(); await h.state.refreshHistory(); await h.state.checkUpdate();
  assert.equal(h.calls.length, before);
  for (const method of ['ListApps', 'Traffic', 'TrafficHistory', 'SetTrayState', 'CheckUpdate', 'GetPrefs', 'DetectProxy']) assert.equal(h.count(method), 0, method);
  assert.deepEqual(h.runtimeCalls, []);
  assert.equal(h.events.size, 0);
  assert.equal(h.intervals.size, 0);
});

for (const [hash, favorites, expected] of [
  ['#apps', '["windows","environment","git"]', ['git']],
  ['#traffic', '{broken-json', ['system', 'git']],
  ['#apps', '[null,4,"system","system","environment"]', ['system']],
]) test(`macOS normalizes ${hash} and favorites ${favorites}`, async t => {
  const h = await boot(t, MAC, { hash, favorites });
  assert.equal(h.state.page.value, 'proxy');
  assert.equal(h.location.hash, '#proxy');
  assert.deepEqual(wire(h.state.favorites.value), expected);
});

test('manual proxy state preserves the PAC summary and unreadable states are explicit', async t => {
  const h = await boot(t);
  assert.equal(h.state.heroTitle.value, '手动代理已关闭');
  assert.match(h.state.scopeHint(h.state.scopes.value[0]), /PAC 已启用/);
  Object.assign(h.data.scopes[0], { readable: false, error: 'synthetic read denial' });
  await h.state.refresh();
  assert.equal(h.state.heroTitle.value, '部分状态无法读取');
  h.state.toggleScope(h.state.scopes.value[0]); await settle();
  assert.equal(h.count('Apply'), 0);
});

test('switching services saves the full draft before reading and clears the previous service', async t => {
  const h = await boot(t), saved = deferred(), read = deferred();
  h.state.draft.http = '127.0.0.1:8888';
  h.handlers.SaveSettings = async settings => { await saved.promise; h.data.settings = settings; };
  h.handlers.Dashboard = () => read.promise;
  const before = h.calls.length;
  h.state.selectNetworkService({ target: { value: 'ethernet-id' } }); await settle();
  assert.deepEqual(h.calls.slice(before).map(call => call.method), ['SaveSettings']);
  assert.equal(h.state.dashboard.value.settings.networkService, 'wifi-id');
  assert.equal(h.calls.at(-1).args[0].http, '127.0.0.1:8888');
  assert.equal(h.calls.at(-1).args[0].networkService, 'ethernet-id');
  saved.resolve(); await settle();
  assert.equal(h.state.dashboard.value, undefined);
  assert.equal(h.state.busy.value, true);
  read.resolve(h.data); await settle();
  assert.equal(h.state.dashboard.value.settings.networkService, 'ethernet-id');
  assert.equal(h.state.draft.networkService, 'ethernet-id');
  assert.equal(h.state.settingsChanged.value, false);
});

test('a rejected service save retains the old selection and does not read or apply', async t => {
  const h = await boot(t), select = { value: 'ethernet-id' };
  h.handlers.SaveSettings = () => { throw new Error('save rejected'); };
  h.state.selectNetworkService({ target: select }); await settle();
  assert.equal(select.value, 'wifi-id');
  assert.equal(h.state.draft.networkService, 'wifi-id');
  assert.equal(h.count('Dashboard'), 1);
  assert.equal(h.count('Apply'), 0);
  assert.equal(h.state.notice.value.error, true);
});

test('failed reads clear stale state and disable both master and scope Apply entry points', async t => {
  const h = await boot(t), oldScope = h.state.scopes.value[0];
  h.handlers.Dashboard = () => { throw new Error('read failure'); };
  h.state.selectNetworkService({ target: { value: 'ethernet-id' } }); await settle();
  assert.equal(h.state.dashboard.value, undefined);
  assert.equal(h.state.heroTitle.value, '状态读取失败');
  h.state.toggleMaster(); h.state.toggleScope(oldScope); await settle();
  assert.equal(h.count('Apply'), 0);
});

for (const entry of ['master', 'scope']) test(`dirty ${entry} action saves once and awaits persistence before Apply`, async t => {
  const h = await boot(t), saved = deferred();
  h.state.draft.http = '127.0.0.1:8888';
  h.handlers.SaveSettings = async settings => { await saved.promise; h.data.settings = settings; };
  if (entry === 'master') h.state.toggleMaster();
  else h.state.toggleScope(h.state.scopes.value.find(scope => scope.id === 'git'));
  await settle();
  assert.equal(h.count('SaveSettings'), 1);
  assert.equal(h.count('Apply'), 0);
  saved.resolve(); await settle();
  assert.equal(h.count('SaveSettings'), 1);
  assert.equal(h.count('Apply'), 1);
  const apply = h.calls.find(call => call.method === 'Apply');
  assert.equal(apply.args[2].http, '127.0.0.1:8888');
  assert.equal(apply.args[2].networkService, 'wifi-id');
  assert.equal(h.state.settingsChanged.value, false);
});

test('failure to persist a dirty draft prevents Apply', async t => {
  const h = await boot(t);
  h.state.draft.http = '127.0.0.1:8888';
  h.handlers.SaveSettings = () => { throw new Error('save rejected'); };
  h.state.toggleMaster(); await settle();
  assert.equal(h.count('Apply'), 0);
  assert.equal(h.state.notice.value.error, true);
});

test('saving an address for enabled scopes persists once before applying', async t => {
  const h = await boot(t);
  h.data.scopes.find(scope => scope.id === 'git').enabled = true;
  await h.state.refresh();
  h.state.draft.http = '127.0.0.1:8888';
  h.state.saveAddress(); await settle();
  assert.equal(h.count('SaveSettings'), 1);
  assert.equal(h.count('Apply'), 1);
  assert.equal(h.state.settingsChanged.value, false);
});

test('incompatible and legacy snapshots cannot enter restore confirmation', async t => {
  const h = await boot(t);
  for (const patch of [{ compatible: false, reason: 'different platform' }, { legacy: true }]) {
    h.state.restore({ ...h.snapshot, ...patch });
    assert.equal(h.state.confirmRestore.value, undefined);
    assert.equal(h.state.notice.value.error, true);
  }
  assert.equal(h.count('Restore'), 0);
});

for (const [name, results, message, error] of [
  ['partial failure', [{ scope: 'git', success: true, message: 'updated' }, { scope: 'npm', success: false, message: 'readback failed' }], /readback failed/, true],
  ['empty results', [], /没有返回处理结果/, true],
  ['null results', null, /没有返回处理结果/, true],
  ['success', [{ scope: 'git', success: true, message: 'updated' }], /已恢复到该备份.*Wi-Fi/, false],
]) test(`Restore confirms the target and reports ${name} truthfully`, async t => {
  const h = await boot(t);
  h.reports.Restore.results = results;
  h.state.restore(h.snapshot);
  assert.equal(h.count('Restore'), 0);
  assert.equal(h.state.snapshotTarget(h.state.confirmRestore.value.snapshot), 'macOS · Wi-Fi');
  h.state.executeRestore(); await settle();
  assert.equal(h.count('Restore'), 1);
  assert.equal(h.state.notice.value.error, error);
  assert.match(h.state.notice.value.text, message);
  if (error) assert.doesNotMatch(h.state.notice.value.text, /已恢复到该备份/);
});

test('Restore transport rejection produces an error without a success message', async t => {
  const h = await boot(t);
  h.handlers.Restore = () => { throw new Error('restore transport rejected'); };
  h.state.restore(h.snapshot); h.state.executeRestore(); await settle();
  assert.equal(h.state.notice.value.error, true);
  assert.match(h.state.notice.value.text, /restore transport rejected/);
  assert.doesNotMatch(h.state.notice.value.text, /已恢复|已撤销/);
  assert.equal(h.state.busy.value, false);
});

test('successful Restore with a failed refresh remains an error requiring inspection', async t => {
  const h = await boot(t);
  h.handlers.Dashboard = () => { throw new Error('refresh rejected'); };
  h.state.restore(h.snapshot); h.state.executeRestore(); await settle();
  assert.equal(h.state.notice.value.error, true);
  assert.match(h.state.notice.value.text, /状态刷新失败/);
  assert.equal(h.state.dashboard.value, undefined);
});

test('Undo fetches uncached metadata and waits for confirmation before Restore', async t => {
  const h = await boot(t, MAC, { snapshots: [] }), metadata = deferred();
  h.handlers.ListSnapshots = () => metadata.promise;
  h.state.undo(h.snapshot.id); await settle();
  assert.equal(h.count('ListSnapshots'), 2);
  assert.equal(h.state.confirmRestore.value, undefined);
  assert.equal(h.count('Restore'), 0);
  metadata.resolve([h.snapshot]); await settle();
  assert.equal(h.state.confirmRestore.value.undo, true);
  assert.equal(h.state.snapshotTarget(h.state.confirmRestore.value.snapshot), 'macOS · Wi-Fi');
  assert.equal(h.count('Restore'), 0);
  h.state.executeRestore(); await settle();
  assert.equal(h.count('Restore'), 1);
  assert.equal(h.state.notice.value.error, false);
  assert.match(h.state.notice.value.text, /已撤销.*Wi-Fi/);
});

test('Undo refuses missing or incompatible metadata without attempting Restore', async t => {
  const h = await boot(t, MAC, { snapshots: [] });
  h.state.undo('missing.json'); await settle();
  assert.match(h.state.notice.value.text, /没有找到该备份/);
  h.snapshots.push({ ...h.snapshot, compatible: false, reason: 'different platform' });
  h.state.undo(h.snapshot.id); await settle();
  assert.equal(h.state.confirmRestore.value, undefined);
  assert.equal(h.state.notice.value.error, true);
  assert.equal(h.count('Restore'), 0);
});

test('terminal copy forwards the draft and prefers the native Wails clipboard', async t => {
  const h = await boot(t);
  h.state.draft.http = '127.0.0.1:8888';
  await h.state.copyCommand(); await settle();
  assert.equal(h.calls.find(call => call.method === 'TerminalCommand').args[0].http, '127.0.0.1:8888');
  assert.equal(h.calls.find(call => call.method === 'TerminalCommand').args[0].networkService, 'wifi-id');
  assert.deepEqual(h.copied.native, [COMMAND]);
  assert.deepEqual(h.copied.browser, []);
  assert.equal(h.state.notice.value.error, false);
  assert.match(h.state.notice.value.text, /已复制.*zsh \/ bash/);
});

test('terminal copy uses the browser clipboard only when the native method is absent', async t => {
  const h = await boot(t, MAC, { nativeClipboard: null });
  await h.state.copyCommand(); await settle();
  assert.deepEqual(h.copied.native, []);
  assert.deepEqual(h.copied.browser, [COMMAND]);
  assert.equal(h.state.notice.value.error, false);
});

for (const [name, options] of [
  ['native false', { nativeClipboard: () => false }],
  ['native rejection', { nativeClipboard: () => { throw new Error('native denied'); } }],
  ['browser rejection', { nativeClipboard: null, browserClipboard: () => { throw new Error('browser denied'); } }],
]) test(`clipboard ${name} reports failure without claiming success or falling back`, async t => {
  const h = await boot(t, MAC, options);
  await h.state.copyCommand(); await settle();
  assert.equal(h.state.notice.value.error, true);
  assert.match(h.state.notice.value.text, /剪贴板不可用/);
  assert.doesNotMatch(h.state.notice.value.text, /已复制/);
  if (options.nativeClipboard !== null) assert.deepEqual(h.copied.browser, []);
});

test('Windows retains supported pages, scopes, startup APIs, tray events and polling', async t => {
  const h = await boot(t, WINDOWS, { hash: '#apps', favorites: '["system"]', autoUpdate: true });
  assert.equal(h.state.page.value, 'apps');
  assert.deepEqual(wire(h.state.scopes.value.map(scope => scope.id)), WINDOWS.scopes);
  assert.deepEqual(wire(h.state.favorites.value), ['windows', 'git']);
  for (const method of ['ListApps', 'Traffic', 'GetPrefs', 'DetectProxy', 'SetTrayState']) assert.ok(h.count(method) > 0, method);
  assert.deepEqual(h.runtimeCalls, ['WindowIsMaximised']);
  assert.deepEqual([...h.events.keys()].sort(), ['tray:toggle-proxy', 'update:progress']);
  assert.equal(h.intervals.size, 2);
  await h.fire(h.timeouts, 1500);
  assert.equal(h.count('CheckUpdate'), 1);
  for (let tick = 0; tick < 3; tick++) await h.fire(h.intervals, 2000);
  assert.equal(h.count('ListApps'), 2);
  assert.equal(h.count('Traffic'), 4);
  h.state.page.value = 'traffic'; await settle();
  assert.equal(h.count('TrafficHistory'), 1);
});

test('Rust menu-bar pilot starts only its session UI APIs and never Windows tray events or proxy mutation', async t => {
  for (const caps of [RUST, RUST_WRITE]) {
    const h = await boot(t, { ...caps, tray: true }, { noWailsRuntime: true, handlers: { SetPrefs: () => {} } });
    assert.equal(h.state.rustTrayPilot.value, true);
    assert.equal(h.count('GetPrefs'), 1);
    assert.ok(h.count('SetTrayState') > 0);
    assert.equal(h.events.size, 0); assert.equal(h.intervals.size, 0);
    h.state.prefs.closeToTray = false; await h.state.savePrefs(); await settle();
    assert.deepEqual(h.calls.find(call => call.method === 'SetPrefs').args, [{ closeToTray: false, autoUpdate: false }]);
    for (const method of ['SaveSettings', 'Apply', 'Restore', 'CheckUpdate', 'DetectProxy']) assert.equal(h.count(method), 0, method);
  }
});

test('failed session preference changes restore the confirmed toggle and report the failure', async t => {
  const h = await boot(t, { ...RUST, tray: true }, { noWailsRuntime: true, handlers: { SetPrefs: () => { throw new Error('session preference failure'); } } });
  h.state.prefs.closeToTray = false; await h.state.savePrefs(); await settle();
  assert.equal(h.state.prefs.closeToTray, true);
  assert.equal(h.state.savingPrefs.value, false);
  assert.equal(h.state.notice.value.error, true);
  assert.equal(h.count('SaveSettings'), 0);
});

test('failed preference reads never send guessed defaults to the session', async t => {
  const h = await boot(t, { ...RUST, tray: true }, { noWailsRuntime: true, handlers: { GetPrefs: () => { throw new Error('preference read failure'); }, SetPrefs: () => {} } });
  h.state.prefs.closeToTray = false; await h.state.savePrefs(); await settle();
  assert.equal(h.state.confirmedPrefs.value, undefined);
  assert.equal(h.count('SetPrefs'), 0);
});
