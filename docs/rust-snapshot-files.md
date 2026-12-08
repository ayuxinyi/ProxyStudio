# 第二十一阶段：快照普通文件与符号链接边界

## 复现与契约

2026-12-08，在 `dev_safety_rust` 延续 Go/Rust 存储契约审计。
Rust `Repository::load` 已使用 `O_NOFOLLOW` 打开快照，并在 `list` 中复用它；
Go 恢复入口先 `Lstat` 且拒绝符号链接，但之后曾重新按路径读取，列表入口则
直接读取路径。因此，指向有效 JSON 快照的链接会出现在 Go 列表中，Rust 列表会
跳过它。两端对稳定存在的链接都拒绝恢复，但 Go 在检查和打开之间仍有路径替换窗口。

新增同一份外置、有效合成快照的 Go/Rust 差分夹具。修复前实际观察到：Go 把
`linked.json` 列入列表；Rust 不列出。恢复均应在修改任何配置前拒绝；测试核对
CLI 配置、链接目标、外部文件字节、合成系统写入次数和完整服务响应。

## 修复

Go 新增 `readRegularJSON`，供快照列表与恢复共用。该函数先 `Lstat` 确认普通文件，
再打开文件描述符并用 `fstat`／`os.SameFile` 核对身份，之后只从已核验的描述符
读取 JSON。它也保留现有 BOM 处理。若打开后对象类型或身份变化则停止读取。

这令 Go 的快照列表跳过符号链接，恢复拒绝符号链接，且检查后把路径换成另一
对象时不会从替代对象读取内容。Rust 的 `O_NOFOLLOW` 加普通文件检查保持不变。
没有改动快照 JSON 格式、v3/v4 兼容性、备份/恢复范围、真实代理或默认后端。

## 覆盖与验证

- 独立 Go/macOS 测试确认链接不出现在快照列表，恢复拒绝且不调用配置写入；链接
  本身、链接目标及其内容都保留。
- Go/Rust 隔离服务契约测试以同一份外置有效快照作为符号链接目标，确认两边均在
  写入前拒绝且列表一致。Go CLI 配置和外部快照目标在各自运行前后逐字节核对。
  两端保留现有的拒绝文案；差分只将该错误归一为拒绝语义，其余响应与状态精确比较。
- Rust 已有仓库单元覆盖 `O_NOFOLLOW`：私有普通快照可加载，链接不能加载且不会
  出现在列表中。此阶段重跑 Rust 服务测试作为回归。
- 使用 Go 1.27.4 官方 `darwin-arm64` 发布归档恢复本机测试工具链；SHA-256 与
  `go.dev/dl` 发布清单一致。工具链及构建缓存位于 `/tmp`，未安装到系统。

本机完整 Go race 回归 199 项通过，`go vet` 通过；其中包含两项符号链接回归、
Go/Rust 隔离服务差分、v4 双向恢复、真实工具只读差分和 28 项 CLI 锁场景。
HTTP/TCP 两个可选差分因未配置各自夹具而明确跳过。Rust 服务格式、全 target
Clippy、2 项仓库单元和 8 项原生验收保护测试通过；共享原生事务 20 个合成场景
及 6 项参数拒绝检查通过。Tauri 格式／Clippy、13 项单元、71 项前端／真实 IPC
测试、Vue 类型检查与常规桌面构建通过；没有在本阶段重新进行原生 GUI 验收。

单独复验符号链接契约可运行：

```bash
cd desktop
cargo build --locked --manifest-path rust/proxy-service/Cargo.toml --features test-support --bin proxy-service-check
PROXYSTUDIO_RUST_SERVICE="$PWD/rust/proxy-service/target/debug/proxy-service-check" \
  go test -race -tags=desktop,production -count=1 -v ./internal/proxy \
  -run '^(TestMacSnapshotSymlinksAreIgnoredAndCannotBeRestored|TestRustServiceRejectsSymlinkSnapshotsLikeGo)$'
```

验证结果位于 `/tmp/proxystudio-stage21-final-result.json`。五个真实 Git/npm 和应用
配置路径及 8 个磁盘网络服务代理记录在测试前后核对；本阶段不申请真实授权，
也不调用真实代理写入。

## 保留边界

Go 使用跨平台的 `Lstat`、打开描述符和 `SameFile`，Rust 在 macOS 使用内核
`O_NOFOLLOW`。这两种实现都不声称防御同一用户对私有数据目录执行任意原地修改；
测试不替代在其他 macOS 版本或 Windows 原生运行。真实授权取消／拒绝、活动网络
变化、托盘／最小化、签名分发及 Windows 原生门槛继续保留。Go/Wails 仍为默认后端。

## 第二十二阶段：命名管道拒绝与阻塞边界

2026-12-08，继续核对非普通快照文件。Rust 原来在打开文件后才检查其类型；
`O_NOFOLLOW` 可以拒绝符号链接，但打开没有写端的 FIFO（命名管道）会先等待
写端连接，无法到达普通文件检查。因此 `backups/pipe.json` 会阻塞 Rust 的快照
列表和恢复。Go 对稳定存在的 FIFO 会在 `Lstat` 检查时拒绝。

隔离复现中，Rust 列表与恢复各超过 2 秒仍未返回，由有期限的测试子进程终止。
空目录能够立即返回；为同一 FIFO 保持写端但不发送数据时，两项操作也立即返回，
恢复报告“快照必须是普通文件”。这将原因定位到打开管道时等待写端，而非读取
等待 EOF 或服务初始化。修复前新增的 Go/Rust 回归也捕获了两项 Rust 超时。

### 修复与契约

`Repository::load` 现在使用 `O_NOFOLLOW | O_NONBLOCK` 打开路径，再对文件描述符
检查普通文件，之后才读取。非阻塞标志使 FIFO 不再等待写端；普通文件的读取方式
和已有符号链接拒绝保持不变。这不是所有文件系统读取的通用超时或大小限制。

- 列表跳过 FIFO，并继续列出有效普通快照；恢复 FIFO 在任何配置写入前拒绝。
- Go/Rust 对无人连接及有写端的 FIFO，分别验证列表和恢复，共 8 个执行场景。
  两边响应沿用既有根路径／时间归一化后精确比较，没有归一化 FIFO 拒绝错误。
- 对有写端夹具预先写入 JSON，调用后从测试描述符回读相同字节，确认未消费管道
  内容；同时核对 inode、权限、备份目录项、Git/npm 配置和系统写入次数不变。
- 新增真实 Tauri IPC 回归覆盖列表、恢复拒绝、拒绝后继续列表及前端 API 解析。
  旧 IPC 二进制在 3 秒期限内超时；重建后通过。期限仅属于测试进程。
- Go 参考实现的生产代码无需改动；独立 Go FIFO 回归不依赖 Rust 校准二进制。

专项测试沿用现有 Go 测试工具和临时隔离环境：

```bash
cd desktop
cargo build --locked --manifest-path rust/proxy-service/Cargo.toml --features test-support --bin proxy-service-check
PROXYSTUDIO_RUST_SERVICE="$PWD/rust/proxy-service/target/debug/proxy-service-check" \
  go test -race -tags=desktop,production -count=1 -v ./internal/proxy \
  -run '^(TestRustServiceRejectsFIFOSnapshotsLikeGo|TestMacSnapshotFIFOsAreIgnoredAndCannotBeRestored)$'
```

### 本阶段验证与保留边界

Go 全包 race 回归 213 项及 `go vet` 通过，其中包含普通文件／链接回归、隔离
服务差分、双向 v4 恢复与 28 项 CLI 锁场景；HTTP/TCP 两项可选差分仍明确跳过。
Rust 服务格式、全 target Clippy、2 项仓库单元和 8 项原生验收保护测试通过。
Tauri 13 项单元、72 项前端／真实 IPC 测试、Vue 类型检查、格式／Clippy 和常规
桌面构建通过。复现、红／绿结果和状态核对见 `/tmp/proxystudio-stage22-final-result.json`。

五个真实配置路径及 8 条磁盘网络代理记录保持不变；没有请求真实授权、启动 GUI、
修改默认实现或提交推送。第十九阶段共享原生事务实现未变，本阶段没有重跑该
专项，也不将之前的原生 GUI 或网络写入证据当成本阶段新证据。

本阶段验证稳定存在的 FIFO。Go 在 `Lstat` 和打开之间仍有路径竞争：若对象此时被
替换为 FIFO，打开可能等待；此前身份核对只阻止消费不同文件，并非非阻塞保证。
同一 inode 的原地修改、父目录替换、普通文件的无限增长及其他文件系统等待也不由
本修复覆盖。真实授权取消／拒绝、托盘／最小化、最低 macOS 版本、Windows 原生及
签名分发门槛继续保留。

## 第二十三阶段：Go 检查后文件替换与 macOS 打开方式

2026-12-08，补齐第二十二阶段保留的 Go `Lstat`／打开间隙。先把既有的
打开／描述符身份核对步骤提取为 `openSnapshotFile`，保留原来的 `os.Open` 行为，
再对这一步提供检查时的普通文件信息，并在调用前固定替换路径。这是生产步骤的
确定性测试，不依赖线程调度，也不在生产代码注入可变测试钩子。

### 复现与修复

修复前，7 个场景中 5 个通过、2 个失败：换成无人写入的 FIFO 时打开超过 3 秒，
由测试终止并回收子进程；换成指回原文件的符号链接时，`os.SameFile` 因目标 inode
相同而接受该链接。替代普通文件、外部文件链接、目录和删除路径则已被拒绝。
正常文件是对照，确认完整字节可读取。

macOS 新增独立打开适配，使用 `O_NOFOLLOW | O_NONBLOCK`，与 Rust 的末级文件
打开标志一致。打开后仍检查普通文件类型和检查时的身份，失败时关闭描述符，
通过后由 JSON 读取入口持有并关闭。列表和恢复共用这条路径；BOM、v3/v4 格式、
兼容性及恢复范围不变。非 macOS 的适配继续使用原来的 `os.Open`。

7 个替换场景在修复后全部通过：正常、另一普通文件、回指原文件的链接、外部
链接、FIFO、目录和删除。正常对照同时验证 BOM／JSON 解码；拒绝场景核对原文件、
替代对象和外部目标的身份、权限或字节保持不变。每项运行在有期限的测试子进程
中，阻塞回归不会挂住整套测试。这一组验证的是共享打开步骤的准确时序；服务层
列表／恢复另由已有 Go/Rust 隔离差分验证。

### 验证与当前边界

```bash
cd desktop
go test -race -tags=desktop,production -count=1 -v ./internal/proxy \
  -run '^TestMacSnapshotOpenAfterPathReplacement$'
```

完整 Go race 回归 221 个通过记录（含子测试）、`go vet` 和 macOS Go/Wails
应用构建通过。回归启用了 Go/Rust 服务差分、双向 v4 恢复、真实 Git/npm 只读
差分、8 个 FIFO 执行场景及 28 项 CLI 锁场景；HTTP/TCP 两项可选差分仍明确跳过。
Windows amd64 的代理测试程序与完整 Go/Wails 应用交叉构建通过，未在 Windows
运行，不能据此关闭 Windows 原生验收门槛。

Rust、Tauri 和前端源码未变，本阶段没有重跑它们的独立检查或 GUI 验收；已有
Rust 校准二进制参与了本轮 Go/Rust 差分。macOS 构建仅输出临时可执行文件，
未启动、打包、显式签名、公证或发布。结果与证据见
`/tmp/proxystudio-stage23-final-result.json`。

五个真实配置路径和 8 条磁盘网络代理记录前后不变，所有原有工作区改动保留；
`dev_safety_rust` 的 HEAD、上游和暂存区状态未变，未请求授权或执行真实代理写入。

本阶段补齐的是 macOS 末级路径在检查后变成 FIFO 或符号链接的打开边界，不承诺
所有文件系统操作有期限。父目录替换、同一 inode 的原地修改、普通文件无限增长
及其他文件系统等待仍有边界；非 macOS 打开行为未做同类加强。真实授权取消／
拒绝、托盘／最小化、最低 macOS 版本、Windows 原生及签名分发继续保留门槛。

## 第二十四阶段：备份目录句柄锚定

2026-12-08，补齐上一阶段保留的父目录替换边界。此前列表和恢复虽然对末级
快照文件做了 `O_NOFOLLOW`／身份检查，但仍会重新解析 `root/backups/<id>`。
如果 `backups` 被替换为指向外部目录的符号链接，旧路径会列出外部快照，并可能把
外部快照当作恢复输入。

Go/macOS 现在以目录描述符打开 `backups`，列表、恢复和恢复前生成的撤销快照都持有
同一个已打开目录；条目读取和临时文件提交通过 `openat`／`linkat`／`unlinkat` 作用于
该目录。Rust 使用 `rustix` 的安全 `openat`、`Dir::read_from` 和目录相对操作，仓库
仍有 `#![forbid(unsafe_code)]`。非 macOS Go 路径使用 Go `os.Root`，Windows 原生执行
仍未进行。

固定复现见 `/tmp/proxystudio-stage24-red-reproduction.json`：旧路径会读取
`outside.json`，句柄路径只看到原目录。Rust 服务单元、Go/macOS 父目录替换回归、
已有符号链接和 FIFO 回归均通过；Go 1.27.4 `darwin-arm64` 临时归档 SHA-256
与官方发布清单一致。五个真实配置路径与 8 条系统代理记录未触碰，未提交或推送。

目录句柄保护父路径替换和本阶段覆盖的末级打开；同一目录内原地修改、普通文件无限
增长、目录项并发删除，以及真实授权、活动网络、Windows 原生和签名分发仍需单独验收。
