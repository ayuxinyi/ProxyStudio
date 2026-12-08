#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 0 ]] || { echo '此检查不接受参数，不支持真实交互授权或系统写入。' >&2; exit 1; }
[[ "$(uname -s)" == Darwin ]] || { echo '需要 macOS。' >&2; exit 1; }
desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for tool in cargo python3; do command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }; done
manifest="$desktop_root/rust/proxy-native/authorization-check/Cargo.toml"
cargo fmt --manifest-path "$manifest" --check
cargo clippy --locked --manifest-path "$manifest" --all-targets -- -D warnings
cargo build --locked --manifest-path "$manifest"
target="$(cargo metadata --manifest-path "$manifest" --format-version 1 --no-deps | python3 -c 'import json,sys;print(json.load(sys.stdin)["target_directory"])')"

python3 - "$target/debug/proxy-authorization-check" <<'PY'
import hashlib, json, os, pathlib, plistlib, re, shutil, subprocess, sys, tempfile

binary = pathlib.Path(sys.argv[1]).resolve()
root = pathlib.Path(tempfile.mkdtemp(prefix='proxystudio-authorization-')).resolve()
root.chmod(0o700)
# Freeze outside the development/Desktop tree, matching the other native
# checks. authd must be able to resolve the executable's code identity.
runtime = root / 'native-authorization-check'
shutil.copy2(binary, runtime)
runtime.chmod(0o700)
subprocess.run(['/usr/bin/codesign', '--verify', '--strict', str(runtime)], check=True)
# Audit the frozen executable that will actually run. Unknown framework calls
# fail closed, including future alternative preference writers or auth APIs.
imports = subprocess.check_output(['/usr/bin/nm', '-u', str(runtime)], text=True)
framework_imports = set(re.findall(r'\b_((?:SC|Authorization)\w+)\b', imports))
allowed = {'SCError', 'SCErrorString', 'SCNetworkProtocolGetConfiguration',
           'SCNetworkProtocolGetEnabled', 'SCNetworkServiceCopyProtocol',
           'SCNetworkServiceGetServiceID', 'SCNetworkSetCopyCurrent', 'SCNetworkSetCopyServices',
           'AuthorizationCreate', 'AuthorizationCopyRights', 'AuthorizationFree'}
blocked = framework_imports - allowed
if blocked:
    raise SystemExit('Unsafe framework imports: '+', '.join(sorted(blocked)))
def save(name, value):
    path = root / name
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2)+'\n')
    path.chmod(0o600)

home = pathlib.Path.home()
paths = {home/'.gitconfig', home/'.npmrc', pathlib.Path(os.environ.get('XDG_CONFIG_HOME') or home/'.config')/'git/config'}
for name in ['GIT_CONFIG_GLOBAL', 'NPM_CONFIG_USERCONFIG', 'npm_config_userconfig']:
    if os.environ.get(name): paths.add(pathlib.Path(os.environ[name]).expanduser().absolute())

def fingerprint(path):
    if not os.path.lexists(path): return {'exists': False}
    stat = path.lstat()
    result = {'exists': True, 'mode': stat.st_mode, 'mtimeNs': stat.st_mtime_ns, 'inode': stat.st_ino}
    if path.is_symlink():
        result['link'] = os.readlink(path)
        result['target'] = fingerprint(path.resolve(strict=True))
    elif path.is_file(): result['sha256'] = hashlib.sha256(path.read_bytes()).hexdigest()
    else: raise RuntimeError('Unexpected config path type: '+str(path))
    return result

def snapshot():
    with open('/Library/Preferences/SystemConfiguration/preferences.plist', 'rb') as stream:
        services = plistlib.load(stream)['NetworkServices']
    proxies = {key: {'present': 'Proxies' in value, 'value': value.get('Proxies', {})} for key, value in services.items()}
    policy = subprocess.run(['/usr/bin/security', 'authorizationdb', 'read', 'system.preferences.network'], capture_output=True, check=True)
    # XML encoding keeps any native plist types intact in private JSON evidence.
    return {'proxiesPlist': plistlib.dumps(proxies, fmt=plistlib.FMT_XML).decode(),
            'storedServiceCount': len(services),
            'networkRightPlist': plistlib.dumps(plistlib.loads(policy.stdout), fmt=plistlib.FMT_XML).decode(),
            'toolConfigs': {str(path): fingerprint(path) for path in sorted(paths)}}

before = snapshot()
save('before.json', before)
def execute(arguments, timeout):
    try:
        return subprocess.run([str(runtime), *arguments], text=True, capture_output=True, timeout=timeout)
    except subprocess.TimeoutExpired as error:
        stdout, stderr = error.stdout or b'', error.stderr or b''
        return subprocess.CompletedProcess([str(runtime), *arguments], 124,
            stdout.decode() if isinstance(stdout, bytes) else stdout,
            'Native check timed out. '+(stderr.decode() if isinstance(stderr, bytes) else stderr))

rejections = []
for arguments in [['--enable-write'], ['--interactive'], ['--real'], ['run'], ['restore', 'not-a-real-service'], ['check', 'extra']]:
    rejected = execute(arguments, 5)
    rejections.append({'arguments': arguments, 'passed': rejected.returncode == 1 and not rejected.stdout and '不接受参数' in rejected.stderr})
save('argument-checks.json', rejections)
completed = execute([], 20)
# Always compare after a failed check too; a failing process is not proof of
# unchanged system state. No recovery write is needed or available here.
after = snapshot()
save('after.json', after)
save('process.json', {'exitCode': completed.returncode, 'stdout': completed.stdout, 'stderr': completed.stderr})
result = json.loads(completed.stdout) if completed.returncode == 0 else None
summary = {'passed': completed.returncode == 0 and before == after and all(item['passed'] for item in rejections) and bool(result and result.get('passed')),
           'root': str(root), 'binary': str(runtime), 'binarySHA256': hashlib.sha256(runtime.read_bytes()).hexdigest(),
           'frameworkImportFencePassed': True, 'systemProxyRecordsUnchanged': before['proxiesPlist'] == after['proxiesPlist'],
           'frameworkImports': sorted(framework_imports),
           'argumentRejectionsPassed': sum(item['passed'] for item in rejections),
           'storedServicesCompared': before['storedServiceCount'],
           'networkRightPolicyUnchanged': before['networkRightPlist'] == after['networkRightPlist'],
           'toolConfigsUnchanged': before['toolConfigs'] == after['toolConfigs'],
           'toolConfigPathsCompared': len(paths), 'nativeResult': result}
save('result.json', summary)
print(json.dumps(summary, ensure_ascii=False, indent=2))
if not summary['passed']: raise SystemExit(1)
PY
