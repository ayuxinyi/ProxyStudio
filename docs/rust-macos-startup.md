# Rust macOS 运行依赖诊断与启动自检

## 第十五阶段范围

2026-12-07，在 `dev_safety_rust` 继续 macOS 渐进迁移。新增真实桌面入口的
`--diagnose`，以及冻结二进制的临时 `.app` 启动检查。应用默认仍为 Go/Wails，
Windows 原生验收继续暂缓。

本阶段只验证依赖路径解析及诊断入口启动。诊断在读取 HOME、初始化应用数据、
Tauri 和单实例插件之前返回，不创建窗口、不唤回既有实例、不申请系统修改权限。
没有新增前端 IPC、ACL 或配置字段。

## 命令、报告和退出码

对已构建的实际二进制运行：

```sh
./desktop/frontend/src-tauri/target/debug/proxystudio-readonly --diagnose
```

这个路径对应默认 Cargo target 目录；使用自定义 target 目录时应采用构建输出
报告的二进制路径。`--diagnose` 必须是唯一参数，不能与 `--data-dir`、
`--enable-write`、`--enable-tray`、重复诊断或其他参数混用。

| 退出码 | 含义 |
| --- | --- |
| `0` | Git、Node 和标准 npm 的依赖路径均解析成功 |
| `1` | 至少一项路径解析失败，或诊断结果无法写入 stdout |
| `2` | 诊断与其他参数混用；stderr 输出错误，不输出 JSON |

正常诊断向 stdout 写一行 JSON。无效参数或 stdout 写入失败时错误写到 stderr。
报告契约如下：

| 字段 | 含义 |
| --- | --- |
| `schemaVersion` | 当前为整数 `1` |
| `application`／`version` | 应用名与编译时版本，不调用外部版本命令 |
| `platform`／`architecture` | `darwin` 与 Rust 编译目标；本机为 `aarch64` |
| `checkKind` | 固定为 `pathsOnly` |
| `dependencies.allResolved` | 三项工具的 `resolved` 是否全部为 true |
| `dependencies.tools.git`／`node` | 各含 `resolved`、`path`、`error` |
| `dependencies.tools.npm` | 同上，另含 `nodePath` 和 `iniModule` |

解析成功时路径为绝对路径，`error` 为 null。失败时 `resolved` 为 false、
路径字段为 null，并提供错误文字；npm 失败时其三个路径字段均为 null。
不能编码为 UTF-8 的工具路径返回诊断错误，不使 JSON 序列化崩溃。

`resolved=true` 只说明定位检查通过。候选程序要满足已有的文件／可执行位检查，
但没有实际运行，因此不保证版本、架构、解释器、执行权限策略或功能可用。
`iniModule` 只核对关联路径存在，不验证 Node 能否加载或解析它。

## 路径与配置边界

诊断和原有读写适配器共用 `ToolResolver`：

1. 按当前进程 PATH 顺序搜索，成功的绝对候选解析符号链接。
2. 若先命中相对 PATH 的可执行文件，按已有 Go ErrDot 契约停止 PATH 搜索，
   改用固定兜底目录，不继续选择后面的 PATH 候选。
3. 兜底顺序保持 `/opt/homebrew/bin`、`/usr/local/bin`、`/usr/bin`，然后是
   绝对 HOME 下的 `.local/bin`。缺失或相对 HOME 不参与该兜底，避免当前目录搜索。
4. npm 必须解析到标准 `npm-cli.js`，同时找到 Node 及该安装下的
   `node_modules/ini` 路径；不运行任意 npm 包装脚本来推断安装位置。

不读取 shell 初始化文件、不搜索版本管理器私有目录、不自动安装工具，也不读取
Git/npm 配置内容或代理值。报告只包含工具安装路径及解析结果。

开发安装、检查和构建仍使用 Bun；管理 npm 代理配置仍遵循现有标准 Node/npm
契约。本阶段没有将 npm 运行时替换为 Bun，也没有更改已有配置读写语义。

## 临时应用和复验

从仓库根目录执行：

```sh
# 格式、Clippy、单元测试、隔离 Go/Rust 写入与恢复、前端 IPC 和桌面构建
./desktop/scripts/check-rust-writes.sh

# Vue 类型／资源构建、实际二进制构建、11 个诊断启动场景
./desktop/scripts/check-tauri-startup.sh
```

需要 macOS、Bun、Cargo、Python 3、Xcode 命令行工具及已安装的前端依赖。
完整写入回归另需可用的 Go 工具链，并按冻结锁文件安装前端依赖；启动自检
沿用已安装依赖，没有安装或显式签名步骤。
Python 检查器在开启 `-O`／`PYTHONOPTIMIZE` 时拒绝执行，避免关闭断言后生成
不可信的通过记录。

启动检查构建启用 `custom-protocol` 内嵌资源的实际 `proxystudio-readonly`
arm64 debug 二进制，不以 MockRuntime 或原生验收示例代替。检查器将二进制
冻结到私有临时目录，建立真实 Mach-O `CFBundleExecutable`、临时唯一
`CFBundleIdentifier` 和合法 Info.plist，并核对拷贝前后 SHA-256。

**该临时包只允许以 `--diagnose` 启动。** 临时 Info.plist 标识不改变二进制内嵌
的生产 Tauri 标识；诊断提前返回才保证不会进入生产单实例和 GUI 初始化。
后续只读 GUI 验收必须另建隔离标识及配置，不能直接去掉此包的诊断参数。

11 个实际产物场景包括：带中文／空格的标准工具路径、缺失 HOME、非标准 npm、
相对 PATH 遮蔽、四组不兼容参数、冻结二进制迁移启动，以及经 LaunchServices
分别使用夹具 PATH 和 `/usr/bin:/bin:/usr/sbin:/sbin` 启动。
LaunchServices 的成功仅表示 `open` 启动命令成功；检查器另解析子进程报告，
不将 `open` 的退出码当作诊断进程的退出码。

## 本机结果与剩余门槛

本机 macOS 27.2.1／arm64 上，11 个启动场景通过。精简 PATH 的实际报告解析到
本机已安装的 Git、Node、标准 npm 和关联 ini；这不保证其他机器也有这些依赖。
`plutil`、`lipo` 和 `otool -L` 检查通过，冻结产物包含 arm64，记录到的 16 项
链接依赖均位于系统 Framework／`/usr/lib`，不含构建机专属 dylib 路径。
它们不覆盖运行期外部命令、动态加载或其他机器的兼容性。

夹具工具若被执行会生成标记，全部检查结束后标记未产生。隔离 Git/npm 哨兵
内容及权限不变，应用数据目录未创建。真实 Git 的两个候选路径、npm、应用
设置和偏好共五个路径的存在状态、SHA-256 与权限独立比较不变。

完整回归通过：10 项工具层测试、13 项 Tauri 单元测试、70 项前端／IPC 测试，
以及 Go/Rust 隔离写入和 v4 快照双向恢复、格式／Clippy、Vue 类型、前端资源
和实际桌面二进制构建。本轮 Go 临时工具链源码缺失，使用上阶段保留的本地
压缩包在新临时目录恢复后，以命令级环境变量和独立缓存完成检查；没有修改
全局 Go 配置或项目依赖。

本地日志与私有证据可由以下位置查找，临时文件可能被清理：

```text
/tmp/proxystudio-stage15-regression-final.log
/tmp/proxystudio-stage15-startup-final.log
/tmp/proxystudio-stage15-startup-record-path.txt
/tmp/proxystudio-stage15-final-result.json
```

启动自检未启动 GUI，也未验证依赖版本／功能。没有执行显式签名命令、
Gatekeeper、公证或分发验收；Info.plist 声明的 macOS 13.0 不能代替最低版本
实机验证。本次产物也不能作为 universal 构建证据。

第十四阶段的真实菜单栏点击／状态渲染、最小化恢复、Dock／OS 终止路径继续
保留，见 [窗口生命周期](rust-macos-lifecycle.md)。Windows 原生验收、真实授权
取消／拒绝、活动网络切换／冲突、最低系统和签名分发仍是独立门槛。

下一步是在隔离标识及配置下处理实际打包只读 GUI 启动和依赖失败反馈，保持
写入关闭；本阶段不切换默认后端，也不触发提交、推送、PR 或发布。

后续第十六阶段已补齐隔离的真实 Tauri 包只读 GUI 启动和依赖恢复验证，见
[macOS 打包只读验收](rust-macos-packaged.md)。本页临时诊断包的使用限制保持不变。
