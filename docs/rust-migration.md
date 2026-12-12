# Rust 渐进迁移

## 当前边界

截至 2026-12-08，已完成三个配置问题的修复、首阶段的代理地址校验、第二阶段的
终端命令生成与快照纯策略、第三阶段的 macOS Git/npm 只读适配，以及第四阶段的
独立 Tauri 2 只读入口与 Vue 接入，以及第五阶段的 macOS 快照持久化、事务写入、
系统授权链接和恢复试点。第六阶段补齐真实 Tauri/WebKit 窗口与隔离配置验收；
第七阶段经明确授权完成 inactive Thunderbolt Bridge 的真实开启、关闭和原配置
恢复，其他服务代理及真实 Git/npm 配置的独立核对通过。第八阶段补充原生授权
故障路径与无写入 Security 校准；第九阶段以生产 flags=3 请求一次真实授权，
成功后被会话拦截，配置比较不变。真实交互授权取消／拒绝仍待验收。
第十阶段开始 Windows 进程模块的独立只读身份基础层，主机模拟与 Windows
目标类型检查通过，Windows 原生运行尚未验收。
第十一阶段补齐 Windows 原生只读 Go/Rust 对照、严格通过门槛和证据入口；
当前没有已连接的 Windows 环境，工具准备完成，原生执行仍待验收。
按用户要求暂缓 Windows 验收，第十二阶段继续 macOS：增加独立 TCP 可达性
模块，接入默认只读与写入试用仪表盘；不将 Windows 待办标记为通过。
第十三阶段迁移显式 HTTP 代理功能检测，接通两种 Rust 入口的手动测试，
以本地代理／TLS 和 Go 参考对照，保留固定目标、无直连回退及原期限。
第十四阶段新增显式菜单栏试用、内存会话设置、单实例窗口唤回和受控退出保护；
已完成实现、接口回归与部分原生隔离验收。托盘菜单点击及最小化恢复尚未验收，
不将创建资源或 MockRuntime 通过等同于原生交互通过。
第十五阶段新增 GUI 初始化前的只读运行依赖路径诊断，以及真实二进制的临时
`.app` 迁移／LaunchServices 启动自检；不执行所诊断工具，不读取配置内容。
路径解析、GUI 交互、实际工具可用性和签名分发分别保留证据边界。
第十六阶段补齐真实 Tauri `.app` 的隔离只读 GUI 启动、依赖错误展示和同进程
刷新恢复，复用既有错误契约，未修改生产 Rust／Go 实现和界面布局。
第十七阶段新增独立 macOS arm64 debug `.app` 构建入口、共享 ICNS／包结构
检查与完整文件清单复验，构建和复验不启动 GUI、不显式签名或发布。
第十八阶段复核菜单栏与最小化交互，补充仅用于隔离验收的原生状态探针；
当前会话的真实项目应用和纯 AppKit 对照均未闭环这两项原生门槛，仍保持待验收。
第十九阶段增加独立原生事务校验器，以同一份生产桥接源码和 Rust FFI，
在全系统函数拦截下验证授权后的锁、当前网络位置／服务身份、完整字典冲突及
提交／应用失败；仅为合成边界证据，不替代真实系统失败或网络切换验收。
第二十阶段转向 Git/npm 文件事务，复现并修复 Go/Rust 暂存期间锁被替换后提交
错误对象的问题，同时补齐 Go 的锁归属清理；保持快照、范围和原 CLI 语义。
第二十一阶段对齐 Go/Rust 快照输入契约：两边均在列表中忽略符号链接，在恢复前
拒绝链接，并只消费已核对的普通文件；外置有效快照链接差分及隔离写入核对见
[快照文件边界](rust-snapshot-files.md)。
第二十二阶段进一步修复 Rust 快照列表与恢复在打开无人写入的 FIFO 时阻塞的问题；
以非阻塞打开配合描述符普通文件检查，并验证 Go/Rust 隔离契约与真实 Tauri IPC。
第二十三阶段对齐 Go/macOS 的末级文件打开标志，补齐检查后替换为 FIFO 或回指原
文件的链接时的拒绝；非 macOS 保留既有打开行为，Windows 原生验收仍暂缓。
第二十四阶段将 Go/macOS 与 Rust 的列表、恢复及恢复前撤销快照改用已打开的 `backups`
目录句柄，固定父目录替换复现不再读取外部目录；Rust `rustix` 服务单元和 Go/macOS
聚焦回归通过，Go Windows 目标编译通过。Windows 原生、完整 Go race、Tauri／前端和
真实代理写入本阶段未重新执行。
开发包管理器已改为 Bun 1.3.14。
当前工作分支为 `dev_safety_rust`。

应用默认仍运行 Go/Wails；Vue 3/Vite 界面、数据目录与快照格式保留。
Tauri 入口需要主动选择，默认支持 macOS Git/npm 状态读取、手动代理测试与终端命令生成；
只有进程以 `--enable-write` 启动时，才启用 system/Git/npm 写入、保存设置和快照恢复。
`--enable-tray` 是独立的显式开关，不改变写入权限；不传它时仍为关闭窗口即退出。
`--diagnose` 只能单独使用，输出依赖路径 JSON 后退出，不进入 GUI 或写入试点。
没有移除 Go 实现、自动启用 Rust 或发布构建。真实系统修改仅限第七阶段经授权的
单服务验收，结束后已恢复原始代理字典。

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

第二十阶段增加锁描述符与路径身份的检查：两端提交前均要求路径仍是本次打开的
普通文件，清理也只移除本次仍持有的锁。Go 保持描述符打开直到重命名或清理结束。
已经发生的锁替换被拒绝；最终检查与重命名／清理之间仍不是原子 compare-and-swap。
隔离复现、28 项跨实现回归及保留边界见 [CLI 事务锁归属](rust-cli-locks.md)。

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
| `desktop/rust/proxy-tools/src/lib.rs` | 第三阶段的 `ReadOnlyTools` 接口；第五阶段另增独立事务适配 |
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

## 第四阶段：Tauri 只读入口与 Bun

`desktop/frontend/src-tauri` 提供独立 macOS 入口，标识为
`com.proxystudio.rust-readonly`，不会替换原 Go/Wails 应用。Vue 在启动时集中选择
Tauri、Wails 或网页预览后端；Tauri 的 IPC 错误直接显示，不回退到 Go 或示例数据。

第四阶段建立的默认只读模式仅允许四个 IPC 命令：`capabilities`、`dashboard`、
`terminal_command`、`app_version`。通过应用级 ACL 只允许本地主窗口调用；其他窗口、
远程来源、写入命令和未配置的文件／shell 插件调用被拒绝。第五阶段的写入权限单独
按启动模式加载，静态只读权限没有扩大。没有向前端开放任意配置文件路径。

Dashboard 复用第三阶段的 Git/npm 只读工具，保留原始值、空值、多值、Git include
隔离与符号链接规则。默认读取原 Application Support 数据目录中的设置；
`--data-dir <path>` 由进程启动参数指定，不能通过 IPC 改写。缺失设置使用既有默认值，
损坏设置返回错误，均不新建或覆盖设置文件。单个工具读取失败时返回明确的不可读状态。

能力字段明确为 `readOnly: true`、`snapshots: false`、`probe: false`，只提供 `git`
和 `npm` 两个范围。Vue 禁用代理开关、保存和恢复，跳过快照、系统服务、连接探测、
托盘、更新与流量调用；支持刷新与终端命令生成。原 Go 提供方不返回新标志时，原行为保留。
终端复制的前端契约已经覆盖，原生 WebKit 剪贴板和窗口交互仍需单独验收。

前端使用 Bun 1.3.14，新增 Tauri API/CLI 2.13.0，以 `bun.lock` 为唯一前端锁文件。
迁移时逐项核对原 npm 锁文件的 100 个依赖版本，全部保留，新增项仅为 Tauri 包及其
各平台 CLI。Wails 安装／构建／开发配置与 macOS 构建脚本均已改用 Bun。
**这是开发包管理器迁移，软件管理的 npm 代理功能保持不变**；运行时仍依赖标准
Node/npm 及 npm 自带 INI 解析器，不能用 Bun 的配置语义替代 npm 用户配置。

选择入口：

```sh
cd desktop/frontend
bun install --frozen-lockfile --ignore-scripts
bun run tauri dev        # 主动启动 Tauri 只读开发入口
bun run build:tauri      # 内嵌当前前端资源的 debug 二进制，不生成发布包
```

第四阶段没有迁移系统代理、快照写入、授权或恢复；第五阶段的新增边界见下文。Go/Wails 保留完整写入入口；
回退只需继续使用原入口，不涉及数据格式转换。Tauri 构建及 MockRuntime IPC
不等于原生 GUI、最低 macOS 版本、Windows Rust 或分发验收。

## 第五阶段：macOS 快照、事务与恢复试点

新增模块按原有边界拆分：

| 文件／模块 | 职责 |
| --- | --- |
| `desktop/rust/proxy-native` | 直接链接原有 Objective-C SystemConfiguration/Security 实现，安全封装 C ABI |
| `desktop/rust/proxy-tools/src/write.rs` | 私有暂存、前后比较、独占锁及原子替换 Git/npm 配置 |
| `desktop/rust/proxy-service/src/repository.rs` | 私有设置与 v4 快照的原子持久化、回读校验、列表和受限文件读取 |
| `desktop/rust/proxy-service/src/service.rs` | 操作串行化、范围备份、逐范围写入验证及恢复前置校验 |
| `desktop/frontend/src-tauri/runtime-capabilities/write-pilot.json` | 显式启动后加载的四项写入／快照权限，不在自动启用目录中 |
| `desktop/frontend/tests/tauri-write-ipc.test.mjs` | 真实 Rust IPC 与前端解析、隔离工具写入和合成原生存储失败场景 |
| `desktop/internal/proxy/service_rust_darwin_test.go` | Go/Rust 服务差分及双向 v4 快照恢复 |
| `desktop/scripts/check-rust-writes.sh` | 本阶段可重复的隔离验证与桌面构建入口 |

启动方式：

```sh
cd desktop/frontend
bun run tauri dev         # 默认仍为只读
bun run dev:tauri:write   # 等价于 tauri dev -- --enable-write
```

`--enable-write` 是本地进程启动参数，IPC 无法更改模式。启用后只向本地主窗口增加
`save_settings`、`apply`、`list_snapshots`、`restore`；后端状态同时检查写入权限，
即使错误地给予只读进程写入 ACL，也无法获得写服务。前端只在验证写入能力之后发送
这些请求，能力刷新失败会关闭写入门。原有 Go 提供方和默认构建入口保留。

写入试点保留原 Go 的事务和失败语义：每次修改先保存并验证只包含涉及范围的备份；
备份失败不进行任何写入。各范围独立处理，一项失败后继续其他范围，报告部分成功，
不自动跨范围回滚。系统授权在阻塞工作线程完成，密码由 macOS 授权界面处理；IPC
请求取消不会中途释放正在执行的写入任务。这里没有新增密码收集或特权 shell。

系统代理沿用 `desktop/internal/proxy/system_darwin.m/.h`，Rust 在构建时直接链接，
不经过 Go 进程。原生字典继续使用带类型的 plist 载荷，保留 PAC、绕过列表、嵌套值、
二进制和日期等未知字段；启用时拒绝覆盖已有认证配置。授权后获取系统偏好锁，核对
原字典，再提交与应用，失败按原实现返回错误。unsafe 限于带 SAFETY 注释的 C ABI
调用与匹配分配器的释放；业务编排和文件事务模块均禁止 unsafe。

Git/npm 使用标准 CLI，只处理后端选择的用户配置路径。全部字段先写入同目录私有
暂存文件，校验暂存值、原文件身份／权限／字节和路径后一次替换；失败清理本次锁和
暂存文件，既有锁保持不动。符号链接仍解析到原目标，保留原目标权限与无关字段。
npm 删除最后一个字段导致暂存文件消失时按空配置提交。上文所述 npm 无锁并发写入
竞争边界仍存在，不能将最终检查和重命名称为文件系统 compare-and-swap。

恢复读取 Go v4 格式。新快照文件权限 0600，新建数据／备份目录 0700；同目录暂存、
同步后原子持久化，再回读验证。恢复 ID 只能是 `.json` 文件名，拒绝路径与符号链接，
使用 `O_NOFOLLOW` 打开普通文件。写入前核对平台／版本、重复和未知范围、字段结构、
原生 plist、原网络服务存在性及当前配置目标；不因界面切换网络服务而改变恢复对象。
旧平台或旧格式仍在列表中明确标为不兼容。读取损坏设置返回错误且不覆盖文件。

默认数据目录与 Go 入口一致，也可在启动时用 `--data-dir <path>` 指定。不要并行运行
两个入口修改同一配置。回退继续使用 Go/Wails；两边可双向读取本阶段有效 v4 快照，
不需要转换数据。没有移除任何 Go 模块、切换默认入口、提交、推送或生成发布包。

第五阶段的系统写入验收使用合成存储，原生读取和 plist 准备／比较使用真实框架；
Git/npm 使用临时 HOME、用户配置和缓存目录。它证明接口和本地事务路径，不证明
真实授权弹窗或实际系统提交／应用。第六阶段另行补验的范围见下文；仍不能据此
删除 Go 回退路径。

### 第六阶段：原生窗口与隔离写入验收

新增 `native_check` 示例与 `prepare-tauri-native-check.sh`，使用真实 Wry/WebKit、
当前打包前端及生产 IPC/ACL。临时应用默认只读；显式写入模式仅将系统存储替换为
合成实现，Git/npm 使用私有临时路径。每次正常退出回读真实系统代理字典，验证
没有改变。准备器为每份临时应用冻结独立二进制，避免后续构建更换验收对象。

真实窗口已完成只读门控、301 字节剪贴板精确比较、Git/npm 开启、恢复取消、范围
隔离恢复、地址拒绝与保存、模拟网络服务切换及按原服务恢复、提示条撤销、设置
重开保留、模拟授权取消的部分失败提示和备份失败禁止写入。完成的运行均确认
真实 6 个服务代理字典未变。原生控制故障后，经用户明确授权改用 macOS 原生辅助
功能和截图完成临时应用验收。详细场景、证据边界与复验方式见
[原生隔离验收记录](rust-native-acceptance.md)。

本阶段不证明真实授权取消／拒绝、系统提交／应用与网络生效、macOS 13、签名或
分发。没有切换默认入口，也没有新增生产写入权限。

### 第七阶段：真实系统单服务写入与恢复验收

新增仅在 `test-support` 下构建的 `native-system-check` 开发示例和
`prepare-rust-system-check.sh`。默认只读预检，保存全部服务原字典及单一目标的
原始 v4 恢复快照；真实运行／恢复需明确指定审阅过的服务 ID。写入适配器只接受
该服务和本轮预计算字典，拒绝外部修改，并在新测试写入前检查接口 inactive。

本机目标为 `Thunderbolt Bridge / bridge0`，活动网络和默认 IPv4 路由为 Wi-Fi
`en0`。只读预检、8 项新增保护测试、2 项已有持久化测试和最终二进制 15 项命令行
检查通过后，经用户明确授权完成一次真实开启、关闭与原始 v4 快照恢复。三个报告
均为 system 范围成功，原生回读 6 个当前服务、独立读取系统偏好文件 8 条已保存
代理记录均与基线一致；真实及临时 Git/npm 配置未变。

该结果证明 Rust 服务经真实原生边界提交、应用和恢复的单服务路径，不证明授权
取消／拒绝、活动网络流量、macOS 13 或分发。具体目标、备份、执行证据和恢复边界
见 [真实系统验收记录](rust-system-acceptance.md)。

### 第八阶段：原生授权故障路径与无写入校准

新增独立开发包 `proxy-native/authorization-check` 与
`check-rust-authorization.sh`。直接复用未修改的生产 Objective-C 桥接和 Rust
FFI，仅在开发构建中替换授权与偏好符号。取消、拒绝、禁止交互及创建失败被
注入到原生边界；生产错误消息与释放路径实际执行。会话创建固定被拦截，后续
写入调用直接终止进程，并检查最终二进制没有导入真实偏好修改 API。

八个固定场景及六组非法参数检查通过。真实 Security 校准使用 flags=0，查询
返回成功后仍被会话拦截；没有运行生产 flags=3 的交互申请，不能视作真实拒绝
或用户取消弹窗的证据。独立核对 8 个已保存服务代理记录、授权策略和 3 个真实
工具配置路径不变，没有再次执行第七阶段的写入流程。
详见 [原生授权边界检查](rust-authorization-acceptance.md)。

### 第九阶段：生产参数的仅授权验收

新增显式 `interactive-check` feature、独立 `proxy-authorization-prompt`
二进制及 `prepare-rust-authorization-prompt.sh`。准备与默认检查不申请授权；
冻结启动器的 `request` 动作只允许开始一次，使用生产原权限名、空环境和
flags=3 请求 Security，所有偏好会话与写入继续被拦截。默认第八阶段检查
仍无交互，生产依赖与 IPC 权限不变。

本机真实请求直接返回成功，授权创建／申请／释放各一次，命中一次会话拦截。
独立比较 8 个已保存服务代理记录、授权策略及 3 个真实工具配置路径不变；
没有用户取消／拒绝的证据，也没有重复第七阶段的真实写入。
详见 [生产参数授权验收](rust-authorization-prompt.md)。

### 第十阶段：Windows 只读进程身份基础层

新增独立 `proxy-process`，只读取 pid、创建时间字符串与图像路径。原生读取
使用 query-limited、不可继承的同一进程句柄，错误时停止后续查询并通过 RAII
释放；不导出关闭／重启／Job Object 操作，也未接入现有服务和 UI。

主机 5 项测试及 835 组原 Go 读取控制流／模拟 API 差分通过，包含 608 组
失败结果；7 项 CLI 拒绝检查通过。Windows x64 全部 target 的 Clippy／类型
检查通过，但没有链接 Windows 可执行文件或运行原生测试。Go 的进程树、
身份比较和操作审批逻辑均保留，没有把本次身份采集当成操作授权。
详见 [Windows 进程身份基础层](rust-windows-process.md)。

### 第十一阶段：Windows 原生只读验收工具准备

新增默认只准备、显式 `run` 才执行的 Python 验收入口。Go 参考由现有代码
原样提取，保留真实 Windows API；只针对验收进程自身和两个无效 PID，严格
比较 Go → Rust → Go 的身份／数值错误，不丢弃差异。准备状态、非 Windows、
失败命令和错误样本不能生成原生通过标记，源码与二进制哈希会被核对。

9 项主机门槛测试、4 项 CLI 拒绝检查及生成参考的 Go Windows amd64 交叉
构建通过。当前 macOS 没有已连接的 Windows 环境，尚未执行原生测试与真实
对照；本阶段没有推进身份比较、审批或 Job Object 的生产实现。
运行方式与证据边界见 [Windows 验收准备](rust-windows-process.md#第十一阶段windows-原生只读验收准备)。

### 第十二阶段：macOS 端口可达性

新增 `proxy-network`，复用原地址校验，采用 450ms 共同 DNS／TCP 预算，
保留 Go 默认 300ms 双栈回退，连接成功后立即释放且不发送协议数据。
两种 Rust 仪表盘并行检查已保存的 HTTP／SOCKS 端点；前端复用既有端口
提示，并兼容旧的未检查状态。HTTP 代理协议检测和自动发现仍未启用。

10 项 Rust 网络测试及 34/34 个 macOS 实际 loopback Go/Rust 对照通过，
包括 19 个可达、15 个拒绝／关闭结果。默认只读及合成写入试用的 IPC 增加
真实端口／配置不变检查。详见 [macOS TCP 可达性](rust-macos-network.md)。

### 第十五阶段：macOS 运行依赖诊断与打包启动自检

实际桌面入口新增仅可单独使用的 `--diagnose`，在 HOME／数据目录、Tauri 和
单实例初始化之前输出版本化 JSON 后退出。复用 Git/Node/npm 适配器的路径
解析器，检查标准 npm CLI 及关联 `ini` 路径；不执行工具、不读配置、不补装
依赖，也不启动窗口。缺失或相对 HOME 不再使兜底目录退化为当前目录搜索。
开发工具继续使用 Bun，运行时 npm 配置的 Node/npm 契约保持不变。

使用启用内嵌资源的实际 arm64 debug 二进制，冻结到独立临时 `.app`，以直接
启动、迁移位置及 LaunchServices 验证诊断路径。参数混用必须拒绝，工具执行
标记、隔离配置和应用数据目录均受检查。GUI、工具版本／功能、macOS 13、
签名公证和真实分发不属于这些通过结论。详见 [macOS 启动自检](rust-macos-startup.md)。

### 第十六阶段：macOS 打包只读 GUI 与依赖错误反馈

新增仅准备的 Python 入口，通过真实 Tauri CLI 构建 app 包，主程序仍为
`src/main.rs`，使用内嵌资源；临时编译标识与包标识一致，WebView 配置为
incognito，启动器固定只读参数和隔离 HOME／Git/npm／应用数据目录。
正常配置与故障工具各有启动器，均拒绝附加参数，不转发写入或托盘开关。

本机原生观察通过：正常启动为只读，Git/npm 操作禁用；Git 退出 74 和非标准
npm 的错误完整展示且没有泄露原始输出；移除临时故障工具后点击刷新，同一
PID 恢复为正常状态，仍为只读。真实窗口截图、辅助功能快照、配置不变检查
及正常关闭退出均保留证据。实际打包发现 PNG 图标转换失败，准备器使用原图
生成临时 ICNS 后通过；没有更改默认打包配置或执行签名。
详见 [macOS 打包只读验收](rust-macos-packaged.md)。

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
- 第四阶段：Bun 冻结安装、Vue 类型检查、前端生产构建通过；`bun audit` 未报告已知漏洞。
  前端契约共 44 项通过，其中包含原有 29 项、3 项只读 Vue 门控、8 项传输与解析测试及
  4 项真实 Rust IPC／Git/npm 隔离集成测试。后者检查配置内容、权限、符号链接与目录项不变，
  覆盖错误来源／窗口、未注册命令、前端传入路径不生效、缺失与损坏配置和原始 npm 值。
- 第四阶段 Rust：格式检查、全部 target 的 Clippy（警告视为错误）、3 项单元测试及
  Tauri arm64 debug 二进制构建通过。单元测试覆盖设置不覆盖、真实命令／窗口／来源 ACL，
  以及 `custom-protocol` 模式下当前 HTML 与所引用 JS/CSS 的内嵌检查。只构建二进制，未生成分发包。
- 第四阶段 Go 保留入口：macOS 生产标签完整 race 测试、vet 与 arm64 构建通过；
  Windows 生产标签 vet 与 amd64 交叉构建通过。本阶段未做原生 GUI、签名或发布验证。
- 第五阶段：`check-rust-writes.sh` 完整通过。三项原生 plist／只读服务测试、四项已有进程测试、
  两项仓库持久化测试及五项 Tauri 单元测试通过；相关 crate 的格式、Clippy（警告视为错误）通过。
- 第五阶段前端共 56 项契约／IPC 测试通过，无跳过；其中九项写入 IPC 集成覆盖范围隔离、
  私有快照、原始值、符号链接、备份失败、模拟授权取消／拒绝、系统冲突／回读失败、恢复前置
  拒绝、已有锁、第二字段 CLI 失败和暂存期间外部修改。系统写入均为合成存储。
- 第五阶段服务差分：九组 Go/Rust 场景的报告、快照内容、配置字节／权限／链接一致，
  仅归一化生成的快照 ID、时间和隔离根路径；另验证 Go v4 快照在 Rust 恢复、Rust v4
  快照在 Go 恢复。差分测试以 race 运行；Bun 冻结安装、类型检查、前端构建和 Tauri
  arm64 debug 二进制构建通过，未生成分发包。
- 第五阶段 Go 保留入口：生产标签完整 race 测试、macOS／Windows vet、macOS arm64
  应用构建，以及 Windows amd64 全部测试程序交叉编译和应用交叉构建通过。Windows
  产物未在原生系统运行，Rust 授权与 GUI 也未作为这组检查的结论。
- 第六阶段：真实 WebKit 窗口、系统剪贴板精确比较、临时 Git/npm 写入与范围恢复、
  模拟系统服务切换／恢复和失败反馈通过原生操作验收；真实 6 个服务代理字典未变。
  `check-tauri-readonly.sh` 重跑通过：56 项前端／IPC 测试无跳过、5 项 Tauri 单元
  测试、格式／Clippy、类型检查及 arm64 debug 构建通过。6 项示例启动拒绝检查和
  冻结二进制的原生启动／退出检查通过。未将合成系统写入等同于真实系统授权验收。
- 第七阶段：授权范围内 Thunderbolt Bridge 真实开启、关闭、恢复均成功并通过回读；
  6 个当前服务代理字典及系统偏好文件 8 条代理记录与基线一致，真实 Git/npm 配置
  指纹及两份隔离工具配置不变。保留 4 份 system-only 快照；没有采集授权弹窗证据，
  真实取消／拒绝仍待验证。本轮只执行已有冻结程序并记录结果，没有重跑此前的构建矩阵。
- 第八阶段：8 项原生边界场景、6 项二进制参数拒绝和真实修改 API 导入检查通过；
  生产原生库的 3 项测试、格式、全部 target Clippy 与服务库检查通过。真实
  flags=0 查询返回 0；8 个已保存代理记录、授权策略及 3 个工具配置路径不变。
  该阶段未验证生产交互授权或真实弹窗取消／拒绝，没有切换默认实现。
- 第九阶段：一次真实 flags=3 授权直接成功，偏好会话被拦截，代理／策略／
  工具配置比较不变。4 项结果语义测试、7 项二进制参数拒绝、11 项启动器／
  执行器保护检查及默认第八阶段回归通过。真实取消／拒绝仍未验证。
- 第十阶段：5 项主机测试、835 组模拟 API 的 Go/Rust 精确对照（608 组失败）、
  7 项 CLI 拒绝、主机两种 feature 的 Clippy 和 Windows x64 全部 target 的
  Clippy／类型检查通过；未进行 Windows 链接或原生运行，未修改生产调用方。
- 第十一阶段：9 项验收门槛测试、4 项 CLI 拒绝和生成 Go 参考的 Windows
  amd64 交叉构建通过；原生验收工具准备完成，Windows 真实运行仍未验证。
- 第十二阶段：10 项网络测试、34/34 个 macOS 原生 TCP Go/Rust 对照通过；
  最终 58 项前端／IPC 测试、写入／恢复差分回归、类型／格式／Clippy 和桌面
  构建通过，四个真实配置路径指纹不变。虚拟时钟与真实端口证据分开，未测试
  外网代理协议或重新进行原生 GUI 验收。
- 第十五阶段：10 项工具层测试、13 项 Tauri 单元测试、70 项前端／IPC 测试、
  Go/Rust 隔离写入与双向恢复对照、格式／Clippy、Vue 类型及桌面构建通过。
  实际二进制的 11 个启动自检场景通过，包括缺失 HOME、非标准 npm、相对
  PATH、参数混用拒绝、迁移位置和 LaunchServices 精简 PATH；工具执行标记
  未产生，隔离配置和五个真实配置路径不变。本机为 macOS 27.2.1／arm64，
  临时产物仅以诊断模式启动，未进行原生 GUI 或分发验收。
- 第十六阶段：真实 Tauri app 包的正常、工具错误和同进程恢复状态均经原生
  辅助功能及窗口截图验证；6 项启动器参数拒绝检查通过。常规入口重新构建、
  13 项 Tauri 单元测试和 71 项前端／IPC 测试通过，无失败。五个真实配置路径
  和隔离 Git/npm 哨兵不变；没有执行真实代理写入或手动外网代理测试。
- 第十七阶段：独立 macOS arm64 debug app 构建及清单复验通过，真实副本
  3 项正常与 13 项拒绝检查通过；实际主程序 11 项诊断启动检查通过。
  共享打包准备器及其 6 项启动器拒绝检查通过，常规配置构建已恢复。
  Python 24 项、Tauri 13 项和前端／IPC 71 项测试，以及类型／格式／Clippy
  检查通过。本阶段没有 GUI、签名或分发验收，详见 [本地构建记录](rust-macos-build.md)。
- 第十八阶段：新增只读原生最小化状态探针，3 项固定启动器和 4 项实际二进制
  模式拒绝检查通过。真实包、示例及纯 AppKit 对照均未获得状态菜单交互或
  可确认的最小化状态，因此两项原生门槛仍保留。24 项 Python、13 项 Tauri、
  71 项前端／IPC 回归及常规构建通过；五个真实配置路径、磁盘网络代理字典和
  临时哨兵核对不变。详见 [原生交互复核](rust-macos-lifecycle.md#第十八阶段原生交互复核与最小化状态探针)。
- 第十九阶段：共享原生事务 20 个场景在 Debug／Release 下通过；实际二进制
  6 项参数拒绝、脚本 4 项拒绝及临时副本 8 项变异检出通过。冻结二进制没有
  真实 SC／Authorization 函数导入，Python 独立 plist 复核通过。原生 crate
  3 项、Python 24 项、Tauri 13 项和前端／IPC 71 项回归通过；五个真实配置
  路径和 8 个磁盘网络服务代理记录不变。详见 [原生事务检查](rust-native-transaction.md)。
- 第二十阶段：修复 Go/Rust 文件事务提交前缺少锁身份检查及 Go 清理误删外部锁，
  新增 Git/npm × 两实现 × 七场景的 28 项隔离契约回归，复现后验证原配置、无关范围、
  备份与外部锁保留。Go 全包 race／vet、真实工具读写差分、Rust／Tauri／前端 IPC
  回归及常规构建通过；五个真实配置路径和 8 个网络服务代理记录不变。
  本轮两个 HTTP/TCP 可选差分明确跳过。结果与竞争边界见 [CLI 事务锁归属](rust-cli-locks.md)。
- 第二十一阶段：Go 快照列表与恢复共用普通文件检查及描述符身份核对，对齐 Rust
  对符号链接的拒绝。外置有效快照的隔离差分与独立 Go 回归通过；Go 全包 race
  199 项及 vet、Rust 服务格式／Clippy／单元检查通过，两项可选 HTTP/TCP 差分
  明确跳过。Tauri 13 项、前端／真实 IPC 71 项、20 项合成原生事务及常规构建
  通过；五个真实配置路径和 8 个网络服务代理记录不变。范围与文件系统边界见
  [快照文件边界](rust-snapshot-files.md)。
- 第二十二阶段：隔离复现 FIFO 打开阻塞后，为 Rust 快照读取增加 `O_NONBLOCK`，
  保留 `O_NOFOLLOW` 和普通文件检查。Go 全包 race 213 项及 vet、Rust 服务检查、
  Tauri 13 项、前端／真实 IPC 72 项与常规构建通过；两项可选 HTTP/TCP 差分仍
  跳过。五个真实配置路径和 8 条网络代理记录不变，未重新进行原生 GUI 验收。
- 第二十三阶段：Go/macOS 使用与 Rust 相同的末级快照打开标志，修复检查后换成
  FIFO 的阻塞和回指原文件链接被接受的问题。7 项确定性替换场景、Go 全包 race
  221 个通过记录及 vet、Go/Rust 差分、macOS 应用构建与 Windows amd64 测试／应用
  交叉构建通过；两项可选 HTTP/TCP 差分仍跳过。五个配置路径和 8 条代理记录不变，
  未重新运行 Windows 原生、Tauri／前端或 GUI 验收。
- 第二十四阶段：Go/macOS 与 Rust 的列表、恢复及恢复前撤销快照改用已打开的
  `backups` 目录句柄，固定父目录替换复现不再读取外部目录；Rust 服务单元和
  Go/macOS 聚焦回归通过，Go Windows 目标编译通过。Windows 原生、完整 Go race、
  Tauri／前端和真实代理写入本阶段未重新执行。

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

# 第四阶段：Bun、Tauri ACL／接口、隔离配置及桌面编译
./desktop/scripts/check-tauri-readonly.sh

# 第五及第二十阶段：快照／写入／恢复与 CLI 锁归属，系统存储为合成实现
./desktop/scripts/check-rust-writes.sh

# 第六阶段：只准备临时原生应用；随后按清单启动、操作并正常退出
./desktop/scripts/prepare-tauri-native-check.sh readonly
# 还可分别准备 write / denied / backup-failure 模式

# 第七阶段：仅准备只读预检与原始快照，不运行真实系统写入
./desktop/scripts/prepare-rust-system-check.sh

# 第八阶段：原生授权错误注入与无交互查询，偏好会话／写入始终拦截
./desktop/scripts/check-rust-authorization.sh

# 第九阶段：仅准备显式授权入口，不申请权限、不写系统代理
./desktop/scripts/prepare-rust-authorization-prompt.sh
# 其输出的启动器默认只检查；request 是独立的一次性授权动作，详见记录

# 第十阶段：Windows 只读进程身份的主机模拟与目标类型检查
./desktop/scripts/check-rust-process.sh

# 第十一阶段：仅准备 Windows 原生验收参考；真正执行需要 Windows 的显式 run
python3 ./desktop/scripts/check-rust-process-windows.py prepare

# 第十二阶段：macOS TCP 端点与原 Go 的真实 loopback 对照
./desktop/scripts/check-rust-network.sh

# 第十三阶段：显式代理、本地 TLS、取消清理及原 5/8/10 秒期限
./desktop/scripts/check-rust-http.sh

# 第十四阶段：只准备菜单栏只读／忙时退出临时应用；执行输出的 launcher 后验收
./desktop/scripts/prepare-tauri-native-check.sh tray
./desktop/scripts/prepare-tauri-native-check.sh tray-busy
# Dock 普通退出专项；使用全新 busy／tray-busy／readonly／tray 清单，脚本自行启动
./desktop/scripts/prepare-tauri-native-check.sh busy
python3 ./desktop/scripts/check-tauri-dock.py '<输出 root>/manifest.json'

# 第十五阶段：实际二进制和临时 .app 的诊断启动自检，不启动 GUI 或执行代理写入
./desktop/scripts/check-tauri-startup.sh

# 第十六阶段：只准备真实打包的隔离只读应用，不打开窗口；随后使用输出的固定启动器验收
python3 ./desktop/scripts/prepare-tauri-packaged-check.py

# 第十七阶段：显式构建本地 arm64 debug app，不启动 GUI／签名／发布
PYTHONDONTWRITEBYTECODE=1 python3 ./desktop/scripts/build-rust-macos.py
# 只校验已有产物，不重新构建
PYTHONDONTWRITEBYTECODE=1 python3 ./desktop/scripts/build-rust-macos.py --verify '<manifest>'

# 第十八阶段：只准备只读菜单栏／原生最小化状态探针；不自动启动 GUI
PYTHONDONTWRITEBYTECODE=1 ./desktop/scripts/prepare-tauri-native-check.sh tray-minimize

# 第十九阶段：全部系统函数拦截的原生事务故障注入，不请求真实授权或写入
./desktop/scripts/check-rust-transaction.sh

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

第四阶段脚本还需要 Bun 1.3.14、Xcode 命令行工具及可用的 Rust 工具链。
它构建真实处理器与 ACL 的 MockRuntime 校准程序，再设置 `PROXYSTUDIO_TAURI_IPC`
运行前端集成测试；直接运行 `bun run test:contract` 未设置该变量时会明确跳过 IPC
集成测试。测试使用隔离 HOME、Git/npm 配置、后端数据目录和 npm 缓存／日志目录。
`custom-protocol` 构建启用内嵌资源，测试会核对当前前端入口及其引用的 JS/CSS 确实存在。

第五阶段脚本还构建只使用合成系统存储的 `proxy-service-check`，设置
`PROXYSTUDIO_RUST_SERVICE` 执行 Go/Rust 写入差分和双向恢复；没有设置该变量时普通
Go 测试会明确跳过这些检查。测试程序另要求 `PROXYSTUDIO_TEST_ROOT` 及隔离配置路径，
不会调用真实系统写入。此类有状态 IO 通过集成与差分验证，不冒充纯函数迁移工具的 gate。

第十五阶段启动自检需要 macOS、Bun、Cargo、Python 3 和 Xcode 命令行工具，
沿用已安装的前端依赖。脚本构建实际入口并保留私有临时 `.app` 和 JSON 证据；
该临时包只供 `--diagnose` 检查，不能据此启动其 GUI 或认定分发构建通过。
Python 检查器拒绝 `-O`／`PYTHONOPTIMIZE`，避免断言被关闭后产生错误的通过记录。

Windows 原生回归入口：

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\tests\Reliability.Tests.ps1
```

## 后续顺序与验收

1. 已完成：地址校验、终端命令生成、快照兼容性与字段结构纯策略，逐单元精确对照并保留 Go 参考。
2. 已完成：macOS 只读 Git/npm 的 Rust 路径／工具适配和真实工具隔离验证，保留 Node/npm 依赖；Windows 原生适配另行处理。
3. 已完成本地实现、接口／编译和原生隔离 GUI 验证：Tauri 2 接入现有 Vue，只读四命令与本地主窗口 ACL；保留 Go 构建入口，写入暂不切换。
4. 已实现并隔离验证：完整快照边界、macOS 事务写入、原生授权链接和恢复；原生窗口、隔离 Git/npm 及授权范围内的真实单服务开启／关闭／恢复已验收。第八阶段补齐原生故障注入和无写入查询，第九阶段补验生产参数的仅授权请求；真实交互授权取消／拒绝、活动网络变化、最低系统版本及分发等门槛仍保留，继续保持显式试点。
5. Windows 进程身份只读基础层已完成独立实现、主机模拟与目标类型检查；原生对照工具已准备，须在 Windows 10／11 上执行验收。通过后依次处理身份验证、进程树／审批、Job Object、流量、托盘、更新签名和发布链路。
6. 按用户要求暂缓 Windows 验收期间，继续 macOS 独立迁移：TCP 可达性及显式 HTTP 代理手动测试已接入。HTTP 检测的本地证据和边界见 [手动代理测试](rust-macos-http-probe.md)。
7. 第十四阶段已实现显式菜单栏试用与窗口生命周期，默认关闭行为保留；窗口隐藏、第二实例恢复且不提权、会话设置和关闭／Cmd+Q 在途保护已通过原生隔离验证。托盘菜单点击、最小化恢复和未接管的 OS 终止入口仍保留门槛，见 [窗口生命周期](rust-macos-lifecycle.md)。
8. 第十五阶段已完成 macOS 运行依赖路径诊断与临时 `.app` 的诊断启动自检，见 [启动自检](rust-macos-startup.md)。第十六阶段进一步通过真实 Tauri 包的只读 GUI 启动、工具错误及同进程恢复，见 [打包只读验收](rust-macos-packaged.md)。
9. 第十七阶段已整理独立 Rust macOS arm64 debug 构建入口与资源校验，复用共享 ICNS 和包结构检查；真实产物、清单复验与损坏拒绝路径通过。使用方式和验收边界见 [Rust macOS 本地构建](rust-macos-build.md)。
10. 第十八阶段已完成本机原生交互复核及只读状态探针补强；真实打包和纯 AppKit 对照也未获得可确认的状态菜单或最小化状态，因此两项门槛仍待可用 macOS 会话复验，不能计作通过。证据与探针入口见 [原生交互复核](rust-macos-lifecycle.md#第十八阶段原生交互复核与最小化状态探针)。
11. 第十九阶段已补齐授权后的共享原生事务故障注入及独立 plist 状态复核，覆盖失败后的控制流、资源清理和错误契约，见 [原生事务检查](rust-native-transaction.md)。该结果不能计作真实活动网络切换或部分应用失败验收。
12. 第二十阶段已复现并修复 CLI 事务锁替换后的错误提交及清理问题，以真实工具和隔离配置验证两端一致的保留行为，见 [CLI 事务锁归属](rust-cli-locks.md)。这不消除任意无锁写入的最终文件系统竞争。
13. 后续继续补齐菜单栏实际点击／状态渲染和真实最小化后的唤回证据；保留 Go/Wails 默认入口、显式试用和签名／发布关闭。Windows 原生门槛与 macOS 真实授权／最低版本／签名分发待办继续保留。
14. 第二十一阶段已统一 Go/Rust 快照符号链接的列表与恢复契约，并通过外置有效快照隔离差分；快照版本、范围和后端默认值保持不变，详见 [快照文件边界](rust-snapshot-files.md)。
15. 第二十二阶段已修复 Rust 对稳定 FIFO 快照的打开阻塞，补齐 Go/Rust 与 Tauri IPC 回归；同一用户的并发路径替换和其他文件系统等待仍有边界，详见 [命名管道拒绝](rust-snapshot-files.md#第二十二阶段命名管道拒绝与阻塞边界)。
16. 第二十三阶段已补齐 Go/macOS 末级文件检查后替换的拒绝与非阻塞打开，并保留非 macOS 路径和 Windows 原生门槛；父目录替换及原地修改仍有边界，详见 [Go 快照打开](rust-snapshot-files.md#第二十三阶段go-检查后文件替换与-macos-打开方式)。
17. 第二十四阶段已将 Go/macOS 与 Rust 的快照目录访问锚定到已打开目录句柄，并用父目录替换回归验证列表、恢复及撤销快照不会转向外部目录，详见 [备份目录句柄锚定](rust-snapshot-files.md#第二十四阶段备份目录句柄锚定)。
18. 2026-12-12 已修复 Dock 普通“退出”绕过在途守卫的问题；无托盘／托盘的忙态及空闲原生复验均通过。单实例隐藏唤回、第二实例携带写入参数后首实例界面及后端仍只读、真实打包入口的只读界面与工具错误同进程刷新恢复也取得新证据。自动化最小化探针未确认状态变化；用户手动确认最小化及 Dock 唤回同一窗口成功，并以截图确认 `PS` 菜单及状态文字、菜单项可见；菜单项点击行为、注销／关机等 OS 退出及其余原生门槛仍保留；最终真实配置不变、测试进程与 socket 清理通过，见 [Dock 修复复验](rust-macos-lifecycle.md#dock-退出修复与复验2026-12-12)。

只有对应原生验收与兼容性证据齐备后才切换默认实现。Go 参考和旧构建入口在此之前保留；
本阶段不将跨编译成功等同于原生验收；提交、推送、合并与发布是独立步骤，不由本地验证自动触发。
