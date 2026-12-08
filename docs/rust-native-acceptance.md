# Rust/Tauri 原生隔离验收

## 范围与结论

2026-12-06，在 macOS 27.2.1 / Apple Silicon 上完成第六阶段的原生 WebKit
隔离验收。使用实际 Tauri 窗口、当前打包 Vue 资源、生产 IPC 处理器和权限配置，
并实际读回系统剪贴板及临时 Git/npm 配置。没有发现需要修改生产代码的新问题。

系统代理写入始终注入 `FixtureSystem`：plist 的准备、解析和比较使用原生框架，
写入只发生在内存中的 Wi-Fi / Ethernet 样本。真实系统仅在启动、正常退出时读取
代理字典并比较；每次完成的运行均报告 6 个服务的代理字典未变。此结论不等于
Rust 的真实授权、系统提交和网络生效已验收。

Go/Wails 继续作为应用默认入口；Tauri 默认只读，生产写入仍须显式传入
`--enable-write`。本阶段没有提交、推送、发布或切换默认实现。

## 可重复准备

从仓库根目录执行，需要 Bun、Cargo、Git、Node、标准 npm、Python 3 和 Xcode
命令行工具：

```sh
./desktop/scripts/prepare-tauri-native-check.sh readonly
```

该脚本只准备，不启动窗口：先检查和构建前端，再构建 `native_check` 示例，生成
独立临时 `.app`、配置和清单。`manifest.json` 给出 `bundle`、`launcher`、`root`、`data`、
Git/npm 路径、实际内置二进制的 SHA-256 和系统版本。每份 `.app` 冻结自己的
二进制副本，后续 Cargo 构建不会替换已经准备的验收程序。

| 模式 | 临时应用的行为 |
| --- | --- |
| `readonly` | 默认只读，仅 Git/npm 状态和终端命令复制 |
| `write` | 临时 Git/npm 真写入；系统代理仅写合成存储 |
| `denied` | 合成系统写入返回授权取消；其他范围按正常流程继续 |
| `backup-failure` | 让临时备份目录路径成为普通文件，验证备份失败先于写入 |
| `tray` | 只读并显式启用本次运行的菜单栏试用 |
| `tray-busy` | 菜单栏只读试用，额外保持 15 秒合成在途操作；不执行写入或授权 |

执行清单中的 `launcher` 启动对应应用，核对标题带“验收”；写入模式还必须带
“系统模拟”。不要将这份验收入口换成 `dev:tauri:write`，后者可调用真实系统写入。

第十四阶段将 `.app` 主执行文件改为冻结的 Mach-O 程序；外部启动器用
LaunchServices 传入隔离环境、必需的数据目录及模式参数。原先将 shell 包装器
放在 `.app` 主程序位置会导致本机托盘窗口高度为零，不能用于托盘验收。
不要直接双击当前生成的 `.app`：缺少数据目录参数时它会在创建应用前退出。
菜单栏、单实例和退出保护的证据及尚未完成的原生项目见
[第十四阶段记录](rust-macos-lifecycle.md)。

启动器以独立环境运行，HOME、Git/npm 用户配置、全局 npm 配置、缓存、日志和数据
目录均落在私有临时根内。Git/npm 样本保留无关的用户名和 registry 哨兵字段。
WebKit 使用独立的临时浏览上下文，不复用生产 localStorage。

使用正常退出（Cmd+Q）生成私有 `native-result.json`，检查
`realSystemUnchanged: true`、无回读错误，以及合成写入次数和服务序列。强制终止
不会生成该报告，不能当作退出核对通过。若要重开同一份应用，先将上次报告另存；
报告采用独占创建，不覆盖已有文件。合成系统状态每次启动重新初始化，Git/npm
文件和已保存的地址、网络服务选择则会保留。

## 已执行的原生场景

| 场景 | 观察与独立回读 |
| --- | --- |
| 只读入口 | 真实窗口显示只读版本，写控件禁用，不显示系统服务选择及备份入口；Git/npm 字节、权限和数据目录不变 |
| 命令复制 | 实际点击复制后，系统剪贴板的 301 字节与 Rust `terminal_command` 输出完全一致 |
| Git/npm 分别开启 | 两份临时配置均落盘；各自先生成只包含自身范围的 0600 快照；无关字段保留 |
| 恢复确认取消 | 取消 Git 恢复后，两份配置与备份数均不变 |
| Git-only 恢复 | Git 恢复为关闭，已开启的 npm 保持原状；恢复自身也先备份 Git |
| 地址校验与保存 | `invalid;never-execute` 被拒绝且没有写设置或新增备份；`localhost:7890` 保存后仅重新应用当时开启的 npm，Git 仍关闭 |
| 网络服务选择 | Wi-Fi 开启后选择 Ethernet，仅保存选择并读取其关闭状态，没有新增代理写入；再独立开启 Ethernet |
| 按原服务恢复 | 当前选择 Ethernet 时，确认框明确显示恢复目标 `macOS · Wi-Fi`；恢复后 Wi-Fi 关闭而 Ethernet 保持开启 |
| 提示条撤销 | Git 再次开启后，通过真实“撤销”及“确认撤销”恢复操作前状态，npm 保持开启 |
| 正常退出与重开 | HTTP 地址、Ethernet 选择及 npm 文件状态保留；模拟系统按测试约定重新初始化 |
| 模拟授权取消 | 主开关的 system + Git 操作先备份；系统失败而 Git 成功，界面明确显示“未完成”并保留撤销，不误报全部成功 |
| 备份失败 | 界面显示“备份失败，未修改任何设置”；Git/npm 保持初始字节，系统写入尝试为 0 |

完整写入运行共生成 9 份范围快照；合成系统写入序列严格为
`wifi-id → ethernet-id → wifi-id`，三次尝试。解码最终原生 plist 确认 Wi-Fi 的
HTTP/HTTPS/SOCKS 均关闭，Ethernet 保留 `localhost:7890` 及 SOCKS 配置。
模拟授权取消运行的系统尝试为 1、成功写入为 0；备份失败运行均为 0。

自动输入最初受到中文输入法影响，已改用原生粘贴并在每次操作后核对 AX 字段的
精确值；错误的输入和等待条件没有被计入通过证据，也没有当作应用缺陷。

## 控制方式与本机证据

原生控制工具持续返回 `ScreenCaptureKit.SCStreamErrorDomain Code=-3812`，重连
和重置均未恢复。用户明确授权仅对临时验收应用改用 macOS 原生辅助功能与截图。
随后使用 AXUIElement / System Events 进行实际操作，`screencapture` 捕捉窗口，
`pbpaste` 回读剪贴板；没有通过网页脚本伪造操作或替换 IPC 返回值。临时控制助手
拒绝操作 bundle ID 不以 `com.proxystudio.native-check.` 开头的应用。

本机证据位于临时目录，可能随系统清理失效。共同父目录为：

```text
/private/var/folders/vz/qx4r0j_d78l9g2wfzgwbspmm0000gn/T/
```

| 子目录 | 主要证据 |
| --- | --- |
| `proxystudio-native-9zjfx4ls` | `clipboard-check.json`、`readonly.png`、`native-result.json` |
| `proxystudio-native-eyt96jq5` | `restore-wifi.png`、9 份快照、最终配置、`native-result-write.json`；重开核对为 `native-result.json` |
| `proxystudio-native-7zu2u_hs` | 模拟授权取消的 `ui-result.json`、`failure.png`、`native-result.json` |
| `proxystudio-native-37xw0rku` | 备份失败的 `ui-result.json`、`failure.png`、`native-result.json` |
| `proxystudio-native-x4bksnk7` | 冻结二进制的 `guard-check.json`、`ui-smoke.json`、`readonly-frozen.png`、`native-result.json` |

早期准备器引用共享 Cargo 输出，后续构建可改变该路径的二进制哈希；上述历史
清单哈希仅表示准备时产物，不用作后续启动的精确二进制身份证明。最终准备器已改为
将二进制复制到独立 `.app` 中，并补验该冻结副本的启动与退出。

## 回归与剩余门槛

`check-tauri-readonly.sh` 负责 Bun 冻结安装、Vue 类型检查、构建、Rust 格式、
全部 target 的 Clippy、Tauri 单元测试、真实处理器的 MockRuntime IPC 集成和
arm64 debug 构建。它不负责点击原生窗口，不能单独证明本页的 GUI 场景。
本阶段完整执行该脚本通过：56 项前端／IPC 测试通过、无跳过，5 项 Tauri 单元
测试通过；冻结安装、类型检查、格式、Clippy 和 arm64 debug 构建均通过。
本阶段没有修改 Go 生产代码，未重复上一阶段的完整 Go/Windows 构建矩阵。

验收示例在打开窗口前拒绝缺失隔离根、数据越界、Git 配置越界及非法启动参数。
共 6 项示例拒绝检查通过；准备器还拒绝未知模式和多余参数。检查不修改配置，
不需要真实系统授权。生产的 normal/build 依赖树确认未启用 `test-support`；
新脚本语法及全部改动的空白检查通过。

第七阶段后来经用户明确授权，补验了 inactive Thunderbolt Bridge 的真实提交、
应用和原配置恢复。真实 macOS 授权取消/拒绝、活动网络服务变化与冲突、macOS 13 实机兼容、
Developer ID 签名、公证、分发和 Windows 原生 Rust 适配仍未完成。
这些门槛通过前继续保留 Go 回退与显式试点，不据本次合成写入结果切换默认实现。
第七阶段的授权范围与独立核对见 [真实系统验收记录](rust-system-acceptance.md)。
第八阶段另补原生授权故障注入和无写入 Security 查询，复用生产原生桥接与 Rust
FFI，但没有请求真实交互弹窗；不能与本页的模拟 GUI 反馈一起认定真实授权取消
已通过。详见 [原生授权边界检查](rust-authorization-acceptance.md)。
第九阶段独立的仅授权入口已请求生产 flags=3，成功后被会话拦截；它没有新增
原生窗口操作或取消证据，见 [生产参数授权验收](rust-authorization-prompt.md)。
