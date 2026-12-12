# Rust macOS 打包只读 GUI 验收

## 第十六阶段范围

2026-12-07，在 `dev_safety_rust` 继续 macOS 迁移。本阶段使用真实 Tauri CLI
生成 `.app`，验证默认只读主入口的 GUI 启动、依赖错误展示和刷新恢复。
应用默认仍为 Go/Wails，Windows 原生验收继续暂缓。

现有 Rust 仪表盘已经通过 scope 的 `readable`／`error`／`values` 返回工具错误，
Vue 也已有错误卡片、部分状态无法读取提示和刷新入口。本阶段复用该契约，
只增加打包验收准备器与一项真实处理器／前端解析器的回归测试；没有修改生产
Rust／Go 实现、IPC 字段、权限或界面布局。

## 准备和隔离

从仓库根目录执行：

```sh
python3 ./desktop/scripts/prepare-tauri-packaged-check.py
```

需要 macOS、Bun、Cargo、Python 3、Xcode 命令行工具及已安装的前端依赖。
准备器不安装依赖，不打开应用，只输出 manifest、应用包和两个启动器的位置。
本机正常场景还依赖路径解析器能定位已有的 Git、Node 和标准 npm。

准备器的构建和隔离规则：

- 通过 `tauri build --debug --bundles app --features custom-protocol` 构建真实
  `proxystudio-readonly` 主程序和内嵌资源，不使用 native_check 示例或 MockRuntime。
- 使用临时配置覆盖编译标识、product name、窗口标题和 incognito 选项。
  编译标识与 Info.plist 标识一致，避免生产单实例空间和 WebView profile 复用。
  没有修改仓库的 `tauri.conf.json`。
- 显式传入 `--no-sign --no-binary-patching`，不执行签名和二进制包类型修补，
  不生成更新器签名产物。该 debug 包不是已签名／公证的分发包。
- 将 CLI 实际生成的完整 `.app` 冻结到权限为 0700 的临时目录，记录主程序
  SHA-256、包标识、架构、图标来源和构建命令，避免后续构建改变验收产物。
- 两个启动器均只传 `--data-dir`，不转发调用者参数；每个场景使用独立的
  HOME、Git/npm 配置、npm 缓存／日志和不存在的应用数据目录。

**仅通过输出的固定启动器启动验收包。** 真实主程序保留生产参数解析能力；
不能通过双击或另加 `--enable-write` 来替代本页只读验收路径。
本机分别尝试向两个启动器传入写入、托盘及其他数据目录参数，共 6 项拒绝
检查通过，均在启动应用前返回退出码 2。

## 实际打包发现与处理

此前常规配置仅列出 `desktop/build/appicon.png`。该图为有效 1024×1024 RGBA
PNG，但首次真实 app 打包返回 `Failed to create app icon: No matching IconType`。
编译通过没有覆盖这个打包问题，失败日志未作为通过证据。

准备器使用 macOS 自带 `sips` 和 `iconutil`，由现有原图生成标准尺寸 iconset
及临时 ICNS，再与原 PNG 一起传给临时构建配置；实际 app 打包随后通过。
原图和默认构建配置保持原样。该处理属于本阶段验收构建，不代表常规 Rust
macOS 打包入口已经整理完成。
第十七阶段随后把 ICNS 生成和静态包检查提取为共享模块，并增加独立的本地
构建／复验入口，详见 [Rust macOS 本地构建](rust-macos-build.md)。

## 原生验收结果

本机为 macOS 27.2.1／arm64。沿用此前仅对临时验收应用授权的 macOS 原生
辅助功能与截图工具，经 LaunchServices 启动准备好的真实 `.app`：

| 场景 | 实际观察 |
| --- | --- |
| 正常工具，精简 GUI PATH | 真实 WebKit 窗口显示 `v3.6.2-rust-readonly`、只读提示及无代理配置状态；Git/npm 操作均禁用 |
| 隔离编译标识 | 运行中的 bundle identifier 与 manifest 一致，观察到临时标识对应的单实例 socket |
| Git 工具失败 | 临时 Git 返回 74，卡片显示退出码；其合成 stdout／stderr 未出现在 GUI 或应用日志中 |
| 非标准 npm | 卡片显示标准 npm 的安装提示，完整折行；对应包装脚本执行标记不存在 |
| 同进程恢复 | 仅移除临时故障工具并点击原生可访问的刷新按钮，同一 PID 恢复正常状态，仍为只读 |
| 正常关闭 | 两次应用均经原生关闭按钮退出，最终无验收进程或临时单实例 socket 残留 |

正常、错误和恢复三个状态均保存并检查了真实窗口截图及辅助功能快照。
第一次窗口截图因系统报告的窗口几何与辅助功能信息不一致而失败；仅将临时
窗口定位到 `(100,100)`、维持 1080×780 大小后成功截图，没有更改其他窗口。
失败的截图尝试没有计为通过证据。

错误场景使用本地夹具：Git 程序执行失败、npm 包装格式不受支持。没有通过
改动系统 PATH 目录、卸载 Node/npm 或更改用户安装来制造缺失依赖；也没有
据这两个场景宣称覆盖所有安装／架构／版本故障。

隔离 Git/npm 哨兵的内容和权限不变，应用数据目录未创建。五个真实配置路径
（Git 两个候选、npm、应用设置及偏好）的存在状态、SHA-256 和权限独立比较
不变。没有执行真实代理写入，也未点击会访问固定外部目标的手动代理测试；
已有的 loopback TCP 可达性读取仍正常运行，不将它当作代理协议可用证据。

## 回归和证据

常规构建产物已重新构建，退出临时验收配置。13 项 Tauri 单元测试和 71 项
前端／IPC 测试全部通过，无失败。新增用例使用真实 Rust 处理器及既有前端
解析器，验证两项工具错误、原始输出脱敏、npm 包装器不执行、恢复后错误清除，
并核对配置树与应用数据目录不变。MockRuntime 契约结果与原生 GUI 证据分别记录。

生产 Rust／Go 适配器本轮没有改动；本轮没有重复第十五阶段完整的 Go/Rust
写入恢复差分矩阵，不将上轮结果计作本轮新执行的检查。

本地证据入口（临时文件可能被清理）：

```text
/tmp/proxystudio-stage16-prepare.json
/tmp/proxystudio-stage16-native-record-path.txt
/tmp/proxystudio-stage16-contract.log
/tmp/proxystudio-stage16-regression-final.log
/tmp/proxystudio-stage16-final-result.json
```

manifest 指向完整构建日志、冻结主程序和两个场景；native-result 指向实际截图、
辅助功能快照和同进程恢复结果。验收应用已经退出，不保留后台服务。

## 后续边界

独立 Rust macOS 本地构建与资源校验已由第十七阶段补齐，见
[本地构建入口](rust-macos-build.md)。后续继续保留 Go/Wails 默认入口、显式
试用和签名／发布关闭。

以上为第十六阶段记录。2026-12-12 已补验 Dock 普通退出、修复后的打包只读启动、
工具错误展示和同进程刷新恢复。恢复检查复用哈希一致的冻结包，刷新前后 PID 均为
90349，错误清除且只读状态保留；正常退出、隔离夹具、真实配置及 socket 清理通过。
初次屏幕捕获失败记录保留，后续通过证据位于
`.diagnostics/dock-fix-20261212/followup/packaged-recovery-result.json`，
详见 [Dock 修复复验](rust-macos-lifecycle.md#dock-退出修复与复验2026-12-12)。
用户在隔离实例运行期间提供的[截图](../.diagnostics/dock-fix-20261212/native-recheck/caller-visible-menu.png)
已确认 `PS` 菜单可打开并显示状态文字和两个菜单项；用户也确认最小化后可从
Dock 唤回同一窗口。两个菜单项点击行为、OS 退出、真实授权取消／拒绝、
活动网络切换、macOS 13、其他机器及 Windows 原生验收仍保留。
Developer ID、Gatekeeper、公证、更新器和分发不属于本阶段通过结论。
没有执行提交、推送、PR 或发布。
