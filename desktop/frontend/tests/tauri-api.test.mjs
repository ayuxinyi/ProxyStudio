import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';
import ts from 'typescript';
import { createTauriBackend } from '../src/tauri-api.ts';

const fixture = name => JSON.parse(readFileSync(new URL(`./fixtures/tauri-${name}.json`, import.meta.url), 'utf8'));
const settings = fixture('dashboard').settings;
const WRITE = JSON.parse(readFileSync(new URL('./fixtures/tauri-write-capabilities.json', import.meta.url), 'utf8'));

test('Tauri maps exactly four supported methods and preserves terminal arguments', async () => {
  const calls = [], values = { capabilities: fixture('capabilities'), dashboard: fixture('dashboard'), app_version: '3.6.2-rust-readonly', terminal_command: 'export HTTP_PROXY=test' };
  const api = createTauriBackend(async (command, args) => { calls.push({ command, args }); return structuredClone(values[command]); });
  assert.deepEqual(await api.Capabilities(), values.capabilities);
  assert.deepEqual(await api.Dashboard(), values.dashboard);
  assert.equal(await api.AppVersion(), values.app_version);
  assert.equal(await api.TerminalCommand(settings), values.terminal_command);
  assert.deepEqual(calls, [{ command: 'capabilities', args: undefined }, { command: 'dashboard', args: undefined }, { command: 'app_version', args: undefined }, { command: 'terminal_command', args: { settings } }]);
});

test('unsupported Tauri operations reject locally without sending IPC', async () => {
  let calls = 0;
  const api = createTauriBackend(async () => { calls++; throw new Error('unexpected IPC'); });
  const supported = ['Capabilities', 'Dashboard', 'AppVersion', 'TerminalCommand'];
  for (const [method, fn] of Object.entries(api)) {
    if (!supported.includes(method)) await assert.rejects(fn(settings), /仅支持只读操作/, method);
  }
  assert.equal(calls, 0);
});

test('capabilities reject missing, writable or incompatible native contracts', async () => {
  for (const patch of [null, {}, { readOnly: false }, { snapshots: true }, { probe: null }, { platform: 'windows' }, { terminal: 'powershell' }, { scopes: ['system', 'git', 'npm'] }, { scopes: ['npm', 'git'] }, { scopes: [['git'], 'npm'] }, { apps: true }, { tray: null }]) {
    const value = patch === null ? null : { ...fixture('capabilities'), ...patch };
    if (patch && !Object.keys(patch).length) delete value.autoDetect;
    await assert.rejects(createTauriBackend(async () => value).Capabilities(), /无效数据/);
  }
});

test('dashboard accepts explicit unreadable states and tolerates additive fields', async () => {
  const value = fixture('dashboard');
  value.scopes[0] = { id: 'git', readable: false, enabled: false, error: 'synthetic denial', values: null };
  value.futureField = 'ignored';
  assert.deepEqual(await createTauriBackend(async () => value).Dashboard(), value);
});

test('dashboard accepts checked TCP reachability while retaining the old unchecked contract', async () => {
  for (const [checked, http, socks] of [[false, false, false], [true, false, false], [true, true, false], [true, false, true], [true, true, true]]) {
    const value = fixture('dashboard');
    Object.assign(value, { reachabilityChecked: checked, httpReachable: http, socksReachable: socks });
    value.settings.socks = socks ? '127.0.0.1:7898' : '';
    assert.deepEqual(await createTauriBackend(async () => value).Dashboard(), value);
  }
});

test('dashboard rejects malformed, missing and inconsistent states', async () => {
  const changes = [
    value => { delete value.settings; },
    value => { value.settings.http = null; },
    value => { value.settings.networkService = false; },
    value => { value.networkServices = [{}]; },
    value => { delete value.reachabilityChecked; },
    value => { value.reachabilityChecked = 1; },
    value => { value.httpReachable = null; },
    value => { value.socksReachable = 'true'; },
    value => { value.reachabilityChecked = true; value.socksReachable = true; value.settings.socks = ''; },
    value => { value.httpReachable = true; },
    value => { value.updatedAt = 'invalid'; },
    value => { delete value.dataDir; },
    value => { value.scopes.push({ id: 'system' }); },
    value => { value.scopes[0].id = 'system'; },
    value => { value.scopes[0].readable = false; },
    value => { value.scopes[0].enabled = false; },
    value => { value.scopes[0].values = null; },
    value => { delete value.scopes[0].values['http.proxy']; },
    value => { value.scopes[0].values['http.proxy'].items = [true]; },
    value => { value.scopes[0].values['http.proxy'].items = []; },
    value => { value.scopes[0].values['https.proxy'].items = []; },
    value => { value.scopes[0].error = 'read failed'; },
    value => { value.scopes[0] = { id: 'git', readable: false, enabled: false, values: null }; },
  ];
  for (const change of changes) {
    const value = fixture('dashboard'); change(value);
    await assert.rejects(createTauriBackend(async () => value).Dashboard(), /无效数据/);
  }
});

test('Tauri preserves transport failures and rejects malformed scalar responses', async () => {
  const failure = new Error('native transport failed');
  const api = createTauriBackend(async () => { throw failure; });
  for (const method of ['Capabilities', 'Dashboard', 'AppVersion', 'TerminalCommand']) await assert.rejects(api[method](settings), error => error === failure);
  for (const value of [null, '', 7, {}]) {
    const invalid = createTauriBackend(async () => value);
    await assert.rejects(invalid.AppVersion(), /无效数据/);
    await assert.rejects(invalid.TerminalCommand(settings), /无效数据/);
  }
});

const apiFile = new URL('../src/api.ts', import.meta.url);
const script = ts.transpileModule(readFileSync(apiFile, 'utf8'), { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText;
function select({ tauri = false, wails, invoke = async () => { throw new Error('native failure'); } } = {}) {
  const exports = {};
  vm.runInNewContext(script, {
    exports, module: { exports }, window: { go: wails ? { main: { App: wails } } : undefined }, location: { search: '' }, structuredClone,
    require: name => {
      if (name === '@tauri-apps/api/core') return { isTauri: () => tauri, invoke };
      if (name === './tauri-api') return { createTauriBackend };
      throw new Error(`Unexpected import: ${name}`);
    },
  }, { filename: apiFile.pathname });
  return exports;
}

test('runtime selection retains Wails and browser preview and prioritizes Tauri', async () => {
  const wails = { AppVersion: async () => 'wails' };
  const old = select({ wails });
  assert.equal(old.preview, false); assert.equal(old.api, wails);
  const browser = select();
  assert.equal(browser.preview, true); assert.equal(await browser.api.AppVersion(), 'preview');
  const native = select({ tauri: true, wails, invoke: async () => 'rust' });
  assert.equal(native.preview, false); assert.equal(await native.api.AppVersion(), 'rust');
});

test('a failed Tauri transport never falls through to Wails or preview', async () => {
  let wailsCalls = 0;
  const native = select({ tauri: true, wails: { Dashboard: async () => { wailsCalls++; } } });
  await assert.rejects(native.api.Dashboard(), /native failure/);
  assert.equal(native.preview, false); assert.equal(wailsCalls, 0);
});

test('write pilot unlocks only after validated capabilities and closes on refresh failure', async () => {
  const calls = [], response = { capabilities: WRITE, save_settings: null, apply: { backup: 'saved.json', results: [{ scope: 'git', success: true, message: 'verified' }] }, restore: { backup: 'undo.json', results: [{ scope: 'system', success: false, message: 'authorization canceled' }] }, list_snapshots: [{ id: 'saved.json', createdAt: '2026-12-06T02:00:00Z', legacy: false, platform: 'darwin', compatible: true }] };
  const api = createTauriBackend(async (command, args) => { calls.push({ command, args }); return response[command]; });
  await assert.rejects(api.Apply(['git'], true, settings), /只读/);
  assert.equal(calls.length, 0);
  await api.Capabilities(); await api.SaveSettings(settings);
  assert.deepEqual(await api.Apply(['git'], true, settings), response.apply);
  assert.deepEqual(await api.ListSnapshots(), response.list_snapshots);
  assert.equal((await api.Restore('saved.json')).results[0].success, false);
  assert.deepEqual(calls[2], { command: 'apply', args: { ids: ['git'], enabled: true, settings } });
  response.capabilities = null; await assert.rejects(api.Capabilities(), /无效数据/);
  const before = calls.length; await assert.rejects(api.SaveSettings(settings), /只读/); assert.equal(calls.length, before);
});

test('write pilot rejects malformed reports, snapshot metadata and mixed dashboard modes', async () => {
  let response = WRITE;
  const api = createTauriBackend(async () => response); await api.Capabilities();
  for (const report of [{ backup: '../outside.json', results: [] }, { backup: 'backup.json', results: [] }, { backup: 'backup.json', results: [{ scope: 'git', success: 'true', message: 'bad' }] }]) {
    response = report; await assert.rejects(api.Apply(['git'], true, settings), /无效数据/);
  }
  response = [{ id: '../outside.json', createdAt: '2026-12-06T02:00:00Z', platform: 'darwin', legacy: false, compatible: true }];
  await assert.rejects(api.ListSnapshots(), /无效数据/);
  response = fixture('dashboard'); await assert.rejects(api.Dashboard(), /无效数据/);
  response = true; await assert.rejects(api.SaveSettings(settings), /无效数据/);
});

test('manual proxy probe requires a validated capability independently of write mode', async () => {
  for (const caps of [fixture('capabilities'), WRITE]) {
    const calls = [];
    let capability = caps;
    const value = { endpoint: `http://${settings.http}`, target: 'https://www.gstatic.com/generate_204', success: false, message: 'HTTP 代理 CONNECT 返回 HTTP 407', durationMs: 12, checkedAt: '2026-12-06T04:00:00Z' };
    const api = createTauriBackend(async (command, args) => { calls.push({ command, args }); return command === 'capabilities' ? capability : value; });
    await assert.rejects(api.TestHTTPProxy(settings), /只读/);
    assert.equal(calls.length, 0);
    await api.Capabilities();
    assert.deepEqual(await api.TestHTTPProxy(settings), value);
    assert.deepEqual(calls[1], { command: 'test_http_proxy', args: { settings } });
    capability = { ...caps, probe: false }; await api.Capabilities();
    let before = calls.length; await assert.rejects(api.TestHTTPProxy(settings), /只读/); assert.equal(calls.length, before);
    capability = caps; await api.Capabilities();
    capability = null; await assert.rejects(api.Capabilities(), /无效数据/);
    before = calls.length; await assert.rejects(api.TestHTTPProxy(settings), /只读/); assert.equal(calls.length, before);
  }
});

test('manual probe validates success and failure responses without coercion or target substitution', async () => {
  const valid = { endpoint: `http://${settings.http}`, target: 'https://www.gstatic.com/generate_204', success: true, message: '测试目标返回 HTTP 204', durationMs: 0, checkedAt: '2026-12-06T04:00:00Z' };
  let value = valid;
  const api = createTauriBackend(async command => command === 'capabilities' ? fixture('capabilities') : value);
  await api.Capabilities();
  assert.deepEqual(await api.TestHTTPProxy(settings), valid);
  for (const patch of [null, { endpoint: 'http://other:80' }, { target: 'http://other.invalid/' }, { success: 'true' }, { message: null }, { message: '' }, { durationMs: -1 }, { durationMs: 0.5 }, { durationMs: Number.MAX_SAFE_INTEGER + 1 }, { checkedAt: 'bad' }]) {
    value = patch === null ? null : { ...valid, ...patch };
    await assert.rejects(api.TestHTTPProxy(settings), /无效数据/);
  }
  value = { ...valid }; delete value.durationMs;
  await assert.rejects(api.TestHTTPProxy(settings), /无效数据/);
});

test('a failed or pending capability refresh closes the manual probe gate', async () => {
  let fail = false, resolve;
  const api = createTauriBackend(async command => {
    assert.equal(command, 'capabilities');
    if (fail) return new Promise(r => { resolve = r; });
    return fixture('capabilities');
  });
  await api.Capabilities();
  fail = true;
  const pending = api.Capabilities();
  await assert.rejects(api.TestHTTPProxy(settings), /只读/);
  resolve(null); await assert.rejects(pending, /无效数据/);
  await assert.rejects(api.TestHTTPProxy(settings), /只读/);
});

test('tray IPC is enabled only by validated native session capabilities in either write mode', async () => {
  for (const readOnly of [true, false]) {
    let caps = { ...(readOnly ? fixture('capabilities') : WRITE), tray: true };
    const calls = [], values = { get_prefs: { closeToTray: true, autoUpdate: false }, set_prefs: null, set_tray_state: null };
    const api = createTauriBackend(async (command, args) => { calls.push({ command, args }); return command === 'capabilities' ? caps : values[command]; });
    await assert.rejects(api.GetPrefs(), /只读/); assert.equal(calls.length, 0);
    await api.Capabilities();
    assert.deepEqual(await api.GetPrefs(), values.get_prefs);
    const p = { closeToTray: false, autoUpdate: false };
    await api.SetPrefs(p); await api.SetTrayState(true);
    assert.deepEqual(calls.slice(2), [{ command: 'set_prefs', args: { p } }, { command: 'set_tray_state', args: { on: true } }]);
    caps = { ...caps, tray: false }; await api.Capabilities();
    const before = calls.length;
    for (const invoke of [() => api.GetPrefs(), () => api.SetPrefs(p), () => api.SetTrayState(true)]) await assert.rejects(invoke(), /只读/);
    assert.equal(calls.length, before);
    caps = { ...caps, tray: true }; await api.Capabilities();
    caps = null; await assert.rejects(api.Capabilities(), /无效数据/);
    await assert.rejects(api.GetPrefs(), /只读/);
  }
});

test('tray preferences and command acknowledgements reject malformed wire values', async () => {
  let value;
  const api = createTauriBackend(async command => command === 'capabilities' ? fixture('tray-capabilities') : value);
  await api.Capabilities();
  for (value of [null, {}, { closeToTray: true }, { closeToTray: 'true', autoUpdate: false }, { closeToTray: true, autoUpdate: true }, { closeToTray: false, autoUpdate: false, trayHintShown: 1 }]) await assert.rejects(api.GetPrefs(), /无效数据/);
  for (value of [false, undefined, {}, 'ok']) {
    await assert.rejects(api.SetPrefs({ closeToTray: false, autoUpdate: false }), /无效数据/);
    await assert.rejects(api.SetTrayState(false), /无效数据/);
  }
});
