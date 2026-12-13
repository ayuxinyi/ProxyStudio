import assert from 'node:assert/strict';
import test from 'node:test';

import { spawnSync } from 'node:child_process';
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { DEFAULT_BYPASS_GROUPS, DEFAULT_CA_CONFIG } from '../src/studio/catalog.ts';
import {
  buildCaEnvPairs,
  buildShellSnippet,
  buildToolConfigSnippet,
  buildWorkspaceCommands,
  simulateBypassRoute,
} from '../src/studio/recipes.ts';

const SETTINGS = { http: '127.0.0.1:7897', socks: '127.0.0.1:7898', preset: 'Clash Verge' };

test('route simulator matches exact hosts, wildcards, SSH git remotes and private CIDRs', () => {
  const groups = structuredClone(DEFAULT_BYPASS_GROUPS);

  assert.equal(simulateBypassRoute('https://gitlab.company.cn/platform/gateway.git', groups, true, SETTINGS.http).direct, true);
  assert.equal(simulateBypassRoute('git@gitlab.company.cn:platform/gateway.git', groups, true, SETTINGS.http).direct, true);
  assert.equal(simulateBypassRoute('https://api.corp.internal/v1', groups, true, SETTINGS.http).direct, true);
  assert.equal(simulateBypassRoute('http://orb.local:3000', groups, true, SETTINGS.http).direct, true);
  assert.equal(simulateBypassRoute('http://192.168.31.8:8080', groups, true, SETTINGS.http).direct, true);
  assert.equal(simulateBypassRoute('http://172.20.0.4:9000', groups, true, SETTINGS.http).direct, true);

  const proxied = simulateBypassRoute('https://api.anthropic.com/v1/messages', groups, true, SETTINGS.http);
  assert.equal(proxied.direct, false);
  assert.match(proxied.reason, /PROXY http:\/\/127\.0\.0\.1:7897/);

  const proxyOff = simulateBypassRoute('https://api.anthropic.com/v1/messages', groups, false, SETTINGS.http);
  assert.equal(proxyOff.direct, true);
});

test('CA trust chain injects Node, Python, Git and Cargo certificate variables across shells', () => {
  const ca = {
    ...DEFAULT_CA_CONFIG,
    enabled: true,
    certPath: '/Users/dev/.proxyman/proxyman-ca.pem',
    proxyAuthUser: 'alice',
    proxyAuthPass: 's3cr#t',
  };
  const pairs = Object.fromEntries(buildCaEnvPairs(ca));
  assert.equal(pairs.NODE_EXTRA_CA_CERTS, ca.certPath);
  assert.equal(pairs.NODE_USE_ENV_PROXY, '1');
  assert.equal(pairs.SSL_CERT_FILE, ca.certPath);
  assert.equal(pairs.REQUESTS_CA_BUNDLE, ca.certPath);
  assert.equal(pairs.GIT_SSL_CAINFO, ca.certPath);
  assert.equal(pairs.CARGO_HTTP_CAINFO, ca.certPath);

  const posix = buildShellSnippet('posix', SETTINGS, DEFAULT_BYPASS_GROUPS, ca);
  assert.match(posix, /http:\/\/alice:s3cr%23t@127\.0\.0\.1:7897/);
  assert.match(posix, /NODE_EXTRA_CA_CERTS='\/Users\/dev\/\.proxyman\/proxyman-ca\.pem'/);

  const pwsh = buildShellSnippet('pwsh', SETTINGS, DEFAULT_BYPASS_GROUPS, ca);
  assert.match(pwsh, /\$env:SSL_CERT_FILE='\/Users\/dev\/\.proxyman\/proxyman-ca\.pem'/);
});

test('workspace-scoped proxy commands isolate config to --local and --location=project without touching global files', () => {
  const ws = {
    id: 'ws-1',
    name: 'AI Agent Repo',
    path: '~/Projects/ai-agent',
    gitLocal: true,
    npmLocal: true,
    cargoLocal: true,
    dotenvLocal: true,
    note: '',
  };
  const applyMac = buildWorkspaceCommands(ws, 'apply', SETTINGS, true, { ...DEFAULT_CA_CONFIG, enabled: true });
  assert.match(applyMac, /git config --local http\.proxy/);
  assert.doesNotMatch(applyMac, /--global/);
  assert.match(applyMac, /npm config set proxy .* --location=project/);
  assert.match(applyMac, /\.cargo\/config\.toml/);
  assert.match(applyMac, /\.env\.proxy\.local/);

  const cleanMac = buildWorkspaceCommands(ws, 'clean', SETTINGS, true);
  assert.match(cleanMac, /git config --local --unset-all http\.proxy/);
  assert.doesNotMatch(cleanMac, /--global/);
});

test('toolchain snippets surface live scope readback and domain-scoped Git HTTPS rules', () => {
  const gitDomain = buildToolConfigSnippet('git', 'config', SETTINGS, {
    isMac: true,
    gitDomainScoped: true,
    bypassGroups: DEFAULT_BYPASS_GROUPS,
    liveScope: {
      id: 'git',
      readable: true,
      enabled: true,
      values: { 'http.proxy': { exists: true, items: ['http://127.0.0.1:7897'] } },
    },
  });
  assert.match(gitDomain, /实时回读 http\.proxy = http:\/\/127\.0\.0\.1:7897/);
  assert.match(gitDomain, /\[http "https:\/\/github\.com"\]/);
});


test('workspace scripts preserve unowned files and only clean ProxyStudio-managed files', () => {
  const root = mkdtempSync(join(tmpdir(), 'proxy studio workspaces-'));
  const workspace = join(root, 'AI Agent Repo');
  mkdirSync(workspace);
  const ws = {
    id: 'isolated', name: 'AI Agent Repo', path: workspace,
    gitLocal: false, npmLocal: false, cargoLocal: true, dotenvLocal: true, note: '',
  };
  const run = script => spawnSync('/bin/sh', ['-c', script], { cwd: root, encoding: 'utf8' });
  try {
    const first = run(buildWorkspaceCommands(ws, 'apply', SETTINGS, true));
    assert.equal(first.status, 0, first.stderr);
    const cargoPath = join(workspace, '.cargo', 'config.toml');
    const dotenvPath = join(workspace, '.env.proxy.local');
    assert.match(readFileSync(cargoPath, 'utf8'), /^# Managed by ProxyStudio/m);
    assert.match(readFileSync(dotenvPath, 'utf8'), /^# Managed by ProxyStudio/m);

    const updated = run(buildWorkspaceCommands(ws, 'apply', { ...SETTINGS, http: '127.0.0.1:7899' }, true));
    assert.equal(updated.status, 0, updated.stderr);
    assert.match(readFileSync(cargoPath, 'utf8'), /127\.0\.0\.1:7899/);
    assert.match(readFileSync(dotenvPath, 'utf8'), /127\.0\.0\.1:7899/);

    const cleaned = run(buildWorkspaceCommands(ws, 'clean', SETTINGS, true));
    assert.equal(cleaned.status, 0, cleaned.stderr);
    assert.equal(existsSync(cargoPath), false);
    assert.equal(existsSync(dotenvPath), false);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test('workspace scripts refuse to overwrite a user-owned project file before writing anything', () => {
  const root = mkdtempSync(join(tmpdir(), 'proxy studio ownership-'));
  const workspace = join(root, 'repo');
  mkdirSync(join(workspace, '.cargo'), { recursive: true });
  const cargoPath = join(workspace, '.cargo', 'config.toml');
  const dotenvPath = join(workspace, '.env.proxy.local');
  const cargoBefore = '# user config\n[build]\njobs = 4\n';
  const dotenvBefore = 'HTTP_PROXY=http://user-proxy:8080\n';
  writeFileSync(cargoPath, cargoBefore);
  writeFileSync(dotenvPath, dotenvBefore);
  try {
    const ws = {
      id: 'owned', name: 'repo', path: workspace,
      gitLocal: false, npmLocal: false, cargoLocal: true, dotenvLocal: true, note: '',
    };
    const apply = spawnSync('/bin/sh', ['-c', buildWorkspaceCommands(ws, 'apply', SETTINGS, true)], { cwd: root, encoding: 'utf8' });
    const clean = spawnSync('/bin/sh', ['-c', buildWorkspaceCommands(ws, 'clean', SETTINGS, true)], { cwd: root, encoding: 'utf8' });
    assert.notEqual(apply.status, 0);
    assert.notEqual(clean.status, 0);
    assert.match(apply.stderr, /unowned/);
    assert.match(clean.stderr, /unowned/);
    assert.equal(readFileSync(cargoPath, 'utf8'), cargoBefore);
    assert.equal(readFileSync(dotenvPath, 'utf8'), dotenvBefore);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test('workspace commands stop when the configured project path is missing', () => {
  const root = mkdtempSync(join(tmpdir(), 'proxy studio missing-'));
  const bin = join(root, 'bin');
  mkdirSync(bin);
  const called = join(root, 'git-was-called');
  const fakeGit = join(bin, 'git');
  writeFileSync(fakeGit, '#!/bin/sh\nprintf called > "$PROXY_STUDIO_GIT_CALLED"\n');
  chmodSync(fakeGit, 0o755);
  try {
    const ws = {
      id: 'missing', name: 'missing', path: join(root, 'does-not-exist'),
      gitLocal: true, npmLocal: false, cargoLocal: false, dotenvLocal: false, note: '',
    };
    const result = spawnSync('/bin/sh', ['-c', buildWorkspaceCommands(ws, 'apply', SETTINGS, true)], {
      cwd: root,
      encoding: 'utf8',
      env: { ...process.env, PATH: bin + ':' + process.env.PATH, PROXY_STUDIO_GIT_CALLED: called },
    });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /Project directory does not exist/);
    assert.equal(existsSync(called), false);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test('PowerShell workspace commands include path and ownership guards', () => {
  const ws = {
    id: 'pwsh', name: 'repo', path: 'C:/Work/AI Agent Repo',
    gitLocal: true, npmLocal: false, cargoLocal: true, dotenvLocal: true, note: '',
  };
  const apply = buildWorkspaceCommands(ws, 'apply', SETTINGS, false);
  const clean = buildWorkspaceCommands(ws, 'clean', SETTINGS, false);
  assert.match(apply, /Test-Path -LiteralPath \$workspaceDir -PathType Container/);
  assert.match(apply, /Assert-ProxyStudioFile/);
  assert.ok(apply.includes('$Path = Join-Path -Path (Get-Location).Path -ChildPath $Path'));
  assert.match(apply, /File\]::Replace/);
  assert.match(clean, /Assert-ProxyStudioFile/);
  for (const key of ['http.proxy', 'https.proxy', 'http.sslCAInfo']) {
    const command = 'git config --local --unset-all ' + key + ' 2>$null';
    assert.ok(clean.includes(command + '\nif ($LASTEXITCODE -ne 0 -and $LASTEXITCODE -ne 5) { throw'), key);
  }
  assert.doesNotMatch(apply, /Set-Content -Path \.cargo\/config\.toml/);
  assert.doesNotMatch(clean, /Remove-Item \.cargo\/config\.toml/);
});

test('route simulator supports generic IPv4 CIDR masks and rejects invalid prefixes', () => {
  const simulate = (host, rule) => simulateBypassRoute(host, [{
    id: 'custom', name: 'Custom', description: '', tone: 'blue', enabled: true, rules: [rule],
  }], true, SETTINGS.http);
  assert.equal(simulate('100.64.0.0', '100.64.0.0/10').direct, true);
  assert.equal(simulate('100.127.255.255', '100.64.0.0/10').direct, true);
  assert.equal(simulate('100.128.0.0', '100.64.0.0/10').direct, false);
  assert.equal(simulate('203.0.113.9', '0.0.0.0/0').direct, true);
  assert.equal(simulate('203.0.113.9', '203.0.113.9/32').direct, true);
  assert.equal(simulate('203.0.113.10', '203.0.113.9/32').direct, false);
  assert.equal(simulate('203.0.113.9', '203.0.113.9/33').direct, false);
});


test('workspace scripts reject symlinked config paths without following them', () => {
  const root = mkdtempSync(join(tmpdir(), 'proxy studio symlink-'));
  const workspace = join(root, 'repo');
  const externalCargo = join(root, 'external-cargo');
  mkdirSync(workspace);
  mkdirSync(externalCargo);
  const protectedConfig = join(externalCargo, 'config.toml');
  writeFileSync(protectedConfig, '[build]\njobs = 2\n');
  symlinkSync(externalCargo, join(workspace, '.cargo'), 'dir');
  try {
    const ws = {
      id: 'symlink', name: 'repo', path: workspace,
      gitLocal: false, npmLocal: false, cargoLocal: true, dotenvLocal: false, note: '',
    };
    const result = spawnSync('/bin/sh', ['-c', buildWorkspaceCommands(ws, 'apply', SETTINGS, true)], { cwd: root, encoding: 'utf8' });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /unsafe \.cargo path/);
    assert.equal(readFileSync(protectedConfig, 'utf8'), '[build]\njobs = 2\n');
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
