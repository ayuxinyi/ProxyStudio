import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, readlinkSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';

export const executable = process.env.PROXYSTUDIO_TAURI_IPC;
export const skip = executable ? false : 'set PROXYSTUDIO_TAURI_IPC to the built ipc_check executable';
export function snapshot(root) {
  const result = {};
  function visit(file) {
    const info = lstatSync(file);
    result[path.relative(root, file)] = { mode: info.mode, value: info.isSymbolicLink() ? readlinkSync(file) : info.isFile() ? readFileSync(file).toString('base64') : null };
    if (info.isDirectory()) for (const name of readdirSync(file).sort()) visit(path.join(file, name));
  }
  visit(root);
  return result;
}

export function isolated(t) {
  const root = mkdtempSync(path.join(realpathSync(tmpdir()), 'proxystudio-tauri-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const config = path.join(root, 'configs'), home = path.join(config, 'home'), data = path.join(config, 'data');
  for (const directory of [config, home, path.join(config, 'xdg')]) mkdirSync(directory, { recursive: true, mode: 0o700 });
  const git = path.join(config, 'gitconfig'), npm = path.join(config, 'npmrc');
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^(npm_config_|git_config_|node_options$|node_path$|proxystudio_test_system_)/i.test(key)));
  Object.assign(env, {
    HOME: home, XDG_CONFIG_HOME: path.join(config, 'xdg'), PROXYSTUDIO_TEST_ROOT: root,
    GIT_CONFIG_GLOBAL: git, GIT_CONFIG_NOSYSTEM: '1', GIT_CONFIG_PARAMETERS: '',
    NPM_CONFIG_USERCONFIG: npm, NPM_CONFIG_GLOBALCONFIG: path.join(config, 'npm-global'),
    NPM_CONFIG_CACHE: path.join(root, 'cache'), NPM_CONFIG_LOGS_MAX: '0', NPM_CONFIG_UPDATE_NOTIFIER: 'false',
    NPM_CONFIG_PROXY: 'http://environment-must-be-ignored.invalid:9999',
    NODE_OPTIONS: '', NODE_PATH: '', PROXYSTUDIO_TEST_PROXY: 'http://expanded-must-be-ignored.invalid:9999',
  });
  const write = (file, text) => { mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 }); writeFileSync(file, text, { mode: 0o600 }); };
  function ipc(requests, { writable = false, environment = {}, timeout = 60000 } = {}) {
    const before = snapshot(config);
    const result = spawnSync(executable, [data, ...(writable ? ['--synthetic-write'] : [])], {
      cwd: root, env: { ...env, ...environment }, input: requests.map(value => JSON.stringify(value)).join('\n') + '\n',
      encoding: 'utf8', timeout, maxBuffer: 4 * 1024 * 1024,
    });
    assert.ifError(result.error);
    assert.equal(result.status, 0, result.stderr);
    if (!writable) assert.deepEqual(snapshot(config), before, 'read-only IPC changed configuration bytes, modes, links or directories');
    const responses = result.stdout.trim().split('\n').map(line => JSON.parse(line));
    assert.equal(responses.length, requests.length, result.stdout);
    return responses;
  }
  return { root, config, data, git, npm, write, ipc, env };
}
