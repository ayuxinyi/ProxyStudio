"""Standalone development acceptance; no preference write or credential handling."""

import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import shlex
import shutil
import stat
import subprocess
import sys
import tempfile


def save(root, name, value):
    descriptor = os.open(root / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, "w") as stream:
        json.dump(value, stream, ensure_ascii=False, indent=2)
        stream.write("\n")


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def audit(binary):
    subprocess.run(["/usr/bin/codesign", "--verify", "--strict", str(binary)], check=True, capture_output=True)
    imports = subprocess.check_output(["/usr/bin/nm", "-u", str(binary)], text=True)
    calls = set(re.findall(r"\b_((?:SC|Authorization)\w+)\b", imports))
    allowed = {"SCError", "SCErrorString", "SCNetworkProtocolGetConfiguration", "SCNetworkProtocolGetEnabled",
               "SCNetworkServiceCopyProtocol", "SCNetworkServiceGetServiceID", "SCNetworkSetCopyCurrent",
               "SCNetworkSetCopyServices", "AuthorizationCreate", "AuthorizationCopyRights", "AuthorizationFree"}
    if calls - allowed:
        raise ValueError("Unexpected framework imports: " + ", ".join(sorted(calls - allowed)))
    return sorted(calls)


def prepare(source):
    root = Path(tempfile.mkdtemp(prefix="proxystudio-authprompt-")).resolve()
    root.chmod(0o700)
    binary, runner = root / "native-authorization-prompt", root / "runner.py"
    shutil.copy2(source, binary)
    binary.chmod(0o700)
    shutil.copyfile(Path(__file__).resolve(), runner)
    runner.chmod(0o600)
    calls = audit(binary)
    ready = subprocess.run([str(binary)], capture_output=True, text=True, check=True, timeout=5)
    ready = json.loads(ready.stdout)
    if ready.get("authorizationAttempted") is not False or ready.get("systemWriteCalls") != 0:
        raise ValueError("Default mode must not request authorization")
    rejections = []
    for arguments in [["--enable-write"], ["--interactive"], ["run"], ["restore"],
                      ["request", "extra"], ["--request"], ["check"]]:
        result = subprocess.run([str(binary), *arguments], capture_output=True, text=True, timeout=5)
        passed = result.returncode == 1 and not result.stdout and "仅接受显式 request" in result.stderr
        rejections.append({"arguments": arguments, "passed": passed})
    if not all(item["passed"] for item in rejections):
        raise ValueError("Invalid arguments were not rejected")
    save(root, "guard-checks.json", {"default": ready, "rejections": rejections, "frameworkImports": calls})
    launcher = root / "native-authorization"
    launcher.write_text("#!/bin/sh\nif [ \"$#\" -eq 0 ]; then set -- check; fi\naction=$1\nshift\nexec " +
                        shlex.join(["/usr/bin/python3", str(runner)]) + ' "$action" ' + shlex.quote(str(root)) + ' "$@"\n')
    launcher.chmod(0o700)
    manifest = {"version": 1, "root": str(root), "launcher": str(launcher), "status": "prepared-only",
                "authorizationAttempted": False, "systemWriteCalls": 0,
                "binarySHA256": digest(binary), "runnerSHA256": digest(runner),
                "argumentRejectionsPassed": len(rejections)}
    save(root, "manifest.json", manifest)
    return manifest


def verify(root):
    if root.is_symlink() or stat.S_IMODE(root.stat().st_mode) != 0o700:
        raise ValueError("Expected a private regular acceptance directory")
    for name, mode in [("manifest.json", 0o600), ("runner.py", 0o600), ("native-authorization-prompt", 0o700)]:
        path = root / name
        if path.is_symlink() or not path.is_file() or stat.S_IMODE(path.stat().st_mode) != mode:
            raise ValueError("Unexpected frozen artifact: " + name)
    manifest = json.loads((root / "manifest.json").read_text())
    if manifest.get("version") != 1 or manifest.get("root") != str(root.resolve()):
        raise ValueError("Invalid acceptance manifest")
    if digest(root / "runner.py") != manifest.get("runnerSHA256") or digest(root / "native-authorization-prompt") != manifest.get("binarySHA256"):
        raise ValueError("Frozen artifact hash changed")
    audit(root / "native-authorization-prompt")
    return manifest


def fingerprint(path):
    if not os.path.lexists(path):
        return {"exists": False}
    metadata = path.lstat()
    result = {"exists": True, "mode": metadata.st_mode, "mtimeNs": metadata.st_mtime_ns, "inode": metadata.st_ino}
    if path.is_symlink():
        result.update(link=os.readlink(path), target=fingerprint(path.resolve(strict=True)))
    elif path.is_file():
        result["sha256"] = digest(path)
    else:
        raise ValueError("Unexpected config path type: " + str(path))
    return result


def snapshot():
    with open("/Library/Preferences/SystemConfiguration/preferences.plist", "rb") as stream:
        services = plistlib.load(stream)["NetworkServices"]
    proxies = {key: {"present": "Proxies" in value, "value": value.get("Proxies", {})} for key, value in services.items()}
    policy = subprocess.run(["/usr/bin/security", "authorizationdb", "read", "system.preferences.network"],
                            capture_output=True, check=True, timeout=10)
    home = Path.home()
    paths = {home / ".gitconfig", home / ".npmrc", Path(os.environ.get("XDG_CONFIG_HOME") or home / ".config") / "git/config"}
    for name in ["GIT_CONFIG_GLOBAL", "NPM_CONFIG_USERCONFIG", "npm_config_userconfig"]:
        if os.environ.get(name):
            paths.add(Path(os.environ[name]).expanduser().absolute())
    return {"proxiesPlist": plistlib.dumps(proxies).decode(), "storedServiceCount": len(services),
            "networkRightPlist": plistlib.dumps(plistlib.loads(policy.stdout)).decode(),
            "toolConfigs": {str(path): fingerprint(path) for path in sorted(paths)}}


def request(root, manifest):
    if (root / "request-started.json").exists():
        raise ValueError("This acceptance request was already started; do not repeat it")
    before = snapshot()
    save(root, "before.json", before)
    save(root, "request-started.json", {"binarySHA256": manifest["binarySHA256"], "requestFlags": 3})
    print("仅请求系统授权，所有偏好写入均被拦截；如出现系统窗口，请手动选择取消，无需输入密码。", file=sys.stderr, flush=True)
    try:
        process = subprocess.run([str(root / "native-authorization-prompt"), "request"],
                                 capture_output=True, text=True, timeout=120)
        process = {"exitCode": process.returncode, "stdout": process.stdout, "stderr": process.stderr}
    except subprocess.TimeoutExpired:
        process = {"exitCode": 124, "stdout": "", "stderr": "Authorization timed out; cancellation not verified"}
    save(root, "process.json", process)
    after, read_error = None, None
    try:
        after = snapshot()
        save(root, "after.json", after)
    except Exception as error:
        read_error = str(error)
    native = None
    if process["exitCode"] == 0:
        try:
            native = json.loads(process["stdout"])
        except ValueError:
            pass
    result = {"passed": process["exitCode"] == 0 and before == after and bool(native and native.get("boundaryCheckPassed")),
              "root": str(root), "binarySHA256": manifest["binarySHA256"], "nativeResult": native,
              "systemProxyRecordsUnchanged": after is not None and before["proxiesPlist"] == after["proxiesPlist"],
              "networkRightPolicyUnchanged": after is not None and before["networkRightPlist"] == after["networkRightPlist"],
              "toolConfigsUnchanged": after is not None and before["toolConfigs"] == after["toolConfigs"],
              "storedServicesCompared": before["storedServiceCount"], "toolConfigPathsCompared": len(before["toolConfigs"]),
              "readError": read_error}
    save(root, "result.json", result)
    return result


def main():
    if len(sys.argv) != 3 or sys.argv[1] not in {"prepare", "check", "request"}:
        raise ValueError("Expected prepare <binary>, check <root>, or explicit request <root>")
    action, path = sys.argv[1], Path(sys.argv[2]).absolute()
    if action == "prepare":
        result = prepare(path)
    else:
        manifest = verify(path)
        result = request(path, manifest) if action == "request" else {
            **manifest, "requestAlreadyStarted": (path / "request-started.json").exists(),
            "resultAvailable": (path / "result.json").exists()}
    print(json.dumps(result, ensure_ascii=False, indent=2))
    if result.get("passed") is False:
        return 1
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
