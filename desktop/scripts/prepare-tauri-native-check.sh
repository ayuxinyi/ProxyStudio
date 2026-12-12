#!/usr/bin/env bash
set -euo pipefail

desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
[[ $# -le 1 ]] || { echo '只接受一个验收模式参数。' >&2; exit 1; }
mode="${1:-readonly}"
case "$mode" in readonly|busy|write|denied|backup-failure|tray|tray-busy|tray-minimize) ;; *) echo '模式：readonly | busy | write | denied | backup-failure | tray | tray-busy | tray-minimize' >&2; exit 1 ;; esac
[[ "$(uname -s)" == Darwin ]] || { echo '原生 WebKit 验收需要 macOS。' >&2; exit 1; }
for tool in bun cargo git node npm python3; do command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }; done

cd "$desktop_root/frontend"
bun run check
bun run build
cargo build --locked --manifest-path src-tauri/Cargo.toml --features custom-protocol --example native_check
binary="$(cargo metadata --manifest-path src-tauri/Cargo.toml --format-version 1 --no-deps | bun -e 'process.stdout.write(JSON.parse(await Bun.stdin.text()).target_directory)')/debug/examples/native_check"

# Prepare only. The manifest's launcher starts the native bundle with isolated
# arguments/environment; this script opens no window and changes no real proxy.
python3 - "$binary" "$mode" <<'PY'
import json, os, pathlib, plistlib, shlex, tempfile
import hashlib
import shutil
import subprocess
import sys

binary, mode = sys.argv[1:]
root = pathlib.Path(tempfile.mkdtemp(prefix='proxystudio-native-')).resolve()
config = root / 'configs'
home, data = config / 'home', config / 'data'
for directory in [home, data, config / 'xdg']:
    directory.mkdir(parents=True, mode=0o700)
fixtures = {
    config / 'gitconfig': '[user]\n name = native-acceptance-sentinel\n',
    config / 'npmrc': 'registry=https://registry.example.invalid\n',
}
for path, content in fixtures.items():
    path.write_text(content)
    path.chmod(0o600)
if mode == 'backup-failure':
    (data / 'backups').write_text('synthetic backup failure')
    (data / 'backups').chmod(0o600)

env = {
    'PATH': os.environ['PATH'], 'HOME': str(home), 'XDG_CONFIG_HOME': str(config / 'xdg'),
    'TMPDIR': str(root), 'LANG': 'en_US.UTF-8', 'PROXYSTUDIO_TEST_ROOT': str(root),
    'GIT_CONFIG_GLOBAL': str(config / 'gitconfig'), 'GIT_CONFIG_NOSYSTEM': '1',
    'GIT_CONFIG_COUNT': '0', 'GIT_CONFIG_PARAMETERS': '',
    'NPM_CONFIG_USERCONFIG': str(config / 'npmrc'), 'NPM_CONFIG_GLOBALCONFIG': str(config / 'npm-global'),
    'NPM_CONFIG_CACHE': str(root / 'npm-cache'), 'NPM_CONFIG_LOGS_MAX': '0',
    'NPM_CONFIG_UPDATE_NOTIFIER': 'false', 'NODE_OPTIONS': '', 'NODE_PATH': '',
}
if mode == 'denied':
    env['PROXYSTUDIO_TEST_SYSTEM_ERROR'] = '已取消系统网络配置授权（原生验收模拟），未提交更改'
bundle = root / f'ProxyStudio Native {mode}.app'
executable = bundle / 'Contents' / 'MacOS' / 'native_check'
executable.parent.mkdir(parents=True, mode=0o700)
# Freeze the executable for this run. A later cargo build must not change an
# already prepared app or invalidate its manifest hash before it is launched.
runtime = executable
shutil.copy2(binary, runtime)
runtime.chmod(0o700)
identifier = 'com.proxystudio.native-check.' + root.name.rsplit('-', 1)[-1]
env['PROXYSTUDIO_NATIVE_ID'] = identifier
if mode in ('busy', 'tray-busy'):
    env['PROXYSTUDIO_TEST_BUSY_MS'] = '15000'
if mode == 'tray-minimize':
    env['PROXYSTUDIO_TEST_MINIMIZE'] = '1'
with (bundle / 'Contents' / 'Info.plist').open('wb') as f:
    plistlib.dump({
        'CFBundleIdentifier': identifier, 'CFBundleName': f'ProxyStudio Native {mode}',
        'CFBundleDisplayName': f'ProxyStudio Native {mode}', 'CFBundleExecutable': 'native_check',
        'CFBundlePackageType': 'APPL', 'CFBundleVersion': '1', 'NSHighResolutionCapable': True,
        'LSMinimumSystemVersion': '13.0',
    }, f)
command = ['/usr/bin/open', '-na', str(bundle), '--stdout', str(root / 'native.log'), '--stderr', str(root / 'native.log')]
for key, value in env.items():
    command.extend(['--env', key + '=' + value])
command.extend(['--args', str(data)])
if mode in ('write', 'denied', 'backup-failure'):
    command.append('--enable-write')
if mode in ('tray', 'tray-busy', 'tray-minimize'):
    command.append('--enable-tray')
# LaunchServices must launch the Mach-O executable itself. A shell executable
# wrapper leaves its menu-bar item without a rendered status window on macOS.
# Double-clicking this bundle without the launcher fails before constructing
# the app, because the isolated data-directory argument is required.
launcher = root / 'launch-native-check.sh'
if mode == 'tray-minimize':
    launcher.write_text('#!/bin/sh\n[ "$#" -eq 0 ] || { echo "This launcher accepts no arguments." >&2; exit 2; }\nexec ' + shlex.join(command) + '\n')
else:
    launcher.write_text('#!/bin/sh\nexec ' + shlex.join(command) + ' "$@"\n')
launcher.chmod(0o700)
manifest = {
    'root': str(root), 'bundle': str(bundle), 'bundleId': identifier, 'mode': mode,
    'launcher': str(launcher),
    'data': str(data), 'git': str(config / 'gitconfig'), 'npm': str(config / 'npmrc'),
    'binary': str(runtime), 'binarySHA256': hashlib.sha256(runtime.read_bytes()).hexdigest(),
    'osVersion': subprocess.check_output(['/usr/bin/sw_vers', '-productVersion'], text=True).strip(),
    'fixtures': {str(path): {'sha256': hashlib.sha256(path.read_bytes()).hexdigest(), 'mode': path.stat().st_mode & 0o777} for path in fixtures},
}
(root / 'manifest.json').write_text(json.dumps(manifest, ensure_ascii=False, indent=2))
(root / 'manifest.json').chmod(0o600)
print(json.dumps(manifest, ensure_ascii=False, indent=2))
PY
