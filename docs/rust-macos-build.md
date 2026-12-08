# 第十七阶段：独立 Rust macOS 本地构建与资源校验

## 范围与使用

2026-12-07，新增显式选择的 Rust `.app` 构建入口，供本机 macOS arm64
调试使用。沿用第十六阶段的 ICNS 生成流程，提取共享静态校验模块，供普通
Rust 构建和隔离验收准备器共同使用。没有修改生产 Rust／Go 业务逻辑或 IPC。

从仓库根目录执行：

```sh
export PATH="$HOME/.bun/bin:$HOME/.cargo/bin:$PATH"
PYTHONDONTWRITEBYTECODE=1 python3 ./desktop/scripts/build-rust-macos.py
```

需要 macOS arm64、Python 3.11+、Bun、Cargo、Xcode 命令行工具和已安装的
前端依赖。入口不安装依赖；当前开发包管理器仍为 Bun 1.3.14。运行时的
Git／Node／标准 npm 要求与原来的 Rust 入口相同。

构建成功后输出 JSON，其中 `manifest` 指向校验清单，`bundle` 指向冻结的
完整应用包。每次使用独立目录，不覆盖旧产物：

```text
desktop/build/bin/rust-macos/3.6.2-arm64-debug-<unique>/
  build.log
  build-result.json
  tauri.bundle.json
  appicon.icns
  ProxyStudio.iconset/
  ProxyStudio Rust Readonly.app/
```

`build/bin/` 已被 Git 忽略；私有输出目录权限为 0700，日志和清单为 0600。
构建失败保留目录与日志，不能留下 `build-result.json` 成功清单。

只检查已有产物时，使用构建输出的完整 manifest 路径：

```sh
PYTHONDONTWRITEBYTECODE=1 python3 ./desktop/scripts/build-rust-macos.py \
  --verify '/absolute/path/to/build-result.json'
```

`--verify` 不重新构建，也不启动包内程序；只读取清单、包文件，并调用
`plutil`、`lipo` 和 `otool`。可以把清单与其同目录的完整 `.app` 一起移动，
再从新位置校验。清单中的 `.app` 必须是同级目录名，不能包含外部路径。
未知参数、缩写参数、`--release` 和 `--enable-write` 均被拒绝。

这两个操作都不启动 GUI、不安装应用、不生成安装器、不显式签名或发布。
包沿用常规 `com.proxystudio.rust-readonly` 标识和默认窗口配置，不是第十六
阶段带独立标识、incognito 和临时 HOME 的隔离验收包。若需原生隔离验收，
继续使用 [打包只读验收准备器](rust-macos-packaged.md)。

应用本身默认只读，但真实主程序仍支持显式 `--enable-write`。本阶段没有
启用该参数，也没有授权或执行新的真实配置写入。

## 构建与校验契约

入口先核对前端 `package.json`、Tauri 配置和 Cargo 包版本一致，再由原图
生成临时 ICNS。仓库内图标原图与 `tauri.conf.json` 保持原样。实际命令为：

```sh
bun run tauri build --debug --ci --bundles app --features custom-protocol \
  --config '<output>/tauri.bundle.json' \
  --no-sign --no-binary-patching -- --locked
```

`beforeBuildCommand` 沿用已有的 Vue 类型检查和 Vite 构建。临时覆盖只启用
app bundle、设置生成的图标并关闭更新器产物；没有改变普通开发构建入口。
显式跳过打包签名不代表验证了 Mach-O 的签名状态或 Gatekeeper 信任。

复制 CLI 实际生成的 `.app` 后，共享模块核对：

- Info.plist 的标识、主程序名、两个版本字段和声明的最低系统版本。
- 主程序存在并有执行位，图标文件名不越界，ICNS 头和总长度有效。
- 主程序架构恰为 arm64；动态依赖只能是系统框架和 `/usr/lib/` 下的库。
  `@rpath`、Homebrew／其他外部库和规范化后越界的路径都被拒绝。
- 包内所有普通文件的相对路径、SHA-256、长度和权限；拒绝符号链接及
  非普通文件，复验时拒绝文件缺失、额外文件、内容或权限变化。

随后运行既有的 `packaged_context_contains_the_current_frontend_assets`
精确测试，要求确实执行一项并通过。零项、更多项、失败或执行错误均不能
产生成功清单。它检查共享生成上下文中的当前 HTML 及其引用的非空 JS/CSS；
结合本次实际 Tauri 构建，记录 dist 哈希。它不是从冻结主程序中独立解包
资源，也不替代 WebView／GUI 的实际启动验收。

成功清单记录实际构建命令、资源测试、包文件清单、动态库、架构、原图／
ICNS 与 dist 校验值，以及 debug、默认只读、未启动 GUI 和未验证分发状态。
写入后会重新读取清单并复验。哈希清单用于发现意外改动，不是数字签名；
不能证明来源真实性，也不能防止包和清单被同时替换。

## 本机验证与证据

本机 macOS 27.2.1／arm64 已完成真实 Tauri debug app 构建。包内共 3 个
普通文件：Info.plist、主程序和 ICNS；前端资源内嵌在主程序中。

- Python 共 24 项测试通过，其中 15 项为本阶段包／清单／命令入口测试，
  其余 9 项为既有 Windows 验收门槛测试，不代表 Windows 原生运行。
- 真实产物共 3 项通过检查：原包、移动后的副本、故障测试后恢复的副本。
- 对真实副本执行 7 项拒绝检查：资源内容变化、资源缺失、额外文件、权限
  改变、符号链接、版本不符及错误架构契约；另有 6 项实际 CLI 非法参数
  拒绝。原包完整文件清单复验不变。
- 新包实际主程序通过既有 11 项诊断启动检查，包括迁移位置和
  LaunchServices。只执行 `--diagnose`，不启动 GUI 或执行被诊断工具。

共享准备器已重新生成真实隔离 `.app`，包结构检查及两个启动器的 6 项
非法参数拒绝通过；临时配置哨兵不变，应用数据目录未创建。常规 Rust
无 bundle 构建已恢复。Vue 类型检查、Rust 格式检查／Clippy、13 项 Tauri
单元测试和 71 项前端／真实 IPC 测试均通过，无失败。没有重新执行第十六
阶段 GUI 操作，也不把旧截图计作本轮新验收。

本地证据入口（`/tmp` 文件可能被系统清理）：

```text
/tmp/proxystudio-stage17-build.json
/tmp/proxystudio-stage17-python.log
/tmp/proxystudio-stage17-artifact-checks.json
/tmp/proxystudio-stage17-startup.json
/tmp/proxystudio-stage17-prepare.json
/tmp/proxystudio-stage17-prepare-checks.json
/tmp/proxystudio-stage17-regression.log
/tmp/proxystudio-stage17-final-result.json
```

## 保留边界与后续顺序

原 Go/Wails 仍为默认实现，原 `desktop/scripts/build-macos.sh` 和
`desktop/build/bin/ProxyStudio.app` 不由新入口调用或覆盖。普通 Rust 构建的
回退方式仍为 `cd desktop/frontend && bun run build:tauri`，它恢复常规配置、
生成无 bundle 的调试主程序，不切换应用默认实现。

本阶段只验证本机 debug arm64 构建；不声称逐字节可重现、release、universal、
Intel 原生运行或 macOS 13 兼容性。`LSMinimumSystemVersion=13.0` 仅是配置
声明，不是最低系统运行证据。

下一步优先补齐 macOS 菜单栏实际点击／状态渲染与最小化唤回的隔离验收，
沿用原生验收应用和权限边界。Dock／OS 退出、真实授权取消／拒绝、活动
网络变化、macOS 13／其他机器、Windows 原生验收仍保留；Developer ID、
Gatekeeper、公证、更新器与分发须另行验证。没有提交、推送、PR 或发布。
