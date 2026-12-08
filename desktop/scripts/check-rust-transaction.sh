#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 0 ]] || { echo '此检查不接受参数；不请求真实授权或访问系统网络偏好设置。' >&2; exit 1; }
[[ "$(uname -s)" == Darwin ]] || { echo '需要 macOS。' >&2; exit 1; }
desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for tool in cargo python3; do command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }; done
manifest="$desktop_root/rust/proxy-native/transaction-check/Cargo.toml"
cargo fmt --manifest-path "$manifest" --check
cargo clippy --locked --manifest-path "$manifest" --all-targets -- -D warnings
cargo build --locked --manifest-path "$manifest"
target="$(cargo metadata --locked --manifest-path "$manifest" --format-version 1 --no-deps | python3 -c 'import json,sys;print(json.load(sys.stdin)["target_directory"])')"

python3 - "$target/debug/proxy-transaction-check" <<'PY'
import base64, hashlib, json, os, pathlib, plistlib, re, shutil, subprocess, sys, tempfile

root = pathlib.Path(tempfile.mkdtemp(prefix='proxystudio-transaction-')).resolve()
root.chmod(0o700)
runtime = root / 'native-transaction-check'
shutil.copy2(pathlib.Path(sys.argv[1]).resolve(), runtime)
runtime.chmod(0o700)

def save(name, value):
    path = root / name
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2)+'\n')
    path.chmod(0o600)

# Audit the exact private copy before it can execute. No Security or SC function
# is allowed, even a read-only one; framework constants are data, not functions.
imports = subprocess.check_output(['/usr/bin/nm', '-u', str(runtime)], text=True)
framework_imports = sorted(set(re.findall(r'\b_((?:SC|Authorization)\w+)\b', imports)))
save('import-audit.json', {'passed': not framework_imports, 'blockedImports': framework_imports})
if framework_imports:
    raise SystemExit('Unsafe framework imports: '+', '.join(framework_imports))

home = pathlib.Path.home()
paths = {home/'.gitconfig', home/'.config/git/config', home/'.npmrc'}
paths.update(home/'Library/Application Support/ProxyStudio'/name
             for name in ['studio_settings.json', 'ui_prefs.json'])
if os.environ.get('XDG_CONFIG_HOME'):
    paths.add(pathlib.Path(os.environ['XDG_CONFIG_HOME']).expanduser().absolute()/'git/config')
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
    proxies = {key: {'present': 'Proxies' in value, 'value': value.get('Proxies', {})}
               for key, value in services.items()}
    return {'proxiesPlist': plistlib.dumps(proxies, fmt=plistlib.FMT_XML).decode(),
            'storedServiceCount': len(services),
            'configs': {str(path): fingerprint(path) for path in sorted(paths)}}

def execute(arguments):
    try:
        return subprocess.run([str(runtime), *arguments], capture_output=True, text=True, timeout=10)
    except subprocess.TimeoutExpired as error:
        def decoded(value): return value.decode() if isinstance(value, bytes) else value or ''
        return subprocess.CompletedProcess([str(runtime), *arguments], 124,
            decoded(error.stdout), 'Native check timed out. '+decoded(error.stderr))

def verify(result):
    def require(condition, message):
        if not condition: raise RuntimeError(message)
    def config(value):
        require(isinstance(value, dict) and type(value.get('exists')) is bool and
                isinstance(value.get('encoded'), str), 'Malformed native config snapshot')
        if not value['exists']:
            require(value['encoded'] == '', 'Absent snapshot contains data')
            return False, None
        decoded = plistlib.loads(base64.b64decode(value['encoded'], validate=True))
        require(isinstance(decoded, dict), 'Snapshot is not a plist dictionary')
        return True, decoded
    require(isinstance(result, dict) and result.get('passed') is True and
            result.get('evidence') == 'injected-shared-native-transaction' and
            result.get('realSystemWriteCalls') == 0 and
            all(result.get(key) is False for key in ['realAuthorizationRequested', 'realPreferencesOpened',
                                                    'realNetworkSwitchVerified', 'realPartialApplyVerified']),
            'Missing native evidence boundaries')
    cases = result.get('cases')
    require(isinstance(cases, list) and len(cases) == 20 and
            len({case['case'] for case in cases}) == 20, 'Missing transaction cases')
    for mode, case in enumerate(cases):
        require(case.get('passed') is True, 'Native case failed')
        state = {key: config(case['report'][key]) for key in
                 ['before', 'target', 'current', 'staged', 'persisted', 'runtime', 'otherBefore', 'otherAfter']}
        success = mode in [0, 13, 14, 15, 19]
        require((case.get('error') is None) == success, 'Unexpected case outcome')
        for actual, expected in [('staged', 'target' if success or mode in [11, 12] else 'current'),
                                 ('persisted', 'target' if success or mode == 12 else 'current'),
                                 ('runtime', 'target' if success else 'current'), ('otherAfter', 'otherBefore')]:
            require(state[actual] == state[expected], f'{case["case"]}: independent {actual} mismatch')
        require((state['before'] != state['current']) == (mode in [9, 16, 17, 18]),
                'Conflict fixture mismatch')
        require(state['before'] != state['target'], 'Fixture does not change the target')
        if mode == 13: require(state['target'] == (False, None), 'Clear did not remove configuration')
        if mode in [14, 16]: require(state['before'] == (False, None), 'Missing absent fixture')
        if mode == 16: require(state['current'] == (True, {}), 'Missing empty fixture')
        if mode == 17: require(state['before'] == (True, {}) and state['current'] == (False, None), 'Missing inverse fixture')
        if state['before'][0] and state['before'][1] and state['target'][0]:
            require(state['target'][1]['Unrelated'] == state['before'][1]['Unrelated'], 'Opaque fields changed')

before = snapshot()
save('before.json', before)
rejections, completed, result, failure, plist_verified = [], None, None, None, False
try:
    for arguments in [['--enable-write'], ['--interactive'], ['--real'], ['run'],
                      ['restore', 'not-a-real-service'], ['check', 'extra']]:
        rejected = execute(arguments)
        rejections.append({'arguments': arguments, 'passed': rejected.returncode == 1 and
                           not rejected.stdout and '不接受参数' in rejected.stderr})
    completed = execute([])
    save('process.json', {'exitCode': completed.returncode, 'stdout': completed.stdout, 'stderr': completed.stderr})
    if completed.returncode == 0:
        result = json.loads(completed.stdout)
        verify(result)
        plist_verified = True
except Exception as error:
    failure = str(error)
finally:
    # A timeout, abort or malformed report still requires an independent state
    # comparison. This runner has no recovery/write path.
    after = snapshot()
    save('after.json', after)
    save('argument-checks.json', rejections)

passed = (failure is None and completed is not None and completed.returncode == 0 and
          before == after and len(rejections) == 6 and all(item['passed'] for item in rejections) and
          isinstance(result, dict) and result.get('passed') is True and
          len(result.get('cases', [])) == 20 and all(item.get('passed') is True for item in result['cases']))
summary = {'passed': passed, 'root': str(root), 'binary': str(runtime),
           'binarySHA256': hashlib.sha256(runtime.read_bytes()).hexdigest(),
           'frameworkImportFencePassed': True, 'realSecurityOrSCFunctionImports': framework_imports,
           'independentPlistVerificationPassed': plist_verified,
           'argumentRejectionsPassed': sum(item['passed'] for item in rejections),
           'systemProxyRecordsUnchanged': before['proxiesPlist'] == after['proxiesPlist'],
           'storedServicesCompared': before['storedServiceCount'],
           'configsUnchanged': before['configs'] == after['configs'], 'configPathsCompared': len(paths),
           'failure': failure, 'nativeResult': result}
save('result.json', summary)
# Full synthetic states/traces stay in the private result file for inspection.
print(json.dumps({key: value for key, value in summary.items() if key != 'nativeResult'} |
                 {'casesPassed': len(result['cases']) if passed else 0},
                 ensure_ascii=False, indent=2))
if not passed: raise SystemExit(1)
PY
