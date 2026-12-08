#!/usr/bin/env python3
"""Check the real diagnostic entry and a temporary, relocated native bundle.

Only --diagnose is launched. No GUI, signing, network, proxy writes or installers.
The temporary application and private evidence are retained for inspection.
"""

import hashlib
import json
import os
import pathlib
import platform
import plistlib
import shlex
import shutil
import subprocess
import sys
import tempfile
import uuid


def private_json(path, value):
    with path.open('x', encoding='utf-8') as file:
        path.chmod(0o600)
        json.dump(value, file, ensure_ascii=False, indent=2)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def program(path, marker):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text('#!/bin/sh\nprintf synthetic-private-content\n: > ' + shlex.quote(str(marker)) + '\n')
    path.chmod(0o700)


def validate(report, version):
    assert type(report['schemaVersion']) is int and report['schemaVersion'] == 1
    assert report['application'] == 'ProxyStudio' and report['version'] == version
    # Rust reports aarch64; macOS/lipo use arm64 for the same host architecture.
    rust_arch = {'arm64': 'aarch64'}.get(platform.machine(), platform.machine())
    assert report['platform'] == 'darwin' and report['architecture'] == rust_arch
    assert report['checkKind'] == 'pathsOnly'
    deps = report['dependencies']
    assert type(deps['allResolved']) is bool
    for name in ('git', 'node', 'npm'):
        item = deps['tools'][name]
        assert type(item['resolved']) is bool
        if item['resolved']:
            assert isinstance(item['path'], str) and pathlib.Path(item['path']).is_absolute()
            assert item['error'] is None
        else:
            assert item['path'] is None and isinstance(item['error'], str) and item['error']
        if name == 'npm':
            for key in ('nodePath', 'iniModule'):
                if item['resolved']:
                    assert isinstance(item[key], str) and pathlib.Path(item[key]).is_absolute()
                else:
                    assert item[key] is None
    assert deps['allResolved'] == all(deps['tools'][n]['resolved'] for n in ('git', 'node', 'npm'))
    assert 'synthetic-private-content' not in json.dumps(report)


def main():
    if not __debug__:
        raise SystemExit('Startup verification requires Python assertions; disable optimization.')
    if sys.platform != 'darwin' or len(sys.argv) != 2:
        raise SystemExit('usage on macOS: verify-tauri-startup.py <production-debug-binary>')
    binary = pathlib.Path(sys.argv[1]).resolve(strict=True)
    repo = pathlib.Path(__file__).resolve().parents[2]
    config = json.loads((repo / 'desktop/frontend/src-tauri/tauri.conf.json').read_text())
    version = config['version']
    root = pathlib.Path(tempfile.mkdtemp(prefix='proxystudio-startup-')).resolve()
    root.chmod(0o700)
    home = root / 'home'
    home.mkdir(mode=0o700)
    sentinels = [home / '.gitconfig', home / '.npmrc']
    for path in sentinels:
        path.write_text('# synthetic-private-content\n')
        path.chmod(0o600)
    original = {str(path): (digest(path), path.stat().st_mode) for path in sentinels}
    marker = root / 'tool-executed'
    tools = root / '工具 空格/bin'
    for name in ('git', 'node'):
        program(tools / name, marker)
    cli = root / 'npm/bin/npm-cli.js'
    program(cli, marker)
    (root / 'npm/node_modules/ini').mkdir(parents=True)
    (tools / 'npm').symlink_to(cli)
    env = {
        'PATH': str(tools), 'HOME': str(home), 'LANG': 'en_US.UTF-8',
        'GIT_CONFIG_GLOBAL': str(sentinels[0]), 'NPM_CONFIG_USERCONFIG': str(sentinels[1]),
    }
    evidence = {'cases': {}, 'root': str(root), 'version': version}

    def diagnostic(name, args, environment, cwd=root, expected=None, executable=binary):
        result = subprocess.run([str(executable), *args], cwd=cwd, env=environment,
                                capture_output=True, text=True, timeout=15)
        if expected is not None:
            assert result.returncode == expected, (name, result.returncode)
        assert not result.stderr, name
        report = json.loads(result.stdout)
        validate(report, version)
        assert result.returncode == (0 if report['dependencies']['allResolved'] else 1)
        assert not marker.exists(), 'diagnosis executed an external tool'
        evidence['cases'][name] = {'exitCode': result.returncode, 'report': report}
        return report

    diagnostic('standard-paths', ['--diagnose'], env, expected=0)
    diagnostic('no-home', ['--diagnose'], {k: v for k, v in env.items() if k != 'HOME'}, expected=0)
    wrapper = root / 'unsupported/bin/npm'
    program(wrapper, marker)
    bad_env = {**env, 'PATH': os.pathsep.join((str(wrapper.parent), str(tools)))}
    bad = diagnostic('unsupported-npm', ['--diagnose'], bad_env, expected=1)
    assert bad['dependencies']['tools']['git']['resolved']
    assert not bad['dependencies']['tools']['npm']['resolved']
    shadow = diagnostic('relative-path-shadow', ['--diagnose'], {**env, 'PATH': '.'}, cwd=tools)
    assert shadow['dependencies']['tools']['git']['path'] != str((tools / 'git').resolve())

    forbidden = root / 'must-not-create'
    for index, flags in enumerate((
        ['--diagnose', '--enable-write'], ['--enable-tray', '--diagnose'],
        ['--diagnose', '--data-dir', str(forbidden)], ['--diagnose', '--diagnose'],
    )):
        result = subprocess.run([str(binary), *flags], cwd=root, env=env,
                                capture_output=True, text=True, timeout=15)
        assert result.returncode == 2 and not result.stdout
        assert '--diagnose' in result.stderr and not forbidden.exists() and not marker.exists()
        evidence['cases'][f'incompatible-options-{index}'] = {'exitCode': result.returncode}

    bundle = root / 'ProxyStudio Rust Startup Check.app'
    copied = bundle / 'Contents/MacOS/proxystudio-readonly'
    copied.parent.mkdir(parents=True, mode=0o700)
    shutil.copy2(binary, copied)
    copied.chmod(0o700)
    identifier = 'com.proxystudio.startup-check.' + uuid.uuid4().hex
    info = {
        'CFBundleIdentifier': identifier, 'CFBundleName': 'ProxyStudio Rust Startup Check',
        'CFBundleExecutable': copied.name, 'CFBundlePackageType': 'APPL',
        'CFBundleVersion': version, 'CFBundleShortVersionString': version,
        'LSMinimumSystemVersion': config['bundle']['macOS']['minimumSystemVersion'],
        'NSHighResolutionCapable': True,
    }
    with (bundle / 'Contents/Info.plist').open('xb') as file:
        plistlib.dump(info, file)
    subprocess.run(['/usr/bin/plutil', '-lint', str(bundle / 'Contents/Info.plist')], check=True, capture_output=True)
    arches = subprocess.check_output(['/usr/bin/lipo', '-archs', str(copied)], text=True).split()
    assert platform.machine() in arches
    links = subprocess.check_output(['/usr/bin/otool', '-L', str(copied)], text=True)
    dependencies = [line.strip().split(' (', 1)[0] for line in links.splitlines()[1:] if line.strip()]
    assert dependencies and all(p.startswith(('/System/Library/', '/usr/lib/')) for p in dependencies), dependencies
    assert digest(copied) == digest(binary)
    diagnostic('relocated-binary', ['--diagnose'], env, expected=0, executable=copied)

    # Launch only diagnostic mode; it returns before Tauri or singleton setup.
    for name, search in (('launch-fixture-path', str(tools)), ('launch-gui-path', '/usr/bin:/bin:/usr/sbin:/sbin')):
        stdout, stderr = root / f'{name}.json', root / f'{name}.stderr'
        for path in (stdout, stderr):
            path.touch(mode=0o600, exist_ok=False)
        command = ['/usr/bin/open', '-Wna', str(bundle), '--stdout', str(stdout), '--stderr', str(stderr)]
        for key, value in {**env, 'PATH': search}.items():
            command.extend(['--env', f'{key}={value}'])
        command.extend(['--args', '--diagnose'])
        result = subprocess.run(command, capture_output=True, text=True, timeout=20)
        assert result.returncode == 0, f'LaunchServices failed; evidence: {root}'
        report = json.loads(stdout.read_text())
        validate(report, version)
        assert not stderr.read_text() and not marker.exists()
        if name == 'launch-fixture-path':
            assert report['dependencies']['allResolved']
        # open's exit code is not the child process's diagnostic exit code.
        evidence['cases'][name] = {'launchServicesExitCode': result.returncode, 'report': report}

    assert not forbidden.exists()
    assert not (home / 'Library/Application Support/ProxyStudio').exists()
    for path in sentinels:
        assert original[str(path)] == (digest(path), path.stat().st_mode)
    assert digest(copied) == digest(binary)
    evidence.update({
        'bundle': str(bundle), 'bundleId': identifier, 'binarySHA256': digest(copied),
        'architectures': arches, 'linkedLibraries': dependencies, 'declaredMinimumSystemVersion': info['LSMinimumSystemVersion'],
        'osVersion': subprocess.check_output(['/usr/bin/sw_vers', '-productVersion'], text=True).strip(),
        'configSentinelsUnchanged': True, 'externalToolsExecuted': False,
        'explicitSigningCommandPerformed': False, 'guiAcceptancePerformed': False,
    })
    private_json(root / 'startup-result.json', evidence)
    print(json.dumps({'result': str(root / 'startup-result.json'), 'cases': len(evidence['cases']),
                      'bundle': str(bundle), 'externalToolsExecuted': False}, ensure_ascii=False, indent=2))


if __name__ == '__main__':
    main()
