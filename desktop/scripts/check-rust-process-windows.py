"""Prepare, or explicitly run, the Windows-only read-only identity acceptance.

No arguments only prepare the Go reference. `run` requires native Windows x64.
The only real target is this Python process; 0 and UINT32_MAX test open failures.
"""

import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
from datetime import datetime, timezone


DESKTOP = Path(__file__).resolve().parents[1]
CRATE = DESKTOP / "rust/proxy-process"
TARGET = "x86_64-pc-windows-msvc"
REJECTIONS = [
    ["stop", "123"], ["kill", "123"], ["restart", "123"], ["identity"],
    ["identity", "-1"], ["identity", "4294967296"], ["identity", "1", "extra"],
]

EXTRACTOR = r'''package main
import("fmt";"go/ast";"go/parser";"go/token";"os")
func main(){
 data,err:=os.ReadFile(os.Args[len(os.Args)-1]);if err!=nil{panic(err)}
 fs:=token.NewFileSet();f,err:=parser.ParseFile(fs,"process_windows.go",data,0);if err!=nil{panic(err)}
 count:=0
 for _,d:=range f.Decls{
  var n ast.Node
  if fn,ok:=d.(*ast.FuncDecl);ok&&(fn.Name.Name=="processIdentity"||fn.Name.Name=="identityFromHandle"){n=fn}
  if gen,ok:=d.(*ast.GenDecl);ok{for _,s:=range gen.Specs{if typ,ok:=s.(*ast.TypeSpec);ok&&typ.Name.Name=="ProcessNode"{n=gen}}}
  if n!=nil{fmt.Println(string(data[fs.Position(n.Pos()).Offset:fs.Position(n.End()).Offset]));count++}
 }
 if count!=3{panic("expected the existing ProcessNode and exactly two identity functions")}
}
'''

REFERENCE = r'''package main
import("encoding/json";"errors";"fmt";"os";"path/filepath";"strconv";"strings";"syscall";"golang.org/x/sys/windows")
func main(){
 if len(os.Args)!=3||os.Args[1]!="identity"{os.Exit(2)}
 pid,err:=strconv.ParseUint(os.Args[2],10,32);if err!=nil{os.Exit(2)}
 node,err:=processIdentity(uint32(pid));var output any;status:=0
 if err==nil{output=map[string]any{"identity":map[string]any{"pid":node.PID,"birth":node.Birth,"path":node.Path}}}else{
  var code syscall.Errno;if !errors.As(err,&code){fmt.Fprintln(os.Stderr,err);os.Exit(2)}
  output=map[string]any{"error":map[string]any{"code":uint32(code)}};status=1
 }
 if err:=json.NewEncoder(os.Stdout).Encode(output);err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(2)}
 os.Exit(status)
}
'''


def write_json(path, value):
    write_text(path, json.dumps(value, ensure_ascii=False, indent=2) + "\n")


def write_text(path, value):
    path.write_text(value, encoding="utf-8", newline="\n")
    if os.name != "nt":
        path.chmod(0o600)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def inputs():
    paths = [DESKTOP / "internal/proxy/process_windows.go", DESKTOP / "go.mod", DESKTOP / "go.sum",
             CRATE / "Cargo.toml", CRATE / "Cargo.lock", Path(__file__).resolve()]
    paths.extend(sorted((CRATE / "src").rglob("*.rs")))
    return {str(path.relative_to(DESKTOP)): digest(path) for path in paths}


def execute(arguments, *, cwd=None, env=None):
    return subprocess.run([str(arg) for arg in arguments], cwd=cwd, env=env,
                          capture_output=True, text=True, encoding="utf-8", timeout=300)


def prepare(go):
    root = Path(tempfile.mkdtemp(prefix="proxystudio-windows-process-")).resolve()
    if os.name != "nt":
        root.chmod(0o700)
    source_hashes = inputs()
    extractor = root / "extract.go"
    write_text(extractor, EXTRACTOR)
    env = {key: value for key, value in os.environ.items() if key not in ("GOOS", "GOARCH", "GOFLAGS")}
    env.update(GOWORK="off", GO111MODULE="off", CGO_ENABLED="0")
    extracted = execute([go, "run", extractor, "--", DESKTOP / "internal/proxy/process_windows.go"], env=env)
    if extracted.returncode:
        raise RuntimeError("Go AST extraction failed: " + extracted.stderr)
    reference = root / "reference"
    reference.mkdir(mode=0o700)
    # Keep the actual Windows package selectors and all three declarations intact.
    write_text(reference / "reference_windows.go", REFERENCE + "\n" + extracted.stdout)
    module = (DESKTOP / "go.mod").read_text(encoding="utf-8")
    version = re.search(r"^go (\S+)$", module, re.MULTILINE).group(1)
    dependency = re.search(r"^\s*golang.org/x/sys (v\S+)$", module, re.MULTILINE).group(1)
    write_text(reference / "go.mod", f"module proxystudio-process-native-check\n\ngo {version}\n\nrequire golang.org/x/sys {dependency}\n")
    sums = [line for line in (DESKTOP / "go.sum").read_text(encoding="utf-8").splitlines()
            if line.startswith(f"golang.org/x/sys {dependency} ") or line.startswith(f"golang.org/x/sys {dependency}/go.mod ")]
    if len(sums) != 2 or inputs() != source_hashes:
        raise ValueError("Missing pinned Go checksums or source changed during preparation")
    write_text(reference / "go.sum", "\n".join(sums) + "\n")
    result = {"status": "prepared-only", "passed": False, "nativeWindowsRunVerified": False,
              "root": str(root), "inputsSHA256": source_hashes,
              "generatedSHA256": {str(path.relative_to(root)): digest(path)
                                  for path in [extractor, *sorted(reference.iterdir())]}}
    write_json(root / "prepared.json", result)
    return root, result


def windows_host():
    if sys.platform != "win32":
        raise RuntimeError("Native run requires Windows 10/11 x64; preparation is not native acceptance")
    version = sys.getwindowsversion()
    if version.major != 10 or version.build < 10240 or version.product_type != 1:
        raise RuntimeError("Native acceptance supports Windows 10/11 client editions only")
    return {"major": version.major, "minor": version.minor, "build": version.build,
            "productType": version.product_type}


def projection(completed, pid, *, rust=False):
    wire = json.loads(completed.stdout)
    if not isinstance(wire, dict):
        raise ValueError("Expected an identity/error object")
    if set(wire) == {"identity"} and completed.returncode == 0:
        item = wire["identity"]
        if (not isinstance(item, dict) or set(item) != {"pid", "birth", "path"}
                or type(item["pid"]) is not int or item["pid"] != pid
                or not isinstance(item["birth"], str) or not re.fullmatch(r"[1-9][0-9]*", item["birth"])
                or int(item["birth"]) > 0xFFFFFFFFFFFFFFFF
                or not isinstance(item["path"], str) or not item["path"]):
            raise ValueError("Invalid identity or lossy birth representation")
        return {"identity": item}
    if set(wire) == {"error"} and completed.returncode == 1:
        error = wire["error"]
        expected = {"stage", "code"} if rust else {"code"}
        if (not isinstance(error, dict) or set(error) != expected or type(error["code"]) is not int
                or not 0 < error["code"] <= 0xFFFFFFFF
                or rust and error["stage"] not in {"open", "creationTime", "exitCode", "exited", "imagePath"}):
            raise ValueError("Invalid native error or unsupported result")
        return {"code": error["code"]}
    raise ValueError("Unexpected identity envelope or exit status")


def compare_sample(before, port, after, pid, *, success):
    old, new, last = projection(before, pid), projection(port, pid, rust=True), projection(after, pid)
    if old != last or old != new or ("identity" in old) != success:
        raise ValueError("Go/Rust identity or error mismatch; no sample is skipped or retried")
    if not success and json.loads(port.stdout)["error"]["stage"] != "open":
        raise ValueError("Invalid PID must fail at OpenProcess")
    return old


def run_native(root, prepared, host, go, cargo):
    result = {**prepared, "status": "running", "host": host,
              "startedAt": datetime.now(timezone.utc).isoformat(), "samples": [], "commands": [],
              "nativeReadAttempted": False, "scope": "runner-process-and-two-invalid-pids"}

    def command(name, args, *, cwd=DESKTOP, env=None, checked=True):
        completed = execute(args, cwd=cwd, env=env)
        write_json(root / f"{name}.json", {"argv": list(map(str, args)), "returncode": completed.returncode,
                                          "stdout": completed.stdout, "stderr": completed.stderr})
        result["commands"].append({"name": name, "returncode": completed.returncode})
        if checked and completed.returncode:
            raise RuntimeError(f"{name} failed; inspect its private command log")
        return completed

    write_json(root / "result.json", result)
    try:
        rustc = shutil.which("rustc")
        if not rustc or f"host: {TARGET}" not in command("rust-version", [rustc, "-vV"]).stdout.splitlines():
            raise RuntimeError("An x64 Windows MSVC host Rust toolchain is required")
        command("go-version", [go, "version"])
        manifest = CRATE / "Cargo.toml"
        command("rust-fmt", [cargo, "fmt", "--manifest-path", manifest, "--check"])
        common = ["--locked", "--manifest-path", manifest, "--target", TARGET, "--target-dir", root / "rust-target"]
        command("rust-clippy", [cargo, "clippy", *common, "--all-targets", "--features", "test-support", "--", "-D", "warnings"])
        command("rust-tests", [cargo, "test", *common, "--all-targets", "--features", "test-support"])
        command("rust-build", [cargo, "build", *common, "--bin", "proxy-process-read"])
        cli = root / "proxy-process-read.exe"
        shutil.copyfile(root / "rust-target" / TARGET / "debug/proxy-process-read.exe", cli)
        reference = root / "go-reference.exe"
        env = {**os.environ, "GOWORK": "off", "GO111MODULE": "on", "GOFLAGS": "", "GOOS": "windows", "GOARCH": "amd64", "CGO_ENABLED": "0"}
        command("go-build", [go, "build", "-mod=readonly", "-o", reference, "."], cwd=root / "reference", env=env)
        result["binarySHA256"] = {path.name: digest(path) for path in (cli, reference)}
        default = command("default", [cli])
        if json.loads(default.stdout) != {"supported": True, "nativeReadAttempted": False, "usage": "identity <pid>", "readOnly": True}:
            raise ValueError("Default CLI must report Windows support without reading a process")
        for index, args in enumerate(REJECTIONS):
            rejected = command(f"reject-{index}", [cli, *args], checked=False)
            if rejected.returncode != 1 or rejected.stdout:
                raise ValueError("Mutation or invalid command was accepted")
        result["cliRejectionsPassed"] = len(REJECTIONS)
        # Keep the runner alive across Go-before / Rust / Go-after. Never query a
        # discovered third-party PID, discard a mismatch, or normalize its path.
        for index, pid in enumerate([os.getpid()] * 3 + [0, 0xFFFFFFFF]):
            result["nativeReadAttempted"] = True
            before = command(f"sample-{index}-before", [reference, "identity", pid], checked=False)
            port = command(f"sample-{index}-rust", [cli, "identity", pid], checked=False)
            after = command(f"sample-{index}-after", [reference, "identity", pid], checked=False)
            sample = compare_sample(before, port, after, pid, success=index < 3)
            result["samples"].append({"pid": pid, **sample})
        if inputs() != prepared["inputsSHA256"]:
            raise ValueError("Acceptance inputs changed during the run")
        for name, expected in prepared["generatedSHA256"].items():
            if digest(root / name) != expected:
                raise ValueError("Generated reference changed during the run")
        for name, expected in result["binarySHA256"].items():
            if digest(root / name) != expected:
                raise ValueError("Acceptance executable changed during the run")
        result.update(status="passed", passed=True, nativeWindowsRunVerified=True)
    except Exception as error:
        result.update(status="failed", failure=str(error))
        raise
    finally:
        result["finishedAt"] = datetime.now(timezone.utc).isoformat()
        write_json(root / "result.json", result)
    return result


def main(argv=None):
    args = sys.argv[1:] if argv is None else argv
    if args not in ([], ["prepare"], ["run"]):
        raise ValueError("Expected prepare (default) or run; no PID or mutation commands are accepted")
    host = windows_host() if args == ["run"] else None
    go = shutil.which("go")
    cargo = shutil.which("cargo") if host else None
    if not go or host and not cargo:
        raise RuntimeError("Go is required; native runs also require Cargo and Rust x64 MSVC")
    root, prepared = prepare(go)
    # Report the artifact location before any fallible native build or query.
    print(json.dumps({"root": str(root), "status": "prepared-only"}), flush=True)
    result = run_native(root, prepared, host, go, cargo) if host else prepared
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
