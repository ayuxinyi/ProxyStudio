#!/usr/bin/env python3
"""Build an opt-in local arm64 debug app, or statically verify its manifest.

Neither operation launches the application, signs it, installs it, or publishes it.
The existing Go/Wails build remains independent.
"""

import argparse
import json
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tempfile
import tomllib

from rust_macos_bundle import bundle_inventory, inspect_bundle, macos_icon, private_text, sha256, verify_manifest


def build():
    for tool in ('bun', 'cargo'):
        if not shutil.which(tool):
            raise ValueError(f'Missing build tool: {tool}')
    repo = Path(__file__).resolve().parents[2]
    frontend = repo / 'desktop/frontend'
    if not (frontend / 'node_modules/.bin/tauri').is_file():
        raise ValueError('Missing installed frontend dependencies; install them separately before building.')
    config = json.loads((frontend / 'src-tauri/tauri.conf.json').read_text())
    package = json.loads((frontend / 'package.json').read_text())
    cargo = tomllib.loads((frontend / 'src-tauri/Cargo.toml').read_text())['package']
    version = config['version']
    if package['version'] != version or cargo['version'] != version:
        raise ValueError('Frontend, Tauri and Cargo versions must agree before packaging.')
    output = repo / 'desktop/build/bin/rust-macos'
    output.mkdir(parents=True, exist_ok=True, mode=0o700)
    root = Path(tempfile.mkdtemp(prefix=f'{version}-arm64-debug-', dir=output)).resolve()
    log_path = root / 'build.log'
    private_text(log_path, '')
    try:
        source_icon = (frontend / 'src-tauri' / config['bundle']['icon'][0]).resolve(strict=True)
        icon = macos_icon(root, source_icon)
        override = {'bundle': {'active': True, 'createUpdaterArtifacts': False,
                               'icon': [str(icon), str(source_icon)]}}
        override_path = root / 'tauri.bundle.json'
        private_text(override_path, json.dumps(override, indent=2))
        command = ['bun', 'run', 'tauri', 'build', '--debug', '--ci', '--bundles', 'app',
                   '--features', 'custom-protocol', '--config', str(override_path),
                   '--no-sign', '--no-binary-patching', '--', '--locked']
        with log_path.open('a') as log:
            subprocess.run(command, cwd=frontend, stdout=log, stderr=subprocess.STDOUT, check=True)
        target = Path(json.loads(subprocess.check_output(
            ['cargo', 'metadata', '--locked', '--manifest-path', 'src-tauri/Cargo.toml',
             '--no-deps', '--format-version', '1'], cwd=frontend, text=True))['target_directory'])
        source = target / 'debug/bundle/macos' / (config['productName'] + '.app')
        bundle = root / source.name
        shutil.copytree(source, bundle, symlinks=True)
        expected = {'identifier': config['identifier'], 'executable': cargo['name'],
                    'version': version, 'architecture': 'arm64',
                    'minimumSystemVersion': config['bundle']['macOS']['minimumSystemVersion']}
        details = inspect_bundle(bundle, expected)
        asset_command = ['cargo', 'test', '--locked', '--manifest-path', 'src-tauri/Cargo.toml',
                         '--features', 'custom-protocol', '--lib',
                         'tests::packaged_context_contains_the_current_frontend_assets', '--', '--exact']
        asset_test = subprocess.run(asset_command, cwd=frontend, stdout=subprocess.PIPE,
                                    stderr=subprocess.STDOUT, text=True)
        with log_path.open('a') as log:
            log.write(asset_test.stdout)
        asset_test.check_returncode()
        if not any(line.startswith('test result: ok. 1 passed; 0 failed;')
                   for line in asset_test.stdout.splitlines()):
            raise ValueError('The embedded-assets test did not execute exactly one passing test.')
        record = {
            'schemaVersion': 1, 'kind': 'proxystudio-rust-macos-local', 'status': 'built-and-verified',
            'bundle': bundle.name, 'expected': expected, 'inspection': details,
            'files': bundle_inventory(bundle), 'profile': 'debug', 'defaultRuntimeMode': 'readonly',
            'buildCommand': command, 'embeddedAssetsTestCommand': asset_command,
            'embeddedAssetsTestPassed': True,
            'frontendFiles': {p.relative_to(frontend / 'dist').as_posix(): sha256(p)
                              for p in sorted((frontend / 'dist').rglob('*')) if p.is_file()},
            'sourceIconSHA256': sha256(source_icon), 'generatedIconSHA256': sha256(icon),
            'signingExplicitlySkipped': True, 'binaryPatchingExplicitlySkipped': True,
            'guiLaunched': False, 'distributionVerified': False,
            'host': {'system': platform.system(), 'architecture': platform.machine()},
        }
        manifest = root / 'build-result.json'
        private_text(manifest, json.dumps(record, ensure_ascii=False, indent=2))
        return verify_manifest(manifest)
    except Exception as error:
        (root / 'build-result.json').unlink(missing_ok=True)
        raise RuntimeError(f'Rust macOS build failed; retained evidence: {root}; {error}') from error


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument('--verify', type=Path, metavar='MANIFEST', help='verify an existing build; do not rebuild or launch')
    args = parser.parse_args(argv)
    if sys.platform != 'darwin' or platform.machine() != 'arm64':
        raise ValueError('This local build and verification entry currently requires macOS arm64.')
    result = verify_manifest(args.verify) if args.verify else build()
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == '__main__':
    try:
        main()
    except (OSError, ValueError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
        print(str(error), file=sys.stderr)
        raise SystemExit(1)
