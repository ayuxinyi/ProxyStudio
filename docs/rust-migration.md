# Rust 渐进迁移

## 当前边界

截至 2026-12-06，已完成三个配置问题的修复、首阶段的代理地址校验、第二阶段的
终端命令生成与快照纯策略，以及第三阶段的 macOS Git/npm 只读适配。
工作保留在本地 `dev_safety_rust` 分支。

应用默认仍运行 Go/Wails；Vue 3/Vite 界面、数据目录、快照格式和构建入口不变。
本阶段的 Rust 是可调用、可验证的核心库，不是已经切换后端的 Tauri 应用。
没有移除 Go 实现、自动启用 Rust、修改真实系统代理或发布构建。

## 先行修复

### 撤销只恢复本次操作的范围

- Go 的新备份在 Windows/macOS 上均只包含本次修改的配置范围。
- PowerShell 旧入口也采用相同约束，Git-only 撤销不再恢复 npm、WinINET 等未修改范围。
- 保持 Go v3/v4、PowerShell v2 的读取兼容性。已有完整快照仍按其明确保存的范围恢复，无法从旧文件可靠推断原操作只修改了哪些范围。
- 恢复前生成的备份同样限于恢复涉及的范围。

### macOS CLI 写入事务

`MacCLIStore` 在同目录创建独占的 `<config>.lock`，持锁读取原文件和比较旧值，
所有 Git/npm CLI 操作都针对私有暂存文件执行。完成暂存回读校验和文件同步后，
再次检查原文件的内容、身份与权限，再以一次原子替换提交全部字段。
CLI 失败、旧值不一致或检测到文件改变时，保留原文件并清理本次的暂存文件及锁。
既有锁不会被覆盖或删除；已有配置文件的权限和未修改字段得到保留。
npm 删除最后一项设置时可能删除暂存文件，该正常结果按空配置提交，并有删除后恢复的回归测试。

Git 遵循同名 `.lock`，所以外部正常 Git 配置写入在比较与提交期间被阻止。
**npm 自身不遵循该锁**：最后的整文件检查可以发现暂存期间的外部变化，但检查与
重命名之间仍不能与任意无锁写入构成文件系统 compare-and-swap。
同时执行 `npm config` 或由其他编辑器写 `.npmrc` 仍有竞争边界；本阶段没有声称消除
所有不配合锁协议的并发写入。修改 npm 配置时应避免这些并发操作。

### 旧入口保留绕过规则

- 切换 WinINET 代理不再写固定的 `ProxyOverride`。
- 用户与当前进程的 `NO_PROXY` 分别保留，只有启用时确实缺失才写默认值；关闭时不删除。
- 应用启动信息由 `New-ManagedAppStartInfo` 构建，子进程保留继承的 `NO_PROXY`，包括明确的空值。

## 共享纯 Rust 核心

`desktop/rust/proxy-core` 是后续桌面后端可直接依赖的业务库，只使用 Rust 标准库，
以 `#![forbid(unsafe_code)]` 禁止 unsafe，不读写环境、文件、子进程或网络。
三个临时桥接单元都依赖该库，避免复制地址校验规则，也避免让生成的 FFI 库相互依赖。

| 文件 | 职责 |
| --- | --- |
| `desktop/internal/endpoint/validation.go` | 从原服务原样抽离的 Go 参考实现 |
| `desktop/internal/terminal/command.go` | 终端命令生成的 Go 参考实现 |
| `desktop/internal/snapshotpolicy/validation.go` | 快照兼容性和字段结构的 Go 参考实现 |
| `desktop/internal/proxy/` | 保留应用公开接口和平台适配，委托 Go 参考模块 |
| `desktop/rust/proxy-core/src/endpoint.rs` | 共享的 Rust 地址校验逻辑 |
| `desktop/rust/proxy-core/src/terminal.rs` | POSIX/PowerShell 命令生成，复用地址校验 |
| `desktop/rust/proxy-core/src/snapshot.rs` | 快照版本／平台兼容性和字段结构纯策略 |
| `desktop/rust/{endpoint-core,terminal-bridge,snapshot-bridge}/src/port.rs` | 委托共享核心的临时迁移入口 |
| 各桥接目录的 `src/lib.rs`、`src/wire.rs`、`go/` | 工具生成的临时 FFI 和独立 shadow 模块 |
| 各桥接目录的 `inputs.jsonl`、`cases.jsonl` | 结构化输入与工具录制的参考行为 |
| `desktop/scripts/check-rust-{endpoint,terminal,snapshot}.sh` | 各单元的构建、gate、模式和基准验证入口 |
| `desktop/scripts/check-rust-core.sh` | 顺序运行四个纯单元的复验入口 |

桥接的终态记录为 `scaffold`：后续 Tauri 直接调用 Rust 核心时移除临时 Go/FFI 桥接。
此桥接不是长期公开 API，也没有被导入应用默认路径。

### 首阶段：地址校验

兼容约束包括：可选空地址、IPv4/IPv6、DNS 字节长度、端口边界、验证顺序和中文错误消息。
Go 原先接受的 `[localhost]:+80`、前导零端口等语法在本阶段继续接受，避免将收紧校验
混入语言迁移。核心入口使用 UTF-8 字符串，与前端可传递的字符串一致。

### 第二阶段：终端命令生成

Go 原有的 `proxy.TerminalCommand(shell, settings)` 接口保持不变，内部委托独立纯模块。
Rust 实现保持 HTTP、可选 SOCKS、终端类型的校验顺序、中文错误消息和生成文本完全一致。
POSIX 同时设置大小写代理变量，并分别保留已有 `NO_PROXY`／`no_proxy`，包括显式空值；
PowerShell 只在 `NO_PROXY` 缺失时补默认值。生成器自身不读取或修改进程环境。

### 第二阶段：快照纯策略

本阶段只迁移两个纯函数：版本／平台兼容性判断，以及未知字段、空的已存在值、非 Git
多值字段的错误判断。保留 Windows v3 无平台字段时的历史推断、macOS v4 可读 system
范围的网络服务标识要求，以及原有错误顺序和文字。

范围是否合法、重复范围、字段白名单查找、文件路径、网络服务是否存在、原生 system
载荷校验、JSON 解析和快照持久化仍由 Go 适配器负责。字段校验的 `allowed` 和
`item_count` 必须由后端白名单和实际值数组推导，不能直接信任 IPC 客户端传入的值。
这不是完整快照序列化或系统恢复的 Rust 迁移。

### 第三阶段：macOS Git/npm 只读适配

本阶段交付可被 Rust 后端直接调用的 `proxy-tools::ReadOnlyTools`，提供 Git/npm 的
用户配置路径定位和读取；尚未接入界面或切换应用后端。以现有 `MacCLIStore` 为参考，
Windows 的读取、注册表、进程控制和原生验收仍留在后续阶段。

| 文件 | 职责 |
| --- | --- |
| `desktop/internal/toolconfig/parse.go` | 从 macOS 读取适配器抽离的 Go 解析参考；原公开接口不变 |
| `desktop/rust/proxy-config/src/lib.rs` | 纯 Git/npm 输出解码，使用 serde，禁止 unsafe，无 IO |
| `desktop/rust/toolconfig-bridge/` | 解析器的临时 `scaffold` 桥接与精确录制 |
| `desktop/rust/proxy-tools/src/paths.rs` | 工具发现、HOME/XDG/环境覆盖、配置路径和符号链接解析 |
| `desktop/rust/proxy-tools/src/process.rs` | 直接调用、异步管道、超时／取消和错误脱敏 |
| `desktop/rust/proxy-tools/src/lib.rs` | 只读 Git/npm 适配接口，无写入、删除或恢复接口 |
| `desktop/rust/proxy-tools/src/bin/calibrate.rs` | 独立校准入口，未接入应用，也不是前端 IPC 服务 |
| `desktop/internal/proxy/readonly_rust_darwin_test.go` | Go/Rust 真实工具与配置树不变性验证 |
| `desktop/scripts/check-rust-toolconfig.sh`、`check-rust-readonly.sh` | 纯解析校准和 macOS 只读适配验收入口 |

Git 继续使用选定用户配置文件、`--no-includes` 和 NUL 分隔的多值输出，保留空值、换行、
顺序及缺失状态。npm 继续由标准 npm CLI 定位用户配置，由该安装自带的 INI 模块解析
原始值，保留 `${...}` 原文，不受代理环境变量覆盖。**此阶段仍依赖 Git、Node/npm**，
没有自写一个行为不同的 Rust INI 解析器。

`proxy-config` 与 std-only 的 `proxy-core` 分开，避免把 JSON 依赖和 IO 混入原纯核心。
解析保持 Go 的 nil slice → `null`、重复字段的类型校验、孤立 UTF-16 surrogate 替换，
以及配置中非法 UTF-8 的逐字节替换行为。

进程直接执行固定工具和参数，不经过 shell。默认每条命令八秒超时；进程退出后最多
等待一秒排空管道，防止后代持有管道而无限等待。超时终止并回收直接子进程，取消读取
同样终止直接子进程。错误不返回 stdout/stderr，避免泄露凭据；成功的原始值仍可能含
凭据，不应写入日志。后代进程树的完整控制仍属于后续原生适配，不在此阶段声称完成。

路径 override 只能由后端选择；未来不能直接接受前端传入的任意文件路径。
测试用独立 HOME/XDG 和 npm 缓存／日志目录，监测配置文件内容、权限、链接和目录项。
npm 读取失败时也可能产生诊断日志，因此只读配置不等于第三方工具完全没有临时文件 IO。

## 验证证据

- Rust 迁移工具：`rust-anything 5.1.1`。
- 地址校验：825/825 精确录制对照；158 个通过、667 个拒绝，覆盖全部五类校验错误。
  独立桥接另有 614 个结构化输入和 2,000 个固定种子的生成输入。
- 终端命令：422/422 精确录制对照；90 个成功命令、332 个错误结果。
  独立桥接另有 172 个结构化输入和 1,200 个固定种子的生成输入。
- 快照纯策略：1,770/1,770 精确录制对照，其中兼容性函数 1,379 条、字段结构函数 391 条，
  共含 313 个字段错误结果。独立桥接另有 1,288 次结构化调用和 2,400 次固定种子的生成调用。
- 首、二阶段的三个桥接单元均通过 gate，检查格式、Clippy、Rust 测试、锁文件、API、录制完整性和精确行为；
  没有接受已知差异、丢弃输入或放宽比较。生成的 FFI 含带 SAFETY 注释的 unsafe；共享业务核心禁止 unsafe。
- 工具没有为 Go 实现 held-out 检查，上述独立差分测试用于补充验证；
  各单元的 old/shadow/new 三种模式和单元级回退均通过。
- 第三阶段解析器：1,042/1,042 精确录制对照，其中 Git 460 条、npm 582 条，包含 380 个错误结果，
  没有丢弃输入或放宽比较。gate 通过；另有 550 次结构化调用和 1,200 次固定种子生成调用，
  old/shadow/new 三种模式及单元级回退均通过。该 gate 校准纯解析器，不将它当作 IO 适配器的证明。
- 第三阶段 macOS 只读适配：82 次 Go/Rust 调用精确一致，无跳过；覆盖真实 Git/npm 的缺失、空值、
  多值、换行、include 隔离、原始 npm 值、非法类型、路径优先级、符号链接和工具失败。
  配置树内容、权限、链接和目录项均未改变。另有四项 Rust 进程测试验证超时、错误脱敏、
  退出后的管道排空上限，以及取消后的直接子进程终止与回收。
- 第三阶段 Go/macOS：生产标签完整 race 测试、vet 和 arm64 生产构建通过。
  Windows 的 Go 生产标签 vet、测试交叉编译及应用交叉构建通过；Rust IO 适配器只在 macOS 构建运行，
  未实现或宣称完成 Windows 原生 Rust 适配与验收。
- 终端命令在 macOS 上的 sh、bash、zsh 和临时 PowerShell 7 中实际执行通过。
  POSIX 覆盖绕过规则缺失、仅大写、仅小写、大小写各异和分别显式为空；
  PowerShell 覆盖缺失、已有值和显式为空。测试只改子进程环境，不发网络请求或写代理配置。
- 第二阶段 Go/macOS：生产标签完整测试及 race、vet、arm64 生产二进制构建通过。
  非法快照的集成回归确认平台、版本、范围、字段等校验失败均发生在写入之前。
- 第二阶段 Windows：生产标签 vet、测试二进制交叉编译和应用交叉构建通过，未作为 Windows 原生运行验收。
- 首阶段的 PowerShell 安全回归共 20 项，在 macOS 临时 PowerShell 7 中通过，Git/npm 使用隔离配置及命令适配；
  未验证 Windows 注册表/WPF 原生运行。
- 首阶段前端类型检查、29 项契约测试及生产构建通过；第二阶段没有修改前端，未重复执行该组检查。

小函数经过临时 cgo 桥接后没有性能收益。地址校验的两次本机工具基准分别为：Go 约 45 ns、
桥接 Rust 约 183 ns；Go 约 44 ns、桥接 Rust 约 343 ns。第二阶段终端命令约为 Go 148 ns、
桥接 Rust 399 ns；快照兼容性约为 Go 3 ns、桥接 Rust 320 ns，字段结构约为 Go 3 ns、
桥接 Rust 112 ns。测量包含桥接并受本机调度影响，
不代表后续 Tauri 直接调用 Rust 的性能。当前不为加速而切换这些函数。

第三阶段解析器的临时 FFI 基准为：Git 解析 Go 约 123 ns、桥接 Rust 约 1,697 ns；npm
解析 Go 约 1,029 ns、桥接 Rust 约 1,389 ns。当前同样没有桥接加速收益，未切换生产入口；
真实工具进程的耗时不由这个微基准衡量。

## 复验

需要 Go 1.26+、Rust 1.97+、C 编译器，以及 `rust-anything`。从仓库根目录执行：

```sh
./desktop/scripts/check-rust-core.sh

# 也可只复验本阶段的单元
./desktop/scripts/check-rust-terminal.sh
./desktop/scripts/check-rust-snapshot.sh

# 第三阶段纯解析器与 macOS 只读适配
./desktop/scripts/check-rust-toolconfig.sh
./desktop/scripts/check-rust-readonly.sh

cd desktop
go test -race -tags=desktop,production ./...
go vet -tags=desktop,production ./...
```

Go、Cargo 和 `rust-anything` 需要在 `PATH` 上。PowerShell 运行验收还需要 `pwsh`／
`powershell.exe` 在 `PATH` 上，或将 `PROXYSTUDIO_TEST_PWSH` 设为可执行文件路径；
缺失时测试会明确跳过 PowerShell，不能据此认定其运行验收通过。POSIX shell 缺失时也会明确跳过对应测试。

脚本运行纯模块及独立桥接检查，不会启用应用的 Rust 默认路径。`RUST_ANYTHING_MODE` 和
`RUST_ANYTHING_UNIT_ENDPOINT_CORE`／`RUST_ANYTHING_UNIT_TERMINAL_BRIDGE`／
`RUST_ANYTHING_UNIT_SNAPSHOT_BRIDGE`／`RUST_ANYTHING_UNIT_TOOLCONFIG_BRIDGE` 仅影响对应独立 shadow 模块。
`check-rust-core.sh` 现在顺序运行四个纯单元；IO 验收单独运行 `check-rust-readonly.sh`，
要求 macOS、Git、Node 和标准 npm。后者设置 `PROXYSTUDIO_RUST_READONLY` 指向校准二进制；
普通 Go 测试未设置该变量时会明确跳过 Rust IO 差分，不能据此认定 IO 适配验收通过。
重新录制必须基于确实需要更新的 Go 参考行为；不得手工修改录制结果来消除差异。

Windows 原生回归入口：

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\tests\Reliability.Tests.ps1
```

## 后续顺序与验收

1. 已完成：地址校验、终端命令生成、快照兼容性与字段结构纯策略，逐单元精确对照并保留 Go 参考。
2. 已完成：macOS 只读 Git/npm 的 Rust 路径／工具适配和真实工具隔离验证，保留 Node/npm 依赖；Windows 原生适配另行处理。
3. 下一阶段：接入 Tauri 2 与现有 Vue，通过集中 API 适配层接通只读调用；保留 Go 构建入口，写入暂不切换。
4. 再迁移完整快照边界、macOS 写入、授权和恢复，验证取消授权、外部修改、部分失败及回退，进行原生验收。
5. 最后处理 Windows 进程身份、Job Object、流量、托盘、更新签名和发布链路。

只有对应原生验收与兼容性证据齐备后才切换默认实现。Go 参考和旧构建入口在此之前保留；
本阶段不将跨编译成功等同于原生验收，也不进行远程提交、推送或发布。
