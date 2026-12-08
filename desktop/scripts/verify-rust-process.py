"""Compare the unchanged Go read chain against Rust using synthetic OS results.

This never loads a Windows API. Only pid/birth/path, numeric errors and call order
are compared; Go's host-specific name field is deliberately outside this unit.
"""

import hashlib
import json
import os
from pathlib import Path
import random
import shutil
import subprocess
import sys
import tempfile


def write(root, name, value):
    path = root / name
    path.write_text(value)
    path.chmod(0o600)
    return path


def execute(arguments, **kwargs):
    return subprocess.run(arguments, text=True, capture_output=True, timeout=120, **kwargs)


def main():
    if len(sys.argv) != 3:
        raise ValueError("Expected fixture checker and read-only CLI paths")
    checker, cli = map(str, (Path(arg).resolve(strict=True) for arg in sys.argv[1:]))
    go = shutil.which("go")
    if not go:
        raise ValueError("Go is required for the independent reference")
    source = Path(__file__).resolve().parents[1] / "internal/proxy/process_windows.go"
    root = Path(tempfile.mkdtemp(prefix="proxystudio-process-")).resolve()
    root.chmod(0o700)
    env = {**os.environ, "GOWORK": "off", "GO111MODULE": "off", "CGO_ENABLED": "0"}
    # Select declarations through Go's AST, not a hand-maintained second copy.
    # Only the windows package qualifier is removed to bind synthetic APIs.
    extractor = write(root, "extract.go", r'''package main
import("go/ast";"go/parser";"go/token";"os";"strings";"fmt")
func main(){
 p:=os.Args[len(os.Args)-1]; data,err:=os.ReadFile(p);if err!=nil{panic(err)}
 fs:=token.NewFileSet();f,err:=parser.ParseFile(fs,p,data,0);if err!=nil{panic(err)}
 count:=0
 for _,d:=range f.Decls{
  var n ast.Node
  if fn,ok:=d.(*ast.FuncDecl);ok&&(fn.Name.Name=="processIdentity"||fn.Name.Name=="identityFromHandle"){n=fn}
  if gen,ok:=d.(*ast.GenDecl);ok{for _,s:=range gen.Specs{if typ,ok:=s.(*ast.TypeSpec);ok&&typ.Name.Name=="ProcessNode"{n=gen}}}
  if n!=nil {fmt.Println(strings.ReplaceAll(string(data[fs.Position(n.Pos()).Offset:fs.Position(n.End()).Offset]),"windows.",""));count++}
 }
 if count!=3{panic("expected exactly the existing ProcessNode and two identity functions")}
}''')
    extracted = execute([go, "run", str(extractor), "--", str(source)], env=env)
    if extracted.returncode:
        raise RuntimeError(extracted.stderr)
    reference = r'''package main
import("bufio";"encoding/json";"fmt";"os";"path/filepath";"strconv";"strings";"unicode/utf16";"unsafe")
type input struct{PID uint32 `json:"pid"`;High uint32 `json:"high"`;Low uint32 `json:"low"`;ExitCode *uint32 `json:"exitCode"`;Path []uint16 `json:"path"`;Fail string `json:"fail"`;Error *uint32 `json:"error"`}
var fixture input
var calls []string
type Handle uintptr
type Filetime struct{LowDateTime,HighDateTime uint32}
type osError uint32
func(e osError)Error()string{return fmt.Sprint(uint32(e))}
const PROCESS_QUERY_LIMITED_INFORMATION=0x1000
const ERROR_NOT_FOUND osError=1168
func step(name string)error{calls=append(calls,name);if fixture.Fail==name{code:=uint32(5);if fixture.Error!=nil{code=*fixture.Error};return osError(code)};return nil}
func OpenProcess(access uint32,inherit bool,pid uint32)(Handle,error){
 if access!=0x1000||inherit||pid!=fixture.PID{panic("unexpected open arguments")}
 if err:=step("open");err!=nil{return 0,err};return 42,nil
}
func valid(h Handle){if h!=42{panic("read did not use the originally opened handle")}}
func CloseHandle(h Handle)error{valid(h);calls=append(calls,"close");return nil}
func GetProcessTimes(h Handle,c,e,k,u *Filetime)error{valid(h);if err:=step("times");err!=nil{return err};c.HighDateTime=fixture.High;c.LowDateTime=fixture.Low;return nil}
func GetExitCodeProcess(h Handle,code *uint32)error{valid(h);if err:=step("exitCode");err!=nil{return err};*code=259;if fixture.ExitCode!=nil{*code=*fixture.ExitCode};return nil}
func QueryFullProcessImageName(h Handle,flags uint32,buffer *uint16,size *uint32)error{
 valid(h);if flags!=0||*size!=32768{panic("unexpected path query arguments")}
 if err:=step("imagePath");err!=nil{return err}
 if len(fixture.Path)>int(*size){return osError(122)}
 // The original caller owns exactly *size writable uint16 elements.
 copy(unsafe.Slice(buffer,int(*size)),fixture.Path);*size=uint32(len(fixture.Path));return nil
}
func UTF16ToString(s []uint16)string{
 for i,v:=range s{if v==0{s=s[:i];break}};return string(utf16.Decode(s))
}
func main(){
 scanner:=bufio.NewScanner(os.Stdin);scanner.Buffer(make([]byte,4096),1<<20)
 for scanner.Scan(){fixture=input{};calls=[]string{};if err:=json.Unmarshal(scanner.Bytes(),&fixture);err!=nil{panic(err)}
  node,err:=processIdentity(fixture.PID);var identity any;var code any
  if err==nil{identity=map[string]any{"pid":node.PID,"birth":node.Birth,"path":node.Path}}else{code=uint32(err.(osError))}
  output,err:=json.Marshal(map[string]any{"identity":identity,"code":code,"calls":calls});if err!=nil{panic(err)};fmt.Println(string(output))
 };if err:=scanner.Err();err!=nil{panic(err)}
}
'''
    reference_path = write(root, "reference.go", reference + "\n" + extracted.stdout)
    encoded = "C:\\程序\\app.exe".encode("utf-16-le")
    paths = [[], [0], [65, 0, 66], [0xD800], [0xDC00], [0xD83D, 0xDE80],
             [0xD800, 0xD800, 0xDC00],
             [int.from_bytes(encoded[i:i+2], "little") for i in range(0, len(encoded), 2)]]
    cases = []
    for pid in [0, 1, 8, 234, 0xFFFFFFFF]:
        for high, low in [(0, 0), (0, 1), (1, 0), (0x80000000, 0), (0xFFFFFFFF, 0xFFFFFFFF)]:
            for path in paths:
                cases.append({"pid": pid, "high": high, "low": low, "path": path})
    for fail in ["open", "times", "exitCode", "imagePath"]:
        for code in [0, 5, 6, 87, 122, 1168, 0xFFFFFFFF]:
            cases.append({"pid": 123, "fail": fail, "error": code})
    for code in [0, 1, 2, 258, 260, 0xFFFFFFFF]:
        cases.append({"pid": 123, "exitCode": code})
    cases.append({"pid": 123, "path": [65] * 32768})
    randomizer = random.Random(20261206)
    for _ in range(600):
        cases.append({"pid": randomizer.getrandbits(32), "high": randomizer.getrandbits(32),
                      "low": randomizer.getrandbits(32), "path": [randomizer.randrange(65536) for _ in range(randomizer.randrange(40))],
                      "fail": randomizer.choice(["", "open", "times", "exitCode", "imagePath"]),
                      "error": randomizer.getrandbits(32), "exitCode": randomizer.choice([259, 0, 260, 0xFFFFFFFF])})
    payload = "".join(json.dumps(case) + "\n" for case in cases)
    write(root, "inputs.jsonl", payload)
    original = execute([go, "run", str(reference_path)], input=payload, env=env)
    port = execute([checker], input=payload)
    write(root, "go.jsonl", original.stdout)
    write(root, "rust.jsonl", port.stdout)
    write(root, "errors.json", json.dumps({"go": original.stderr, "rust": port.stderr}))
    if original.returncode or port.returncode:
        raise RuntimeError(f"reference/checker failed; inspect {root}/errors.json")
    old, new = [json.loads(line) for line in original.stdout.splitlines()], [json.loads(line) for line in port.stdout.splitlines()]
    if len(old) != len(cases) or len(new) != len(cases) or old != new:
        raise ValueError(f"identity projection or API call order differs; inspect {root}")
    ready = execute([cli], check=True)
    if json.loads(ready.stdout).get("nativeReadAttempted") is not False:
        raise ValueError("Default CLI must not query a process")
    rejected = 0
    for args in [["stop", "123"], ["kill", "123"], ["restart", "123"], ["identity"],
                 ["identity", "-1"], ["identity", "4294967296"], ["identity", "1", "extra"]]:
        invalid = execute([cli, *args])
        if invalid.returncode != 1 or invalid.stdout:
            raise ValueError("Unexpected native CLI command acceptance: " + repr(args))
        rejected += 1
    if os.name != "nt":
        unsupported = execute([cli, "identity", str(os.getpid())])
        if unsupported.returncode != 1 or json.loads(unsupported.stdout) != {"error": {"stage": "unsupported", "code": None}}:
            raise ValueError("Non-Windows identity call must fail explicitly")
    result = {"passed": True, "root": str(root), "evidence": "original-go-functions-with-synthetic-windows-api",
              "casesCompared": len(cases), "failingCases": sum(item["code"] is not None for item in old),
              "compared": ["pid", "birth", "path", "numeric-error", "api-order-and-close"],
              "nativeWindowsRunVerified": False, "cliRejectionsPassed": rejected,
              "goSourceSHA256": hashlib.sha256(source.read_bytes()).hexdigest()}
    write(root, "result.json", json.dumps(result, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
