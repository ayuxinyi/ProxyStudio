import assert from 'node:assert/strict';
import { chmodSync, existsSync, readFileSync, symlinkSync, unlinkSync } from 'node:fs';
import path from 'node:path';
import { createServer } from 'node:net';
import { spawn } from 'node:child_process';
import test from 'node:test';
import { createTauriBackend } from '../src/tauri-api.ts';
import { executable, isolated, skip, snapshot } from './helpers/tauri-fixture.mjs';

// Real Rust handlers and ACL, synthetic window runtime; no native GUI claim.
const capabilities = JSON.parse(readFileSync(new URL('./fixtures/tauri-capabilities.json', import.meta.url), 'utf8'));

test('Rust serialized IPC passes the real frontend parser without changing isolated config', { skip }, async t => {
  const h = isolated(t);
  const included = path.join(h.config, 'included');
  h.write(included, '[https]\n proxy = http://include-must-be-ignored.invalid:9999\n');
  h.write(h.git, `[include]\n path = ${included}\n[http]\n proxy = http://git-fixture.invalid:7897\n proxy = \n`);
  const npmTarget = path.join(h.config, 'npm-target');
  h.write(npmTarget, 'proxy=http://npm-fixture.invalid:7897\nhttps-proxy=${PROXYSTUDIO_TEST_PROXY}\nregistry=https://registry.example.invalid\n');
  symlinkSync(npmTarget, h.npm);
  h.write(path.join(h.data, 'studio_settings.json'), JSON.stringify({ http: 'localhost:7897', socks: '', preset: 'isolated', extra: 'preserve' }));
  const replies = h.ipc([
    { command: 'capabilities' }, { command: 'dashboard' },
    { command: 'dashboard', args: { target: included, dataDir: h.root, scope: 'system' } },
    { command: 'terminal_command', args: { settings: { http: 'localhost:7897', socks: '', preset: 'isolated' } } },
    { command: 'app_version' },
  ]);
  assert.deepEqual(replies[0].value, capabilities);
  const dashboard = replies[1].value;
  assert.ok(dashboard, JSON.stringify(replies[1]));
  const api = createTauriBackend(async command => command === 'capabilities' ? replies[0].value : command === 'dashboard' ? dashboard : command === 'terminal_command' ? replies[3].value : replies[4].value);
  assert.deepEqual(await api.Capabilities(), capabilities);
  assert.deepEqual(await api.Dashboard(), dashboard);
  assert.equal(dashboard.dataDir, h.data);
  assert.equal(dashboard.settings.preset, 'isolated');
  assert.deepEqual(dashboard.scopes[0].values['http.proxy'].items, ['http://git-fixture.invalid:7897', '']);
  assert.deepEqual(dashboard.scopes[0].values['https.proxy'], { exists: false, items: null });
  assert.deepEqual(dashboard.scopes[1].values.proxy.items, ['http://npm-fixture.invalid:7897']);
  assert.deepEqual(dashboard.scopes[1].values['https-proxy'].items, ['${PROXYSTUDIO_TEST_PROXY}']);
  assert.equal(dashboard.scopes[1].target, npmTarget);
  assert.deepEqual(replies[2].value.scopes, dashboard.scopes);
  assert.equal(replies[2].value.dataDir, h.data);
  assert.match(await api.TerminalCommand(dashboard.settings), /HTTP_PROXY/);
  assert.equal(await api.AppVersion(), '3.6.2-rust-readonly');
});

test('Rust IPC rejects writes, plugins, other windows and remote origins', { skip }, t => {
  const h = isolated(t);
  const requests = ['apply', 'save_settings', 'restore', 'list_snapshots', 'test_http_proxy', 'get_prefs', 'set_prefs', 'set_tray_state', 'plugin:fs|read_file', 'plugin:shell|execute'].map(command => ({ command }));
  requests.push({ command: 'capabilities', window: 'other' }, { command: 'capabilities', origin: 'https://example.invalid' }, { command: 'terminal_command', args: { settings: { http: 'localhost:7897;touch /tmp/forbidden' } } });
  for (const reply of h.ipc(requests)) {
    assert.ok(reply.error, JSON.stringify(reply));
    assert.equal(reply.value, undefined);
  }
});

test('Rust IPC handles missing config without creating the backend data directory', { skip }, async t => {
  const h = isolated(t), [reply] = h.ipc([{ command: 'dashboard' }]);
  const dashboard = await createTauriBackend(async () => reply.value).Dashboard();
  assert.equal(dashboard.settings.http, '127.0.0.1:7897');
  for (const scope of dashboard.scopes) {
    assert.equal(scope.readable, true, scope.error);
    assert.equal(scope.enabled, false);
    for (const value of Object.values(scope.values)) assert.deepEqual(value, { exists: false, items: null });
  }
});

test('Rust IPC preserves corrupt settings and surfaces unreadable scope errors', { skip }, async t => {
  const h = isolated(t);
  const settingsPath = path.join(h.data, 'studio_settings.json');
  for (const source of ['{broken', '{"http":"invalid"}', '{"http":false}']) {
    h.write(settingsPath, source);
    const [reply] = h.ipc([{ command: 'dashboard' }]);
    assert.ok(reply.error); assert.equal(reply.value, undefined);
    assert.equal(readFileSync(settingsPath, 'utf8'), source);
  }
  h.write(settingsPath, 'null');
  h.write(h.git, 'not a valid git configuration\n');
  h.write(h.npm, 'proxy[]=http://unsupported-array.invalid:7897\n');
  const [reply] = h.ipc([{ command: 'dashboard' }]);
  const dashboard = await createTauriBackend(async () => reply.value).Dashboard();
  for (const scope of dashboard.scopes) {
    assert.equal(scope.readable, false, JSON.stringify(scope));
    assert.equal(scope.enabled, false); assert.equal(scope.values, null); assert.ok(scope.error);
  }
});

test('Rust dependency errors survive the frontend parser and recover without configuration writes', { skip }, async t => {
  const h = isolated(t), tools = path.join(h.root, 'tools');
  const git = path.join(tools, 'git'), npm = path.join(tools, 'npm'), marker = path.join(h.root, 'npm-executed');
  h.write(h.git, '[user]\n name = dependency-sentinel\n');
  h.write(h.npm, 'registry=https://registry.example.invalid\n');
  h.write(git, '#!/bin/sh\nprintf synthetic-private-output\nprintf synthetic-private-error >&2\nexit 74\n');
  h.write(npm, `#!/bin/sh\n: > '${marker.replaceAll("'", "'\\''")}'\nexit 75\n`);
  for (const file of [git, npm]) chmodSync(file, 0o700);
  const environment = { PATH: `${tools}${path.delimiter}${h.env.PATH}` };
  const [failed] = h.ipc([{ command: 'dashboard' }], { environment });
  const broken = await createTauriBackend(async () => failed.value).Dashboard();
  assert.match(broken.scopes[0].error, /git 执行失败（退出码 74）/);
  assert.match(broken.scopes[1].error, /未找到标准 npm CLI/);
  for (const scope of broken.scopes) {
    assert.equal(scope.readable, false);
    assert.equal(scope.enabled, false);
    assert.equal(scope.values, null);
  }
  assert.doesNotMatch(JSON.stringify(failed), /synthetic-private/);
  assert.equal(existsSync(marker), false, 'unsupported npm wrapper was executed');
  for (const file of [git, npm]) unlinkSync(file);
  const [recovered] = h.ipc([{ command: 'dashboard' }], { environment });
  const ready = await createTauriBackend(async () => recovered.value).Dashboard();
  for (const scope of ready.scopes) {
    assert.equal(scope.readable, true, scope.error);
    assert.equal(scope.enabled, false);
    assert.equal(scope.error, undefined);
  }
  assert.equal(existsSync(h.data), false);
});

test('Rust readonly and write-pilot dashboards report real TCP reachability without protocol or config writes', { skip }, async t => {
  let payloadBytes = 0;
  const server = createServer(socket => { socket.on('data', bytes => { payloadBytes += bytes.length; }); socket.resume(); });
  const listen = server => new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
  const close = server => new Promise(resolve => server.close(resolve));
  await listen(server);
  const live = `127.0.0.1:${server.address().port}`;
  const closed = createServer(); await listen(closed);
  const unavailable = `127.0.0.1:${closed.address().port}`; await close(closed);
  try {
    for (const writable of [false, true]) {
      const h = isolated(t);
      for (const [http, socks, httpReachable, socksReachable] of [[live, '', true, false], [unavailable, live, false, true]]) {
        h.write(path.join(h.data, 'studio_settings.json'), JSON.stringify({ http, socks, preset: 'loopback' }));
        const before = snapshot(h.config);
        const [reply] = h.ipc([{ command: 'dashboard', args: { endpoint: unavailable, http: unavailable } }], {
          writable, environment: { HTTP_PROXY: 'http://ignored.invalid:1', HTTPS_PROXY: 'http://ignored.invalid:1', ALL_PROXY: 'socks5://ignored.invalid:1' },
        });
        assert.ok(reply.value, JSON.stringify(reply));
        const actual = await createTauriBackend(async () => reply.value).Dashboard();
        assert.equal(actual.reachabilityChecked, true);
        assert.equal(actual.httpReachable, httpReachable);
        assert.equal(actual.socksReachable, socksReachable);
        assert.deepEqual(snapshot(h.config), before);
      }
    }
  } finally {
    await close(server);
  }
  assert.equal(payloadBytes, 0);
});

test('manual proxy IPC uses only the explicit proxy and fixed target under both capability modes', { skip }, async t => {
  const requests = [];
  const server = createServer(socket => {
    let header = '';
    socket.on('data', bytes => {
      header += bytes.toString();
      if (header.includes('\r\n\r\n')) {
        requests.push(header);
        socket.end('HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\nConnection: close\r\n\r\n');
      }
    });
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  try {
    for (const writable of [false, true]) {
      const h = isolated(t), before = snapshot(h.config);
      const settings = { http: `127.0.0.1:${server.address().port}`, socks: '', preset: 'unsaved-draft' };
      const args = { settings, target: 'http://must-not-be-used.invalid/', rootPem: 'ignored', enableWrite: true };
      const input = [{ command: 'capabilities' }, { command: 'test_http_proxy', args }, { command: 'test_http_proxy', args, window: 'other' }, { command: 'test_http_proxy', args, origin: 'https://example.invalid' }, { command: 'test_http_proxy', args: { settings: { http: settings.http, socks: 'bad' } } }];
      const replies = await new Promise((resolve, reject) => {
        const child = spawn(executable, [h.data, ...(writable ? ['--synthetic-write'] : [])], { cwd: h.root, env: { ...h.env, HTTP_PROXY: 'http://127.0.0.1:1', HTTPS_PROXY: 'http://127.0.0.1:1', ALL_PROXY: 'http://127.0.0.1:1', NO_PROXY: '*' } });
        let stdout = '', stderr = '';
        const timer = setTimeout(() => { child.kill(); reject(new Error('IPC fixture timeout')); }, 15000);
        child.on('error', reject);
        child.stdout.on('data', bytes => { stdout += bytes; }); child.stderr.on('data', bytes => { stderr += bytes; });
        child.on('close', code => { clearTimeout(timer); if (code !== 0) reject(new Error(stderr)); else { try { resolve(stdout.trim().split('\n').map(line => JSON.parse(line))); } catch (error) { reject(error); } } });
        child.stdin.end(input.map(value => JSON.stringify(value)).join('\n') + '\n');
      });
      assert.equal(replies.length, input.length);
      const api = createTauriBackend(async command => command === 'capabilities' ? replies[0].value : replies[1].value);
      await api.Capabilities();
      const result = await api.TestHTTPProxy(settings);
      assert.equal(result.success, false); assert.match(result.message, /407/);
      assert.equal(result.endpoint, `http://${settings.http}`);
      for (const reply of replies.slice(2)) assert.ok(reply.error, JSON.stringify(reply));
      assert.match(replies[4].error, /SOCKS/);
      assert.deepEqual(snapshot(h.config), before);
    }
  } finally { await new Promise(resolve => server.close(resolve)); }
  assert.equal(requests.length, 2);
  for (const request of requests) assert.match(request, /^CONNECT www\.gstatic\.com:443 HTTP\/1\.1\r\n/i);
});
