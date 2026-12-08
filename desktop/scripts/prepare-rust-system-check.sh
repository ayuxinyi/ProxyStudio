#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 0 ]] || { echo '此脚本仅准备只读预检，不接受执行或写入参数。' >&2; exit 1; }
[[ "$(uname -s)" == Darwin ]] || { echo '需要 macOS。' >&2; exit 1; }
desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for tool in cargo git node npm python3; do command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }; done
manifest="$desktop_root/rust/proxy-service/Cargo.toml"
cargo build --locked --manifest-path "$manifest" --features test-support --example native-system-check
target="$(cargo metadata --manifest-path "$manifest" --format-version 1 --no-deps | python3 -c 'import json,sys;print(json.load(sys.stdin)["target_directory"])')"

# No OS writes and no app launch. Run/restore are separate, reviewed operations.
python3 - "$target/debug/examples/native-system-check" <<'PY'
import hashlib, json, os, pathlib, shlex, shutil, subprocess, sys, tempfile

root = pathlib.Path(tempfile.mkdtemp(prefix='proxystudio-system-')).resolve()
data, home = root / 'data', root / 'home'
for directory in [data, home, root / 'bin', root / 'xdg']:
    directory.mkdir(mode=0o700)
fixtures = {root/'gitconfig': '[user]\n name = native-system-sentinel\n', root/'npmrc': 'registry=https://registry.example.invalid\n'}
for path, value in fixtures.items():
    path.write_text(value)
    path.chmod(0o600)
runtime = root / 'bin' / 'native-system-check'
shutil.copy2(sys.argv[1], runtime)
runtime.chmod(0o700)
env = {
    'PATH': os.environ['PATH'], 'HOME': str(home), 'XDG_CONFIG_HOME': str(root/'xdg'),
    'TMPDIR': str(root), 'LANG': 'en_US.UTF-8', 'PROXYSTUDIO_TEST_ROOT': str(root),
    'GIT_CONFIG_GLOBAL': str(root/'gitconfig'), 'GIT_CONFIG_NOSYSTEM': '1',
    'GIT_CONFIG_COUNT': '0', 'GIT_CONFIG_PARAMETERS': '',
    'NPM_CONFIG_USERCONFIG': str(root/'npmrc'), 'NPM_CONFIG_GLOBALCONFIG': str(root/'npm-global'),
    'NPM_CONFIG_CACHE': str(root/'npm-cache'), 'NPM_CONFIG_LOGS_MAX': '0',
    'NPM_CONFIG_UPDATE_NOTIFIER': 'false', 'NODE_OPTIONS': '', 'NODE_PATH': '',
}
result = subprocess.run([str(runtime), str(data), 'preflight'], env=env, text=True, capture_output=True)
if result.returncode:
    print(result.stderr, file=sys.stderr)
    raise SystemExit(result.returncode)
command = ['/usr/bin/env', '-i', *[key+'='+value for key,value in env.items()], str(runtime), str(data)]
launcher = root / 'native-check'
launcher.write_text('#!/bin/sh\nexec '+shlex.join(command)+' "$@"\n')
launcher.chmod(0o700)
summary = json.loads(result.stdout)
manifest = {
    'root': str(root), 'data': str(data), 'launcher': str(launcher),
    'binary': str(runtime), 'binarySHA256': hashlib.sha256(runtime.read_bytes()).hexdigest(),
    'status': 'prepared-only', 'systemWrites': 0,
    'preflight': summary,
    'fixtures': {str(p): {'sha256': hashlib.sha256(p.read_bytes()).hexdigest(), 'mode': p.stat().st_mode & 0o777} for p in fixtures},
}
for name, value in [('preflight-result.json', summary), ('manifest.json', manifest)]:
    path=root/name
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2))
    path.chmod(0o600)
print(json.dumps(manifest, ensure_ascii=False, indent=2))
PY
