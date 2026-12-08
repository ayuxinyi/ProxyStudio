# Rust Windows 进程身份：只读基础层

## 第十阶段范围

2026-12-06 在 `dev_safety_rust` 新增独立的 `desktop/rust/proxy-process`。
本阶段迁移现有 `processIdentity`／`identityFromHandle` 的身份采集边界，返回
`pid`、`birth`、`path` 三个字段；不接入 Go/Wails 或 Tauri，也不替换现有
Windows 进程功能。Go/Wails 继续为默认入口。

这是既定 Windows 进程／Job Object 迁移的第一小步。原有 `ProcessNode` 的
名称、父 PID、标题、深度、进程树排序、身份比较、计划令牌、二次确认、关闭、
重启及 Job Object 保持 Go 实现；本阶段没有修改这些代码。

macOS 的真实授权弹窗取消／拒绝继续作为待人工验收项，不为推进 Windows
基础层而重复请求授权、清除共享凭据或改变真实代理。

## 接口与原生边界

`identity(pid)` 只执行如下链路：

1. OpenProcess 请求 `PROCESS_QUERY_LIMITED_INFORMATION`，关闭句柄继承。
2. 在同一已打开的进程句柄上读取创建时间与退出状态。
3. 沿用 Go 的退出状态 259 判据；不满足时返回错误，不读取路径。
4. 以 flags=0、32768 个 UTF-16 单元的缓冲区读取 Win32 图像路径。
5. 成功或失败返回时，由 RAII 调用一次 CloseHandle。没有终止、启动、注入、
   作业管理、注册表、代理或环境配置写入 API。

`birth` 保留 `(high << 32) | low` 的无符号十进制字符串，不转换为 Unix 时间
或 JavaScript 数值。路径按原 `UTF16ToString` 规则在首个 NUL 截断，替换孤立
surrogate，不做路径规范化或大小写折叠。

所有 unsafe 限于 `windows.rs` 中带 SAFETY 注释的 Win32 调用与资源释放；
读取编排和模拟适配器禁止 unsafe。原生错误保留发生阶段与数值错误码，但不
复刻 Go 的本地化错误文本。此内部错误类型尚未作为前端契约；后续服务对接前
仍须确定消息映射与真实 Windows 差分。

只读身份是某一时刻的采集结果，**不是关闭进程的批准令牌**。进程可能在返回后
退出；后续修改性操作仍须在同一目标句柄上重新核对获批身份，不能仅凭 PID
或本次采集结果执行操作。本阶段没有迁移原有 `sameProcess` 或 PID 复用保护。

## 复验入口

需要 Rust 1.97+、Go 1.26+、Python 3，以及 Windows x64 标准库目标：

```sh
rustup target add x86_64-pc-windows-msvc
./desktop/scripts/check-rust-process.sh
```

脚本不接受参数。它检查格式、默认／test-support 两种构建的主机 Clippy、
主机测试、Windows x64 全部 target 的 Clippy／类型检查，再运行模拟边界的
Go/Rust 对照与 CLI 拒绝检查。本轮在 macOS 上执行，没有连接 Windows 主机
或读取其真实进程。

独立 CLI `proxy-process-read` 默认只显示支持状态与用法，不读取进程。只有
显式 `identity <pid>` 才读取身份；没有 stop、kill、restart 命令。非 Windows
主机显式返回 unsupported，不能把模拟结果当作原生身份。

`proxy-process-check` 只在 `test-support` 下构建，从 stdin 读取 JSONL 模拟
API 结果；正常构建没有该模拟入口。开发包未加入生产服务或 Tauri 依赖树。

## 本轮证据

- macOS 主机 5 项测试通过，覆盖不支持平台、错误时关闭／停止后续查询、退出
  进程拒绝、完整 u64 创建时间、UTF-16／NUL 及 JSON 字符串表示。
- 主机默认与 test-support 构建的格式、全部 target Clippy（警告视为错误）
  及构建通过。
- `x86_64-pc-windows-msvc` 全部 target 的 Clippy／类型检查通过，包含两个
  Windows 原生测试的编译期检查。**未链接 Windows 可执行文件，未运行原生测试。**
- 835 组模拟 API 对照全部一致，其中 608 组为失败结果；比较 pid／birth／path、
  数值错误、API 调用顺序及 CloseHandle 调用记录。另有 7 项 CLI 拒绝检查通过，
  默认无读取与 macOS unsupported 行为通过。

对照程序每次用 Go AST 从现有 `process_windows.go` 提取 `ProcessNode`、
`identityFromHandle` 和 `processIdentity`。只将 Windows 包选择器接到本地
模拟 API，保留原函数控制流、缓冲区和 defer 关闭路径；不手写第二份参考算法。
路径查询模拟会填写原缓冲区和长度。名称字段涉及主机 filepath 行为，因此
明确排除在本单元的比较之外，没有将它误称为 Windows 路径语义校准。

输入包括固定边界和固定种子的 600 组生成场景，覆盖创建时间高低位、中文、
surrogate 对、孤立 surrogate、NUL、32768 单元模拟路径、各读取阶段失败、
退出状态和数值错误。未放宽结果比较、丢弃输入或将错误误判为成功。

最终私有证据目录：

```text
/private/var/folders/vz/qx4r0j_d78l9g2wfzgwbspmm0000gn/T/proxystudio-process-p2ehh_8h/
```

包含 `inputs.jsonl`、`reference.go`、Go AST 提取器、`go.jsonl`、`rust.jsonl`、
`errors.json` 和 `result.json`；目录为 0700，文件为 0600。参考源 SHA-256：

```text
abe1c2678c00f55bde1d8ec3b91cd2155d09829d1a8ee44755a35c8340669c1d
```

`rust-anything analyze` 将原 proxy 包列为 caution，含原生指针、回调、并发和
共享状态；没有对整个包强制生成纯函数桥接。本轮属于 IO 适配准备与模拟差分，
**不宣称 rust-anything record/diff/gate 已通过，也不是 Windows 原生验收**。

## 后续顺序

先在 Windows 10／11 执行原生读取测试，并与现有 Go 原生结果核对，再迁移
已获批身份的比较与持有句柄的验证、进程树和计划令牌，之后处理 Job Object。
最低可运行的 Windows 检查如下；本轮尚未执行：

```powershell
cargo test --locked --manifest-path desktop/rust/proxy-process/Cargo.toml --all-targets --features test-support
cargo run --locked --manifest-path desktop/rust/proxy-process/Cargo.toml --bin proxy-process-read -- identity $PID
```

原生生命周期、PID 复用、访问拒绝、Job Object、真实关闭／重启和完整桌面
验收仍待后续阶段；本轮不因主机测试或目标类型检查而启用 Rust 进程操作、
切换默认实现、提交、推送或发布。

## 第十一阶段：Windows 原生只读验收准备

2026-12-06 补齐
[`check-rust-process-windows.py`](../desktop/scripts/check-rust-process-windows.py)
及其验收门槛测试。当前机器为 macOS，已连接环境列表为空，**本阶段只完成
原生验收工具准备，没有 Windows 原生运行结果**。没有跳过原生门槛而继续
迁移身份比较、操作审批或 Job Object，也没有修改第十阶段的 Rust 生产代码。

### 默认准备与显式执行

在仓库根目录运行；需要 Python 3.10+、Go 1.26+。默认和 `prepare` 等价：

```sh
python3 desktop/scripts/check-rust-process-windows.py prepare
```

它仅创建用户临时目录、运行 Go AST 提取器，原样提取当前 `ProcessNode`、
`identityFromHandle`、`processIdentity`，保留 `windows.` 选择器；从现有
`desktop/go.mod`／`go.sum` 复制 Go 版本及 `x/sys` 的固定版本和校验和。
此模式不构建 Rust、不调用 Windows 进程身份 API，不修改原参考文件。
输出 `prepared.json`，固定为 `passed=false`、`nativeWindowsRunVerified=false`。
准备目录不作为原生通过证据，也不由后续 `run` 复用。

在 **Windows 10／11 x64 客户端系统**上，先使 Go、Python、Rust x64 MSVC
工具链、rustfmt、Clippy 与 MSVC 构建工具在 PATH／环境中可用，再执行：

```powershell
py -3 desktop/scripts/check-rust-process-windows.py run
```

`run` 会重新准备独立目录；不接受自选 PID、额外路径、force 或进程修改命令。
非 Windows 会在工具查找和目录创建之前失败；其他 Windows 版本／Server
以及非 x64 MSVC Rust 主机工具链不作为本入口的原生验收环境。

### 执行时的通过条件

1. Rust 格式、Windows 全部 target 的 test-support Clippy／测试、默认功能的
   只读 CLI 构建成功。Go 参考只构建提取到的三个声明与只读 JSON 包装，不导入
   现有整个进程控制包；依赖采用 `-mod=readonly`。
2. CLI 默认必须报告 Windows 支持、只读及未读取；七个进程修改／非法参数输入
   必须被拒绝。
3. 仅针对持续存活的 Python 验收进程自身执行三组 **Go → Rust → Go** 对照，
   逐项比较 pid、完整 u64 十进制字符串 birth、未经规范化的路径。Go 前后变化、
   Rust 差异、数值 birth、无效结构或错误退出码均失败，不丢弃或重试样本。
4. PID 0 与 UINT32_MAX 各执行一组同样的对照；必须全部失败，数值错误码一致，
   Rust 必须在 open 阶段失败。三个自身样本必须成功，不能用“双方都失败”过关。
5. 源码、锁文件、生成参考和两个验收二进制的 SHA-256 在结束时必须保持一致。
   只有全部满足，`result.json` 才可标记 `passed=true` 与
   `nativeWindowsRunVerified=true`；中途错误或超时保持未通过并记录失败。

验收不枚举第三方进程、不调用应用终止／重启／Job Object API，不写代理、
Git/npm 配置、注册表或环境配置。构建和启动验收工具自身会产生临时文件、
缓存与子进程；超时回收仅限 Python 启动的验收子进程。

### 证据与本轮本地验证

工具会先输出本次私有临时目录的位置，保存逐条命令的退出码、stdout／stderr、
版本、系统 build、源码与二进制哈希、样本和最终结果。原始日志可能包含本机
可执行路径，应保留在本地，不自动上传。macOS 准备文件为 0600、目录为 0700；
Windows 沿用用户临时目录继承的 ACL，其实际权限尚未在 Windows 核验。

本轮在 macOS 上验证：

- 9 项 Python 验收门槛测试通过，涵盖精度、Unicode、结构／退出码、大小写差异、
  前后身份变化、失败样本、参数、平台与失败结果不得发布通过标记。
- 准备入口与生成参考的 Windows amd64 Go 交叉构建通过，原有 Go 声明原样保留。
- 4 项实际 CLI 拒绝检查通过，包括 macOS 显式 `run` 和多余／修改参数。
- 没有执行 Windows 可执行文件或原生测试，没有 Rust 原生 Go/Rust 对照结果。

本地主机门槛测试入口：

```sh
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s desktop/scripts/tests -p 'test_rust_process_windows.py' -v
```

本轮准备证据目录：

```text
/private/var/folders/vz/qx4r0j_d78l9g2wfzgwbspmm0000gn/T/proxystudio-windows-process-iqysz43_/
```

该目录的 `prepared.json` 明确保持未通过。后续需要在实际 Windows 10／11
环境重新执行 `run` 并检查新生成的 `result.json`。即使这些最小只读样本通过，
也不证明访问拒绝、退出竞争、PID 复用、句柄泄漏、全部 Unicode／长路径、
审批或 Job Object 已验收；两套 Windows 版本也需要分别保留实测结果。
