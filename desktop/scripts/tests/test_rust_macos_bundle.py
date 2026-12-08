"""Local artifact checks; synthetic tools do not establish native build evidence."""

from contextlib import redirect_stderr
import copy
import importlib.util
import io
import json
from pathlib import Path
import plistlib
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch


SCRIPTS = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(SCRIPTS))
import rust_macos_bundle as BUNDLE

SPEC = importlib.util.spec_from_file_location('rust_macos_build', SCRIPTS / 'build-rust-macos.py')
BUILD = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUILD)


class BundleTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.bundle = self.root / 'Local app.app'
        self.binary = self.bundle / 'Contents/MacOS/proxystudio-readonly'
        self.icon = self.bundle / 'Contents/Resources/appicon.icns'
        self.plist = self.bundle / 'Contents/Info.plist'
        self.binary.parent.mkdir(parents=True)
        self.icon.parent.mkdir(parents=True)
        self.binary.write_bytes(b'synthetic-binary')
        self.binary.chmod(0o755)
        self.icon.write_bytes(b'icns' + (12).to_bytes(4, 'big') + b'data')
        self.expected = {'identifier': 'com.proxystudio.rust-readonly',
                         'executable': 'proxystudio-readonly', 'version': '3.6.2',
                         'minimumSystemVersion': '13.0', 'architecture': 'arm64'}
        self.info = {'CFBundleIdentifier': self.expected['identifier'],
                     'CFBundleExecutable': self.expected['executable'],
                     'CFBundleShortVersionString': '3.6.2', 'CFBundleVersion': '3.6.2',
                     'LSMinimumSystemVersion': '13.0', 'CFBundleIconFile': 'appicon.icns'}
        self.write_plist()
        self.outputs = {'plutil': 'OK\n', 'lipo': 'arm64\n',
                        'otool': str(self.binary) + ':\n\t/usr/lib/libSystem.B.dylib (compatibility version 1.0.0)\n'}
        self.commands = []
        mock = patch.object(BUNDLE, 'tool_output', side_effect=self.tool_output)
        mock.start()
        self.addCleanup(mock.stop)

    def tool_output(self, command):
        self.commands.append(command)
        return self.outputs[Path(command[0]).name]

    def write_plist(self):
        self.plist.write_bytes(plistlib.dumps(self.info))

    def manifest(self):
        record = {'schemaVersion': 1, 'kind': 'proxystudio-rust-macos-local',
                  'status': 'built-and-verified', 'bundle': self.bundle.name,
                  'expected': self.expected, 'files': BUNDLE.bundle_inventory(self.bundle),
                  'inspection': BUNDLE.inspect_bundle(self.bundle, self.expected)}
        path = self.root / 'build-result.json'
        path.write_text(json.dumps(record))
        return path, record

    def test_complete_artifact_and_read_only_verification(self):
        path, record = self.manifest()
        before = BUNDLE.bundle_inventory(self.bundle)
        with patch.object(BUNDLE.subprocess, 'run') as run:
            result = BUNDLE.verify_manifest(path)
        self.assertTrue(result['verified'])
        self.assertEqual(result['files'], 3)
        self.assertEqual(result['linkedLibraries'], ['/usr/lib/libSystem.B.dylib'])
        self.assertEqual(record['inspection']['binarySHA256'], BUNDLE.sha256(self.binary))
        self.assertEqual(before, BUNDLE.bundle_inventory(self.bundle))
        self.assertEqual({Path(c[0]).name for c in self.commands}, {'plutil', 'lipo', 'otool'})
        run.assert_not_called()

    def test_every_metadata_field_is_checked(self):
        for field in ('CFBundleIdentifier', 'CFBundleExecutable', 'CFBundleShortVersionString',
                      'CFBundleVersion', 'LSMinimumSystemVersion'):
            with self.subTest(field=field):
                original = self.info[field]
                self.info[field] = 'different'
                self.write_plist()
                with self.assertRaisesRegex(ValueError, 'metadata mismatch'):
                    BUNDLE.inspect_bundle(self.bundle, self.expected)
                self.info[field] = original
        self.info = ['not-a-dictionary']
        self.write_plist()
        with self.assertRaisesRegex(ValueError, 'dictionary'):
            BUNDLE.inspect_bundle(self.bundle, self.expected)

    def test_plist_paths_cannot_escape_bundle(self):
        for field in ('CFBundleExecutable', 'CFBundleIconFile'):
            for name in ('../outside', '/tmp/outside', '..', '.', '', None, ['file']):
                with self.subTest(field=field, name=name):
                    info = dict(self.info, **{field: name})
                    self.plist.write_bytes(plistlib.dumps(info, fmt=plistlib.FMT_BINARY))
                    expected = dict(self.expected)
                    if field == 'CFBundleExecutable':
                        expected['executable'] = name
                    with self.assertRaisesRegex(ValueError, 'simple file names'):
                        BUNDLE.inspect_bundle(self.bundle, expected)

    def test_missing_or_unusable_executable(self):
        self.binary.chmod(0o644)
        with self.assertRaisesRegex(ValueError, 'not executable'):
            BUNDLE.inspect_bundle(self.bundle, self.expected)
        self.binary.unlink()
        with self.assertRaisesRegex(ValueError, 'missing'):
            BUNDLE.inspect_bundle(self.bundle, self.expected)

    def test_icon_header_length_and_presence(self):
        for data in (b'', b'png-data', b'icns', b'icns\0\0\0\x08', b'icns\0\0\0\x20data'):
            with self.subTest(data=data), self.assertRaisesRegex(ValueError, 'icon'):
                self.icon.write_bytes(data)
                BUNDLE.inspect_bundle(self.bundle, self.expected)
        self.icon.unlink()
        with self.assertRaisesRegex(ValueError, 'icon'):
            BUNDLE.inspect_bundle(self.bundle, self.expected)

    def test_architecture_must_be_exact(self):
        for arch in ('', 'x86_64', 'arm64 x86_64'):
            with self.subTest(arch=arch), self.assertRaisesRegex(ValueError, 'architecture'):
                self.outputs['lipo'] = arch
                BUNDLE.inspect_bundle(self.bundle, self.expected)

    def test_external_or_traversing_library_paths_are_rejected(self):
        for name in ('@rpath/dependency.dylib', '/opt/homebrew/lib/dependency.dylib',
                     '/usr/lib/../../tmp/dependency.dylib', '/System/Library/../../tmp/dependency.dylib',
                     '/usr/library/dependency.dylib', ''):
            self.outputs['otool'] = str(self.binary) + ':\n' + (f'\t{name} (compatibility version 1.0.0)\n' if name else '')
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'non-system library'):
                BUNDLE.inspect_bundle(self.bundle, self.expected)

    def test_modified_or_missing_file_fails_manifest(self):
        path, _ = self.manifest()
        self.binary.write_bytes(b'changed-but-executable')
        with self.assertRaisesRegex(ValueError, 'differ'):
            BUNDLE.verify_manifest(path)
        self.binary.unlink()
        with self.assertRaisesRegex(ValueError, 'missing'):
            BUNDLE.verify_manifest(path)

    def test_extra_resource_and_mode_change_fail_manifest(self):
        path, _ = self.manifest()
        extra = self.icon.parent / 'unexpected.txt'
        extra.write_text('extra')
        with self.assertRaisesRegex(ValueError, 'differ'):
            BUNDLE.verify_manifest(path)
        extra.unlink()
        original_mode = self.icon.stat().st_mode & 0o7777
        for mode in (0o600 if original_mode != 0o600 else 0o644, original_mode | 0o4000):
            with self.subTest(mode=oct(mode)), self.assertRaisesRegex(ValueError, 'differ'):
                self.icon.chmod(mode)
                BUNDLE.verify_manifest(path)

    def test_symlink_file_directory_and_root_are_rejected_before_native_tools(self):
        alias = self.icon.parent / 'alias'
        for target in (self.icon, self.icon.parent):
            alias.symlink_to(target)
            with self.assertRaisesRegex(ValueError, 'symlink'):
                BUNDLE.inspect_bundle(self.bundle, self.expected)
            alias.unlink()
        link = self.root / 'alias.app'
        link.symlink_to(self.bundle)
        with self.assertRaisesRegex(ValueError, 'symlink'):
            BUNDLE.inspect_bundle(link, self.expected)
        self.assertEqual(self.commands, [])

    def test_incomplete_malformed_or_unsupported_manifest(self):
        path, valid = self.manifest()
        invalid = [[], {}, {**valid, 'schemaVersion': True}, {**valid, 'schemaVersion': 2},
                   {**valid, 'kind': 'other'}, {**valid, 'status': 'building'},
                   {**valid, 'expected': None}, {**valid, 'files': []},
                   {**valid, 'inspection': {}}, {**valid, 'bundle': '../escape.app'},
                   {**valid, 'bundle': '/tmp/escape.app'}, {**valid, 'bundle': 'app'},
                   {**valid, 'bundle': None}]
        for key in valid['expected']:
            for value in (None, '', 1, True):
                changed = copy.deepcopy(valid)
                changed['expected'][key] = value
                invalid.append(changed)
        for record in invalid:
            with self.subTest(record=record), self.assertRaises(ValueError):
                path.write_text(json.dumps(record))
                BUNDLE.verify_manifest(path)
        path.write_text('not JSON')
        with self.assertRaises(ValueError):
            BUNDLE.verify_manifest(path)

    def test_failed_or_unselected_asset_tests_cannot_publish_success(self):
        frontend = self.root / 'desktop/frontend'
        (frontend / 'src-tauri').mkdir(parents=True)
        (frontend / 'node_modules/.bin').mkdir(parents=True)
        (frontend / 'node_modules/.bin/tauri').touch()
        config = {'version': '3.6.2', 'productName': 'Local app',
                  'identifier': self.expected['identifier'],
                  'bundle': {'icon': [str(self.icon)], 'macOS': {'minimumSystemVersion': '13.0'}}}
        (frontend / 'src-tauri/tauri.conf.json').write_text(json.dumps(config))
        (frontend / 'package.json').write_text(json.dumps({'version': '3.6.2'}))
        (frontend / 'src-tauri/Cargo.toml').write_text('[package]\nname = "proxystudio-readonly"\nversion = "3.6.2"\n')
        target = self.root / 'target'
        shutil.copytree(self.bundle, target / 'debug/bundle/macos' / self.bundle.name)
        outputs = [('test result: ok. 0 passed; 0 failed;\n', 0),
                   ('test result: ok. 11 passed; 0 failed;\n', 0),
                   ('test result: FAILED. 0 passed; 1 failed;\n', 1)]
        with patch.object(BUILD, '__file__', str(self.root / 'desktop/scripts/build-rust-macos.py')), \
                patch.object(BUILD.shutil, 'which', return_value='/tool'), \
                patch.object(BUILD, 'macos_icon', return_value=self.icon), \
                patch.object(BUILD.subprocess, 'check_output', return_value=json.dumps({'target_directory': str(target)})):
            for stdout, code in outputs:
                runs = [subprocess.CompletedProcess([], 0), subprocess.CompletedProcess([], code, stdout)]
                with self.subTest(stdout=stdout), patch.object(BUILD.subprocess, 'run', side_effect=runs), \
                        self.assertRaisesRegex(RuntimeError, 'retained evidence'):
                    BUILD.build()
        artifacts = list((self.root / 'desktop/build/bin/rust-macos').iterdir())
        self.assertEqual(len(artifacts), len(outputs))
        for root, (stdout, _) in zip(sorted(artifacts, key=lambda p: p.stat().st_mtime_ns), outputs):
            self.assertFalse((root / 'build-result.json').exists())
            self.assertIn(stdout, (root / 'build.log').read_text())


class CommandTests(unittest.TestCase):
    def test_bad_arguments_never_build_or_verify(self):
        with patch.object(BUILD, 'build') as build, patch.object(BUILD, 'verify_manifest') as verify:
            for args in (['--release'], ['--enable-write'], ['extra'], ['--verify'],
                         ['--ver', 'file'], ['--verify', 'file', '--enable-write']):
                with self.subTest(args=args), redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                    BUILD.main(args)
            build.assert_not_called()
            verify.assert_not_called()

    def test_unsupported_host_fails_before_build_or_verify(self):
        with patch.object(BUILD, 'build') as build, patch.object(BUILD, 'verify_manifest') as verify:
            for system, arch in (('linux', 'arm64'), ('win32', 'AMD64'), ('darwin', 'x86_64')):
                with self.subTest(system=system, arch=arch), patch.object(sys, 'platform', system), \
                        patch.object(BUILD.platform, 'machine', return_value=arch):
                    for args in ([], ['--verify', 'file']):
                        with self.assertRaisesRegex(ValueError, 'requires macOS arm64'):
                            BUILD.main(args)
            build.assert_not_called()
            verify.assert_not_called()

    def test_verify_only_never_builds(self):
        with patch.object(sys, 'platform', 'darwin'), \
                patch.object(BUILD.platform, 'machine', return_value='arm64'), \
                patch.object(BUILD, 'build') as build, \
                patch.object(BUILD, 'verify_manifest', return_value={'verified': True}) as verify, \
                patch('builtins.print'):
            BUILD.main(['--verify', 'manifest.json'])
            verify.assert_called_once_with(Path('manifest.json'))
            build.assert_not_called()


if __name__ == '__main__':
    unittest.main()
