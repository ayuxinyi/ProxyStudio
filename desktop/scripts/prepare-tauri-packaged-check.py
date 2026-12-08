#!/usr/bin/env python3
"""Prepare a real Tauri bundle for isolated, read-only native acceptance.

Preparation opens no application. Use only the generated fixed-argument launchers.
The regular entrypoint is compiled with a temporary identifier and incognito view.
"""

import json
from pathlib import Path
import platform
import plistlib
import shlex
import shutil
import subprocess
import sys
import tempfile
import uuid

from rust_macos_bundle import inspect_bundle, macos_icon, private_text, sha256


def fixture_case(root, name, bundle):
    case = root / name
    config = case / 'configs'
    home, data = config / 'home', config / 'data'
    for directory in (home, config / 'xdg', case / 'tmp'):
        directory.mkdir(parents=True, mode=0o700)
    git, npm = config / 'gitconfig', config / 'npmrc'
    private_text(git, '[user]\n name = packaged-readonly-sentinel\n')
    private_text(npm, 'registry=https://registry.example.invalid\n')
    search = '/usr/bin:/bin:/usr/sbin:/sbin'
    marker = case / 'npm-wrapper-executed'
    if name == 'tool-errors':
        tools = case / 'tools'
        tools.mkdir(mode=0o700)
        private_text(tools / 'git', '#!/bin/sh\nprintf synthetic-private-output\nprintf synthetic-private-error >&2\nexit 74\n')
        private_text(tools / 'npm', '#!/bin/sh\n: > ' + shlex.quote(str(marker)) + '\nexit 75\n')
        for path in tools.iterdir():
            path.chmod(0o700)
        search = str(tools) + ':' + search
    environment = {
        'PATH': search, 'HOME': str(home), 'XDG_CONFIG_HOME': str(config / 'xdg'),
        'TMPDIR': str(case / 'tmp') + '/', 'LANG': 'en_US.UTF-8',
        'GIT_CONFIG_GLOBAL': str(git), 'GIT_CONFIG_NOSYSTEM': '1',
        'GIT_CONFIG_COUNT': '0', 'GIT_CONFIG_PARAMETERS': '',
        'NPM_CONFIG_USERCONFIG': str(npm), 'NPM_CONFIG_GLOBALCONFIG': str(config / 'npm-global'),
        'NPM_CONFIG_CACHE': str(case / 'npm-cache'), 'NPM_CONFIG_LOGS_MAX': '0',
        'NPM_CONFIG_UPDATE_NOTIFIER': 'false', 'NODE_OPTIONS': '', 'NODE_PATH': '',
    }
    for key in ('HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'NO_PROXY'):
        environment[key] = environment[key.lower()] = ''
    stdout, stderr = case / 'stdout.log', case / 'stderr.log'
    for path in (stdout, stderr):
        private_text(path, '')
    command = ['/usr/bin/open', '-na', str(bundle), '--stdout', str(stdout), '--stderr', str(stderr)]
    for key, value in environment.items():
        command.extend(['--env', f'{key}={value}'])
    command.extend(['--args', '--data-dir', str(data)])
    launcher = case / 'launch-readonly.sh'
    # Do not forward caller argv: a validation launcher must never enable writes.
    private_text(launcher, '#!/bin/sh\n[ "$#" -eq 0 ] || { echo "This launcher accepts no arguments." >&2; exit 2; }\nexec ' + shlex.join(command) + '\n')
    launcher.chmod(0o700)
    return {
        'root': str(case), 'launcher': str(launcher), 'data': str(data),
        'git': str(git), 'npm': str(npm), 'npmWrapperMarker': str(marker),
        'stdout': str(stdout), 'stderr': str(stderr),
        'fixtures': {str(path): {'sha256': sha256(path), 'mode': path.stat().st_mode} for path in (git, npm)},
    }


def main():
    if sys.platform != 'darwin' or len(sys.argv) != 1:
        raise SystemExit('usage on macOS: prepare-tauri-packaged-check.py (no arguments)')
    for tool in ('bun', 'cargo'):
        if not shutil.which(tool):
            raise SystemExit(f'Missing build tool: {tool}')
    repo = Path(__file__).resolve().parents[2]
    frontend = repo / 'desktop/frontend'
    config = json.loads((frontend / 'src-tauri/tauri.conf.json').read_text())
    root = Path(tempfile.mkdtemp(prefix='proxystudio-packaged-')).resolve()
    root.chmod(0o700)
    identifier = 'com.proxystudio.packaged-check.run' + uuid.uuid4().hex
    product = 'ProxyStudio Packaged ' + root.name.rsplit('-', 1)[-1]
    source_icon = (frontend / 'src-tauri' / config['bundle']['icon'][0]).resolve(strict=True)
    icon = macos_icon(root, source_icon)
    windows = config['app']['windows']
    for window in windows:
        window['incognito'] = True
        window['title'] = 'ProxyStudio · 打包只读验收'
    override = {
        'identifier': identifier, 'productName': product,
        'app': {'windows': windows},
        'bundle': {'active': True, 'createUpdaterArtifacts': False, 'icon': [str(icon), str(source_icon)]},
    }
    override_path = root / 'tauri.acceptance.json'
    private_text(override_path, json.dumps(override, ensure_ascii=False, indent=2))
    command = ['bun', 'run', 'tauri', 'build', '--debug', '--ci', '--bundles', 'app',
               '--features', 'custom-protocol', '--config', str(override_path),
               '--no-sign', '--no-binary-patching']
    build_log = root / 'build.log'
    private_text(build_log, '')
    with build_log.open('w') as log:
        result = subprocess.run(command, cwd=frontend, stdout=log, stderr=subprocess.STDOUT)
    if result.returncode:
        raise SystemExit(f'Bundle preparation failed ({result.returncode}); log: {build_log}')
    target = Path(json.loads(subprocess.check_output(
        ['cargo', 'metadata', '--locked', '--manifest-path', 'src-tauri/Cargo.toml',
         '--no-deps', '--format-version', '1'], cwd=frontend, text=True))['target_directory'])
    source = target / 'debug/bundle/macos' / (product + '.app')
    bundle = root / source.name
    shutil.copytree(source, bundle, symlinks=True)
    info = plistlib.loads((bundle / 'Contents/Info.plist').read_bytes())
    if info['CFBundleIdentifier'] != identifier:
        raise SystemExit('Generated bundle identifier does not match the isolated build.')
    binary = bundle / 'Contents/MacOS' / info['CFBundleExecutable']
    if binary.name != 'proxystudio-readonly':
        raise SystemExit('Expected the real desktop entrypoint, not an acceptance example.')
    inspection = inspect_bundle(bundle, {
        'identifier': identifier, 'executable': binary.name, 'version': config['version'],
        'architecture': platform.machine(),
        'minimumSystemVersion': config['bundle']['macOS']['minimumSystemVersion'],
    })
    cases = {name: fixture_case(root, name, bundle) for name in ('standard', 'tool-errors')}
    manifest = {
        'root': str(root), 'bundle': str(bundle), 'bundleId': identifier,
        'binary': str(binary), 'binarySHA256': sha256(binary),
        'version': config['version'], 'override': str(override_path), 'buildLog': str(build_log),
        'architectures': subprocess.check_output(['/usr/bin/lipo', '-archs', str(binary)], text=True).split(),
        'osVersion': subprocess.check_output(['/usr/bin/sw_vers', '-productVersion'], text=True).strip(),
        'buildCommand': command, 'sourceEntry': 'src-tauri/src/main.rs',
        'sourceIcon': str(source_icon), 'sourceIconSHA256': sha256(source_icon),
        'generatedIcon': str(icon), 'generatedIconSHA256': sha256(icon),
        'inspection': inspection,
        'incognito': True, 'explicitSigningDisabled': True, 'binaryPatchingDisabled': True,
        'cases': cases,
    }
    private_text(root / 'manifest.json', json.dumps(manifest, ensure_ascii=False, indent=2))
    print(json.dumps({'manifest': str(root / 'manifest.json'), 'bundle': str(bundle),
                      'launchers': {name: case['launcher'] for name, case in cases.items()}}, ensure_ascii=False, indent=2))


if __name__ == '__main__':
    main()
