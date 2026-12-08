import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, existsSync, lstatSync, readFileSync, readdirSync, readlinkSync, symlinkSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { createTauriBackend } from '../src/tauri-api.ts';
import { isolated, skip, snapshot } from './helpers/tauri-fixture.mjs';

const options = { skip, timeout: 120000 };
const settings = { http: 'localhost:7897', socks: '', preset: 'isolated', networkService: 'wifi-id' };
const apply = (ids, enabled = true, remember) => ({ command: 'apply', args: { ids, enabled, settings }, remember });
const restore = id => ({ command: 'restore', args: { id } });
const ok = reply => { assert.ok(!reply.error, JSON.stringify(reply)); return reply.value; };
const successful = reply => { const value = ok(reply); assert.ok(value.results.length); for (const result of value.results) assert.equal(result.success, true, result.message); return value; };
const backup = (h, id) => JSON.parse(readFileSync(path.join(h.data, 'backups', id), 'utf8'));
function noTemporaryFiles(h) {
  assert.deepEqual(readdirSync(h.config).filter(name => name.endsWith('.lock') || name.startsWith('.proxystudio-config-')), []);
}

test('write IPC backs up only changed scopes and restores raw Git/npm values through symlinks', options, async t => {
  const h = isolated(t), gitTarget = path.join(h.config, 'git-target');
  h.write(gitTarget, '[http]\n proxy = "first\\nline"\n proxy =\n[https]\n proxy = last\n[user]\n name = preserve\n');
  chmodSync(gitTarget, 0o640); symlinkSync(gitTarget, h.git);
  h.write(h.npm, 'proxy=${PROXYSTUDIO_TEST_PROXY}\nhttps-proxy=\nregistry=https://registry.example.invalid\n');
  const replies = h.ipc([
    { command: 'capabilities' }, { command: 'dashboard' }, apply(['git'], true, 'git'), apply(['npm'], true),
    restore('$git'), { command: 'dashboard' }, { command: 'list_snapshots' },
  ], { writable: true });
  const api = createTauriBackend(async command => command === 'capabilities' ? ok(replies[0]) : command === 'list_snapshots' ? ok(replies[6]) : ok(replies[5]));
  assert.equal((await api.Capabilities()).readOnly, false);
  for (const index of [2, 3, 4]) successful(replies[index]);
  const first = ok(replies[1]), after = await api.Dashboard();
  assert.deepEqual(after.scopes[1].values, first.scopes[1].values);
  assert.deepEqual(after.scopes[0].values, first.scopes[0].values, 'Git undo changed system');
  assert.deepEqual(after.scopes[2].values.proxy.items, ['http://localhost:7897'], 'Git undo reverted npm');
  const saved = backup(h, replies[2].value.backup);
  assert.deepEqual(saved.scopes.map(scope => scope.id), ['git']);
  assert.equal(saved.networkService, undefined); assert.equal(saved.networkServiceName, undefined);
  assert.equal(saved.scopes[0].target, gitTarget);
  assert.equal(lstatSync(path.join(h.data, 'backups', replies[2].value.backup)).mode & 0o777, 0o600);
  assert.equal(lstatSync(path.join(h.data, 'backups')).mode & 0o777, 0o700);
  assert.equal(lstatSync(gitTarget).mode & 0o777, 0o640); assert.equal(readlinkSync(h.git), gitTarget);
  assert.match(readFileSync(gitTarget, 'utf8'), /name = preserve/);
  assert.match(readFileSync(h.npm, 'utf8'), /registry=https:\/\/registry.example.invalid/);
  assert.equal((await api.ListSnapshots()).length, 3); noTemporaryFiles(h);
});

test('native-plist synthetic IPC restores the snapshot service after changing the selected service', options, t => {
  const h = isolated(t);
  const replies = h.ipc([
    { inspectFixture: true }, apply(['system'], true, 'wifi'),
    { command: 'save_settings', args: { settings: { ...settings, networkService: 'ethernet-id' } } },
    { command: 'apply', args: { ids: ['system'], enabled: true, settings: { ...settings, networkService: 'ethernet-id' } } },
    restore('$wifi'), { inspectFixture: true }, { command: 'dashboard' },
  ], { writable: true });
  for (const index of [1, 3, 4]) successful(replies[index]);
  assert.deepEqual(ok(replies[5]).written, ['wifi-id', 'ethernet-id', 'wifi-id']);
  assert.deepEqual(replies[5].value.values['wifi-id'], replies[0].value.values['wifi-id']);
  assert.notDeepEqual(replies[5].value.values['ethernet-id'], replies[0].value.values['ethernet-id']);
  assert.equal(ok(replies[6]).settings.networkService, 'ethernet-id');
  const saved = backup(h, replies[1].value.backup);
  assert.equal(saved.networkService, 'wifi-id'); assert.equal(saved.networkServiceName, 'Wi-Fi');
});

test('backup persistence failure prevents all writes before authorization', options, t => {
  const h = isolated(t); h.write(h.git, '[http]\n proxy = original\n'); h.write(h.npm, 'proxy=original\n');
  h.write(path.join(h.data, 'backups'), 'blocked-directory'); const before = snapshot(h.config);
  const replies = h.ipc([apply(['system', 'git', 'npm']), { inspectFixture: true }], { writable: true });
  assert.match(replies[0].error, /备份失败，未修改任何设置/);
  assert.equal(ok(replies[1]).attempts, 0); assert.deepEqual(snapshot(h.config), before);
});

test('synthetic authorization cancellation and denial preserve backups and report partial success', options, t => {
  for (const error of ['authorization canceled', 'authorization denied']) {
    const h = isolated(t);
    const replies = h.ipc([apply(['system', 'git'], true), { inspectFixture: true }], {
      writable: true, environment: { PROXYSTUDIO_TEST_SYSTEM_ERROR: error },
    });
    const report = ok(replies[0]); assert.equal(report.results[0].success, false);
    assert.ok(report.results[0].message.includes(error)); assert.equal(report.results[1].success, true);
    assert.equal(ok(replies[1]).attempts, 1); assert.deepEqual(replies[1].value.written, []);
    assert.deepEqual(backup(h, report.backup).scopes.map(scope => scope.id), ['system', 'git']);
  }
});

test('synthetic system conflicts and read-back mismatches remain failures with recoverable backups', options, t => {
  for (const [key, pattern] of [['PROXYSTUDIO_TEST_SYSTEM_CONFLICT', /configuration changed/], ['PROXYSTUDIO_TEST_SYSTEM_IGNORE', /回读不一致/]]) {
    const h = isolated(t);
    const replies = h.ipc([{ inspectFixture: true }, apply(['system']), { inspectFixture: true }], { writable: true, environment: { [key]: '1' } });
    const report = ok(replies[1]); assert.equal(report.results[0].success, false); assert.match(report.results[0].message, pattern);
    assert.equal(ok(replies[2]).attempts, 1); assert.ok(backup(h, report.backup));
    if (key.endsWith('CONFLICT')) assert.notDeepEqual(replies[2].value.values, replies[0].value.values, 'external change must remain');
  }
});

test('restore rejects foreign, duplicate, unknown, malformed, relocated and symlink snapshots before mutation', options, t => {
  const h = isolated(t); h.write(h.git, '[http]\n proxy = unchanged\n');
  const state = { id: 'git', readable: true, enabled: true, target: h.git, values: { 'http.proxy': { exists: true, items: ['old'] } } };
  const base = { version: 4, platform: 'darwin', createdAt: '2026-12-06T00:00:00Z', scopes: [state] };
  const fixtures = [
    { ...base, platform: 'windows' }, { ...base, version: 3 }, { ...base, scopes: [state, state] },
    { ...base, scopes: [{ ...state, id: 'unknown' }] },
    { ...base, scopes: [{ ...state, values: { 'user.name': { exists: true, items: ['forbidden'] } } }] },
    { ...base, scopes: [{ ...state, values: { 'http.proxy': { exists: true, items: [] } } }] },
    { ...base, scopes: [{ ...state, target: path.join(h.config, 'different') }] },
    { ...base, networkService: 'removed-id', scopes: [{ id: 'system', readable: true, values: { configuration: { exists: false, items: null } } }] },
    { ...base, networkService: 'wifi-id', scopes: [{ id: 'system', readable: true, values: { configuration: { exists: true, kind: 'plist', items: ['invalid'] } } }] },
  ];
  fixtures.forEach((value, index) => h.write(path.join(h.data, 'backups', `invalid-${index}.json`), JSON.stringify(value)));
  h.write(path.join(h.data, 'backups', 'broken.json'), '{broken');
  const outside = path.join(h.root, 'outside.json'); h.write(outside, JSON.stringify(base)); symlinkSync(outside, path.join(h.data, 'backups', 'link.json'));
  const before = snapshot(h.config);
  const replies = h.ipc([...fixtures.map((_, index) => restore(`invalid-${index}.json`)), restore('broken.json'), restore('link.json'), restore('../outside.json'), { inspectFixture: true }], { writable: true });
  for (const reply of replies.slice(0, -1)) assert.ok(reply.error, JSON.stringify(reply));
  assert.equal(ok(replies.at(-1)).attempts, 0); assert.deepEqual(snapshot(h.config), before);
});

test('snapshot IPC skips an unconnected FIFO and rejects restore without blocking or mutation', options, async t => {
  const h = isolated(t); h.write(h.git, '[http]\n proxy = unchanged\n');
  const regular = { version: 4, platform: 'darwin', createdAt: '2026-12-08T00:00:00Z', scopes: [] };
  h.write(path.join(h.data, 'backups', 'regular.json'), JSON.stringify(regular));
  const fifo = path.join(h.data, 'backups', 'pipe.json');
  const created = spawnSync('/usr/bin/mkfifo', ['-m', '600', fifo], { cwd: h.root, env: h.env, encoding: 'utf8', timeout: 3000 });
  assert.ifError(created.error); assert.equal(created.status, 0, created.stderr);
  const before = snapshot(h.config), identity = lstatSync(fifo);
  assert.equal(identity.isFIFO(), true);
  const replies = h.ipc([
    { command: 'capabilities' }, { command: 'list_snapshots' }, restore('pipe.json'),
    { inspectFixture: true }, { command: 'list_snapshots' },
  ], { writable: true, timeout: 3000 });
  const api = createTauriBackend(async command => {
    if (command === 'capabilities') return ok(replies[0]);
    if (command === 'list_snapshots') return ok(replies[1]);
    if (command === 'restore') throw new Error(replies[2].error);
    throw new Error('unexpected command');
  });
  await api.Capabilities();
  assert.deepEqual((await api.ListSnapshots()).map(item => item.id), ['regular.json']);
  assert.equal(replies[2].error, '快照必须是普通文件');
  await assert.rejects(api.Restore('pipe.json'), /快照必须是普通文件/);
  assert.equal(ok(replies[3]).attempts, 0);
  assert.deepEqual(ok(replies[4]), ok(replies[1]), 'list must remain usable after rejection');
  assert.deepEqual(snapshot(h.config), before);
  assert.equal(lstatSync(fifo).ino, identity.ino);
});

test('preexisting lock stays intact while npm last-field deletion and restore succeed', options, t => {
  const h = isolated(t); h.write(h.git, '[http]\n proxy = original\n'); h.write(h.git + '.lock', 'external-lock'); h.write(h.npm, 'proxy=http://original:80\n');
  const original = readFileSync(h.git, 'utf8');
  const replies = h.ipc([apply(['git']), apply(['npm'], false, 'npm'), { command: 'dashboard' }, restore('$npm'), { command: 'dashboard' }], { writable: true });
  assert.equal(ok(replies[0]).results[0].success, false); assert.match(replies[0].value.results[0].message, /锁定/);
  assert.equal(readFileSync(h.git + '.lock', 'utf8'), 'external-lock'); assert.equal(readFileSync(h.git, 'utf8'), original);
  successful(replies[1]); successful(replies[3]);
  for (const value of Object.values(ok(replies[2]).scopes[2].values)) assert.equal(value.exists, false);
  assert.deepEqual(ok(replies[4]).scopes[2].values.proxy.items, ['http://original:80']);
});

test('second Git field failure and external edits during staging never commit a partial stage', options, t => {
  for (const external of [false, true]) {
    const h = isolated(t), bin = path.join(h.root, 'bin'), wrapper = path.join(bin, 'git');
    h.write(h.git, '[http]\n proxy = original\n[user]\n name = preserved\n'); chmodSync(h.git, 0o640);
    const original = readFileSync(h.git, 'utf8');
    const quote = value => "'" + value.replaceAll("'", "'\\''") + "'";
    h.write(wrapper, '#!/bin/sh\ncase "$*" in\n' + (external
      ? `  *--add*http.proxy*) printf '[http]\\n proxy = external-edit\\n' > ${quote(h.git)} ;;\n`
      : '  *--unset-all*https.proxy*) exit 42 ;;\n') + 'esac\nexec /usr/bin/git "$@"\n'); chmodSync(wrapper, 0o700);
    const replies = h.ipc([apply(['git'])], { writable: true, environment: { PATH: bin + path.delimiter + h.env.PATH } });
    const report = ok(replies[0]); assert.equal(report.results[0].success, false);
    assert.equal(readFileSync(h.git, 'utf8'), external ? '[http]\n proxy = external-edit\n' : original);
    assert.equal(lstatSync(h.git).mode & 0o777, 0o640); assert.ok(existsSync(path.join(h.data, 'backups', report.backup))); noTemporaryFiles(h);
  }
});

test('writable IPC still denies other windows, remote origins, plugins and arbitrary paths', options, t => {
  const h = isolated(t), before = snapshot(h.config);
  const requests = [
    { command: 'save_settings', args: { settings }, window: 'other' },
    { command: 'save_settings', args: { settings }, origin: 'https://example.invalid' },
    { command: 'plugin:fs|write_file', args: { path: h.git, contents: 'bad' } },
    { command: 'apply', args: { ids: ['outside'], enabled: false, settings, target: h.git, dataDir: h.root } },
  ];
  for (const reply of h.ipc(requests, { writable: true })) assert.ok(reply.error, JSON.stringify(reply));
  assert.deepEqual(snapshot(h.config), before);
});
