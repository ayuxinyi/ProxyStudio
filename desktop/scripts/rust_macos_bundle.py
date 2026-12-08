"""Shared macOS icon generation and static checks for the local Rust bundle."""

import hashlib
import json
from pathlib import Path
import plistlib
import posixpath
import subprocess


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def private_text(path, text):
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    path.write_text(text)
    path.chmod(0o600)


def macos_icon(root, source):
    # Derive the macOS representation without changing the existing artwork.
    iconset = root / 'ProxyStudio.iconset'
    iconset.mkdir(mode=0o700)
    for size in (16, 32, 128, 256, 512):
        for scale in (1, 2):
            pixels = str(size * scale)
            suffix = '@2x' if scale == 2 else ''
            output = iconset / f'icon_{size}x{size}{suffix}.png'
            subprocess.run(['/usr/bin/sips', '-z', pixels, pixels, str(source),
                            '--out', str(output)], check=True, capture_output=True)
    target = root / 'appicon.icns'
    subprocess.run(['/usr/bin/iconutil', '-c', 'icns', '-o', str(target), str(iconset)],
                   check=True, capture_output=True)
    return target


def bundle_inventory(bundle):
    if bundle.is_symlink() or not bundle.is_dir():
        raise ValueError('Bundle must be a real directory, not a symlink.')
    files = {}
    for path in sorted(bundle.rglob('*')):
        if path.is_symlink():
            raise ValueError('This local bundle does not support symlinks.')
        if path.is_dir():
            continue
        if not path.is_file():
            raise ValueError('Bundle contains a non-regular file.')
        files[path.relative_to(bundle).as_posix()] = {
            'sha256': sha256(path), 'size': path.stat().st_size,
            'mode': path.stat().st_mode & 0o7777,
        }
    return files


def tool_output(command):
    return subprocess.check_output(command, text=True, stderr=subprocess.STDOUT, timeout=30)


def inspect_bundle(bundle, expected):
    # Inventory first, before following any file named by untrusted plist data.
    bundle_inventory(bundle)
    info_path = bundle / 'Contents/Info.plist'
    info = plistlib.loads(info_path.read_bytes())
    if not isinstance(info, dict):
        raise ValueError('Bundle Info.plist must contain a dictionary.')
    fields = {
        'CFBundleIdentifier': 'identifier', 'CFBundleExecutable': 'executable',
        'CFBundleShortVersionString': 'version', 'CFBundleVersion': 'version',
        'LSMinimumSystemVersion': 'minimumSystemVersion',
    }
    for field, key in fields.items():
        if info.get(field) != expected[key]:
            raise ValueError(f'Bundle metadata mismatch: {field}')
    executable = info['CFBundleExecutable']
    icon = info.get('CFBundleIconFile')
    for name in (executable, icon):
        if not isinstance(name, str) or not name or Path(name).name != name or name in ('.', '..'):
            raise ValueError('Bundle executable and icon must be simple file names.')
    binary = bundle / 'Contents/MacOS' / executable
    image = bundle / 'Contents/Resources' / icon
    if not binary.is_file() or binary.stat().st_mode & 0o111 == 0:
        raise ValueError('Bundle main executable is missing or not executable.')
    image_data = image.read_bytes() if image.is_file() else b''
    if len(image_data) <= 8 or image_data[:4] != b'icns' or int.from_bytes(image_data[4:8], 'big') != len(image_data):
        raise ValueError('Bundle macOS icon is missing or invalid.')
    tool_output(['/usr/bin/plutil', '-lint', str(info_path)])
    architectures = tool_output(['/usr/bin/lipo', '-archs', str(binary)]).split()
    if architectures != [expected['architecture']]:
        raise ValueError('Bundle architecture does not match the local build contract.')
    links = tool_output(['/usr/bin/otool', '-L', str(binary)])
    libraries = [line.strip().split(' (', 1)[0] for line in links.splitlines()[1:] if line.strip()]
    if not libraries or not all(posixpath.normpath(path).startswith(('/System/Library/', '/usr/lib/'))
                                for path in libraries):
        raise ValueError('Bundle links a non-system library; packaging support is required.')
    return {'binarySHA256': sha256(binary), 'iconSHA256': sha256(image),
            'architectures': architectures, 'linkedLibraries': libraries,
            'declaredMinimumSystemVersion': info['LSMinimumSystemVersion']}


def verify_manifest(path):
    record = json.loads(path.read_text())
    if not isinstance(record, dict) or type(record.get('schemaVersion')) is not int or record['schemaVersion'] != 1:
        raise ValueError('Unsupported Rust macOS artifact manifest schema.')
    if record.get('kind') != 'proxystudio-rust-macos-local' or record.get('status') != 'built-and-verified':
        raise ValueError('Manifest is not a completed local Rust macOS build.')
    name = record.get('bundle')
    if not isinstance(name, str) or Path(name).name != name or not name.endswith('.app'):
        raise ValueError('Manifest bundle must be a sibling .app directory.')
    expected = record.get('expected')
    keys = ('identifier', 'executable', 'version', 'minimumSystemVersion', 'architecture')
    if not isinstance(expected, dict) or any(not isinstance(expected.get(key), str) or not expected[key] for key in keys):
        raise ValueError('Manifest is missing its bundle contract.')
    bundle = path.resolve().parent / name
    details = inspect_bundle(bundle, expected)
    if bundle_inventory(bundle) != record.get('files') or details != record.get('inspection'):
        raise ValueError('Bundle files or resource inspection differ from the recorded build.')
    return {'manifest': str(path.resolve()), 'bundle': str(bundle), 'verified': True,
            'files': len(record['files']), **details}
