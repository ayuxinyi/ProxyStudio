"""Acceptance-gate tests. These fixtures are not native Windows evidence."""

import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch


SCRIPT = Path(__file__).resolve().parents[1] / "check-rust-process-windows.py"
SPEC = importlib.util.spec_from_file_location("windows_acceptance", SCRIPT)
CHECK = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECK)


def response(value, status=0):
    return subprocess.CompletedProcess([], status, json.dumps(value), "")


def identity(**changes):
    return response({"identity": {"pid": 123, "birth": "18446744073709551615",
                                  "path": "C:\\程序 目录\\app.exe", **changes}})


class AcceptanceTests(unittest.TestCase):
    def test_exact_full_width_birth_and_unicode_path(self):
        original = identity()
        self.assertEqual(CHECK.compare_sample(original, original, original, 123, success=True),
                         json.loads(original.stdout))

    def test_invalid_wire_and_lossy_birth_are_rejected(self):
        invalid = [identity(pid=True), identity(pid=124), identity(birth=18446744073709551615),
                   identity(birth="18446744073709551616"), identity(birth="01"), identity(birth="0"),
                   identity(path=""), response({"identity": None}), response({"identity": {}, "error": {}}),
                   response([]), response({"error": {"code": True}}, 1),
                   response({"error": {"code": 0}}, 1), response({"error": {"code": None}}, 1),
                   response({"error": {"code": 0x100000000}}, 1), response({"error": {"code": 87}}, 0),
                   response({"identity": json.loads(identity().stdout)["identity"]}, 1)]
        for item in invalid:
            with self.subTest(value=item.stdout), self.assertRaises(ValueError):
                CHECK.projection(item, 123)
        for stage in ["unsupported", "", None]:
            with self.subTest(stage=stage), self.assertRaises(ValueError):
                CHECK.projection(response({"error": {"stage": stage, "code": 87}}, 1), 123, rust=True)

    def test_mismatch_or_changed_target_is_never_skipped(self):
        for port, after in [(identity(birth="2"), identity()), (identity(), identity(birth="2")),
                            (identity(path="c:\\程序 目录\\app.exe"), identity())]:
            with self.subTest(port=port.stdout, after=after.stdout), self.assertRaises(ValueError):
                CHECK.compare_sample(identity(), port, after, 123, success=True)

    def test_native_errors_match_codes_and_require_open_for_invalid_pids(self):
        original = response({"error": {"code": 87}}, 1)
        port = response({"error": {"stage": "open", "code": 87}}, 1)
        self.assertEqual(CHECK.compare_sample(original, port, original, 0, success=False), {"code": 87})
        for error in [{"stage": "open", "code": 5}, {"stage": "exited", "code": 87}]:
            with self.subTest(error=error), self.assertRaises(ValueError):
                CHECK.compare_sample(original, response({"error": error}, 1), original, 0, success=False)
        with self.assertRaises(ValueError):
            CHECK.compare_sample(original, port, original, 0, success=True)
        with self.assertRaises(ValueError):
            CHECK.compare_sample(identity(), identity(), identity(), 123, success=False)

    def test_bad_arguments_do_not_prepare_or_run(self):
        with patch.object(CHECK, "prepare") as prepare, patch.object(CHECK, "run_native") as run:
            for args in [["stop"], ["run", "123"], ["prepare", "extra"], ["--force"], ["identity", "123"]]:
                with self.subTest(args=args), self.assertRaises(ValueError):
                    CHECK.main(args)
            prepare.assert_not_called()
            run.assert_not_called()

    def test_default_only_prepares_and_cannot_run_native_checks(self):
        prepared = {"status": "prepared-only", "passed": False, "nativeWindowsRunVerified": False}
        with patch.object(CHECK.shutil, "which", return_value="go"), \
                patch.object(CHECK, "prepare", return_value=(Path("unused"), prepared)) as prepare, \
                patch.object(CHECK, "run_native") as run, patch("builtins.print"):
            CHECK.main([])
            prepare.assert_called_once_with("go")
            run.assert_not_called()

    def test_non_windows_run_fails_before_tool_or_file_access(self):
        with patch.object(sys, "platform", "darwin"), patch.object(CHECK, "prepare") as prepare, \
                patch.object(CHECK.shutil, "which") as which:
            with self.assertRaisesRegex(RuntimeError, "requires Windows"):
                CHECK.main(["run"])
            prepare.assert_not_called()
            which.assert_not_called()

    def test_windows_client_versions_are_bound_to_the_report(self):
        for major, build, product, accepted in [(10, 19045, 1, True), (10, 26100, 1, True),
                                                 (10, 26100, 3, False), (6, 9600, 1, False),
                                                 (10, 10000, 1, False)]:
            version = SimpleNamespace(major=major, minor=0, build=build, product_type=product)
            with self.subTest(version=version), patch.object(sys, "platform", "win32"), \
                    patch.object(sys, "getwindowsversion", return_value=version, create=True):
                if accepted:
                    self.assertEqual(CHECK.windows_host()["build"], build)
                else:
                    with self.assertRaisesRegex(RuntimeError, "client editions"):
                        CHECK.windows_host()

    def test_failed_native_command_cannot_publish_a_pass(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            prepared = {"passed": False, "nativeWindowsRunVerified": False, "inputsSHA256": {}}
            with patch.object(CHECK.shutil, "which", return_value="rustc"), \
                    patch.object(CHECK, "execute", return_value=response({}, status=2)):
                with self.assertRaisesRegex(RuntimeError, "rust-version failed"):
                    CHECK.run_native(root, prepared, {}, "go", "cargo")
            result = json.loads((root / "result.json").read_text())
            self.assertEqual(result["status"], "failed")
            self.assertFalse(result["passed"])
            self.assertFalse(result["nativeWindowsRunVerified"])
            self.assertFalse(result["nativeReadAttempted"])


if __name__ == "__main__":
    unittest.main()
