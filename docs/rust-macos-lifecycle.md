# Rust macOS 菜单栏与窗口生命周期

## 第十四阶段范围

2026-12-06，在 `dev_safety_rust` 继续 macOS 迁移，Windows 原生验收按用户要求暂缓。
现有 Go/macOS 入口没有托盘，也没有关闭转托盘的行为；Windows 的实现不能直接
作为 macOS 的既有契约。因此 Rust 默认仍为关闭窗口即退出，新增能力只作显式试用，
不修改 Go/Wails 默认入口、真实代理、持久偏好、更新或发布链路。

在 `desktop/frontend` 中可显式选择：

```sh
bun run tauri dev -- --enable-tray
# 只有确实要启用原有写入试用时才额外传 --enable-write；它不是托盘依赖。
```

## 契约与退出边界

- `--enable-tray` 创建本次运行的原生菜单栏项 `PS`。只有实际创建成功后，才注册
  本地主窗口的托盘 IPC 权限并报告 `tray=true`。这表示资源已创建，不能据此断言
  系统一定显示该项、用户一定能点击；原生交互需要单独验收。创建失败会中止启动，
  不会先隐藏窗口再假定托盘可用。
- 菜单包含禁用的界面配置状态、显示窗口和退出。状态明确标为“界面配置状态”，
  不把界面开关等同于真实网络生效；托盘没有代理写入命令。
- 本次试用默认开启“关闭窗口后留在菜单栏”。可在“关于与设置”中修改，仅存于
  内存，不创建或修改 `ui_prefs.json`，重新启动恢复默认。前端先读取确认值，保存
  失败回滚；读取失败不发送猜测的默认值。自动更新始终为 false，后端拒绝开启。
- 保存设置、应用配置和恢复持有操作守卫，直到实际异步任务结束。IPC 等待方取消
  也不提前释放守卫。计数和退出决策受同一互斥锁保护；退出开始后拒绝新的修改。
- 有操作在途时，关闭按钮及接管的应用菜单／Cmd+Q 会保留并显示窗口，标题提示
  等待；操作结束后恢复标题，用户可再次退出。托盘退出走同一 `app.exit()` 路径。
  不进行强制中断，也不在后台完成后自动退出。
- 原生验收发现 Tauri/muda 的预定义 macOS Quit 直接调用 AppKit `terminate:`，
  没有经过可阻止的 Tauri `ExitRequested`。现保留默认菜单，只将其最终 Quit 项
  替换为自定义 Cmd+Q 项，统一经过上述守卫；不重新设计其他原生菜单。
- 该保护覆盖应用接管的关闭和菜单退出路径。Dock 原生终止、注销／系统关机及
  强制终止不在本阶段已验证的保护范围内；不能宣传为任意退出都等待事务完成。
  文件事务锁、原子替换、快照和恢复边界仍须独立成立。

单实例只用于桌面窗口唤回：再次启动会显示并取消最小化首实例，不转发第二实例
的参数或工作目录，不改变首实例的数据目录／写入权限。测试应用使用独立 bundle
identifier 和 socket，避免唤回真实入口。`tauri-plugin-single-instance` 2.5.5
在 macOS 使用 `/tmp` 下按 identifier 命名的 socket，存在启动竞争和绑定失败等
边界；它不是跨用户安全边界、事务锁或无竞争的互斥保证。不同数据目录也不自动
得到不同的单实例空间，配置写入仍依赖服务层原有锁。

## 本地验证与原生证据

```sh
./desktop/scripts/check-rust-writes.sh
./desktop/scripts/prepare-tauri-native-check.sh readonly
./desktop/scripts/prepare-tauri-native-check.sh tray
./desktop/scripts/prepare-tauri-native-check.sh tray-busy
```

准备器只创建临时应用。执行输出清单的 `launcher`，由 LaunchServices 直接启动
冻结的 Mach-O 文件，并传入隔离 HOME、Git/npm、数据目录及模式参数；不要直接
双击 `.app`。原先用 shell 作为 `.app` 主程序的准备方式在本机让托盘窗口保持
零高度，已修正准备器。该发现属于验收启动方式，不是修改用户系统菜单栏设置。
`tray-busy` 仅用真实生命周期守卫保持 15 秒的合成任务，不进行写入或授权。

自动验证包括 12 项 Tauri 单元／IPC 检查和完整 70 项前端／IPC 测试，另有
隔离 Go/Rust 写入／恢复对照、Vue 类型、Rust 格式、Clippy 和 macOS 桌面构建。
新增测试覆盖默认关闭、托盘就绪门控、多任务守卫、等待方取消、偏好严格类型、
本地主窗口 ACL、失败回滚和只读／写入能力独立。MockRuntime 测试手动标记会话
就绪后检查权限，不创建原生托盘，也不充当原生交互或 rust-anything 纯函数 gate。

本机原生测试使用 macOS 27.2.1 / Apple Silicon、真实 WebKit／IPC 及隔离配置。
沿用用户仅对临时验收应用授权的 macOS 原生辅助功能与截图方式：

| 场景 | 已观察结果 |
| --- | --- |
| 默认只读关闭 | 没有托盘能力，关闭窗口后正常退出 |
| 试用关闭与重开 | 关闭后窗口数为 0，进程保留；第二次启动恢复同一 PID 的窗口 |
| 第二实例携带 `--enable-write` | 只保留首实例，界面仍为只读，不升级权限 |
| 本次关闭设置 | 原生勾选框从 1 改为 0；关闭后退出，报告偏好为 false；没有偏好文件 |
| 再次启动／显式退出 | 新会话勾选框恢复为 1；Cmd+Q 正常退出，不转为隐藏 |
| 合成在途任务 | 关闭和 Cmd+Q 均保留窗口并显示等待标题；15 秒任务完成后标题恢复，再次 Cmd+Q 正常退出 |

初次忙时验证复现了默认 Quit 提前退出，未计入通过证据；修复后以新冻结产物重新
运行专项，确认两次阻止均发生于任务完成前，最终退出发生于任务完成后。没有
将“关闭被阻止”推断为“Cmd+Q 同样被阻止”。

每次正常退出报告均核对本机 6 个网络服务代理字典未变，合成系统写入尝试为 0。
真实 Git 两个路径、npm、应用设置和偏好共五个路径的存在状态、指纹与权限独立
比较；临时 Git/npm 哨兵及权限保留。不重复第七阶段的真实 Thunderbolt 写入。

尚未计入原生通过的项目：

- 当前宿主没有向测试应用暴露可操作的状态栏菜单项；创建后的原生托盘矩形有
  正常尺寸，但未取得实际点击“显示／退出”和状态文本渲染的证据。不调整用户
  其他菜单栏项目或配置来凑验收。
- 原生最小化尝试未得到可确认的最小化状态，因此未将已实现的 `unminimize`
  计为原生通过；已验证的是隐藏窗口后的第二实例恢复。
- Dock／OS 退出、真实授权取消／拒绝、活动网络切换、macOS 13、Windows 10/11、
  签名公证及分发仍为独立门槛。菜单栏保持显式试用，不增加自动更新或默认切换。

本机日志与证据（临时文件可能被清理）：

```text
/tmp/proxystudio-stage14-regression-final.log
/tmp/proxystudio-stage14-native-manifests.json
/tmp/proxystudio-stage14-native-evidence.json
/tmp/proxystudio-stage14-final-result.json
```

第十五至十七阶段已补齐 [运行依赖诊断](rust-macos-startup.md)、
[真实打包只读验收](rust-macos-packaged.md) 和 [独立本地构建](rust-macos-build.md)。
第十八阶段的本机交互复核见下节；提交、推送、PR、签名、发布以及默认切换仍为独立动作。

## 第十八阶段：原生交互复核与最小化状态探针

2026-12-07，在同一 macOS 27.2.1／arm64 会话中重新检查第十四阶段保留的
状态菜单交互和最小化恢复。**两项原生门槛本轮仍未闭环，不能标为通过。**
没有因此修改用户菜单栏项目、窗口管理设置、真实代理或默认实现。

### 观察结果与归因边界

本轮分别使用新的隔离 `native_check` 应用、上阶段冻结的真实 Tauri `.app`
及不依赖 Tauri／项目代理逻辑的最小 AppKit 对照程序：

- 两个项目应用都有真实 WebKit 窗口，原生应用菜单可以操作。菜单栏资源创建
  成功且延迟报告了非零矩形，但辅助功能没有提供可操作的状态菜单，
  `AXExtrasMenuBar` 为 missing value。矩形对应的截图没有显示可确认的 `PS`
  项，因此没有继续凭坐标尝试菜单点击，也没有把应用菜单的退出当作托盘退出。
- 原生窗口的最小化按钮、可写 `AXMinimized` 属性和真实打包应用的 Window →
  Minimize 均未留下 `AXMinimized=true` 的可观察状态。原生窗口 API 探针随后
  得到一次 `minimize()` 成功返回，但 40 次采样中 `is_minimized()` 始终为 false。
  因未出现真实最小化，探针没有启动第二实例，也不将普通显示窗口当作恢复通过。
- 最小 AppKit 对照窗口的 style mask 包含 `miniaturizable`，直接调用
  `NSWindow.miniaturize(nil)` 后的即时与延迟状态也都为 false；其
  `AXExtrasMenuBar` 同样缺失。该对照自动移除临时状态项并退出。

这说明同一会话中不只项目出现该现象，尚不能据此认定是项目缺陷；同样不能
排除其他 macOS 会话中的项目问题。当前证据只支持保留宿主交互门槛，不支持
调整系统设置、改写生产窗口行为或宣布菜单栏／最小化恢复验收成功。

### 可复用的只读探针

新增验收模式，仅构建临时示例应用，不改变生产入口：

```sh
export PATH="$HOME/.bun/bin:$HOME/.cargo/bin:$PATH"
PYTHONDONTWRITEBYTECODE=1 ./desktop/scripts/prepare-tauri-native-check.sh tray-minimize
```

准备器本身不启动 GUI。执行其输出的 `launcher` 后，应用默认只读并启用
菜单栏；约 2 秒后对真实窗口发起一次最小化请求，每 500ms 采样一次，共
40 次，写入私有目录中的 `native-window-probe.jsonl`。记录 PID、采样序号、
经过时间、请求结果及实际 minimized／visible／focused 状态。采样结束不会
自动退出窗口；正常退出后仍生成既有 `native-result.json` 和系统配置核对结果。

此模式的固定启动器不转发参数，实际验证了写入开关、托盘开关和额外参数
3 项拒绝。探针环境开关也要求只读且已显式启用托盘；实际二进制另外拒绝了
缺少托盘、同时启用写入及两种无效开关值，共 4 项，均在构造应用前退出。
普通 readonly／tray／tray-busy 模式的参数与行为保留。

后续复验必须先观察 `minimized=true`，再通过同一固定启动器启动第二实例，
确认首实例同一 PID 恢复为 `minimized=false`、窗口可见且权限未升级。API
返回成功、缺失采样、null／false 状态或单纯隐藏窗口都不能代替该门槛。
状态菜单文字及显示／退出仍需真实可见菜单和实际操作证据，状态探针不能替代。

### 安全核对与本地证据

两个使用 `native_check` 的本轮会话均正常退出，分别核对 6 个可枚举服务的
真实代理字典不变，合成系统写入次数为 0。真实打包对照应用使用临时 HOME、
Git/npm 哨兵、数据目录、独立编译标识和 incognito；没有启用写入。
最小 AppKit 对照只调用窗口和状态栏 API，不含代理逻辑。

五个真实 Git/npm／应用设置路径的存在状态、SHA-256 和权限独立比较不变；
磁盘配置中 8 个网络服务的代理字典指纹也不变。所有临时应用均已退出。
24 项 Python、13 项 Tauri 和 71 项前端／IPC 回归通过；Vue 类型、Rust 格式、
Clippy、Shell 语法和常规桌面构建通过。自动回归通过不改变上述原生门槛结论。

本轮不重跑完整 Go/Rust 写入恢复差分，也不把第十四或第十六阶段旧截图计作
本轮新证据。生产业务逻辑、IPC 与默认后端保持原样；变动限于验收示例、
准备器和记录。具体产物、回归及配置比较结果保存在阶段汇总中。

```text
/tmp/proxystudio-stage18-prepare.json
/tmp/proxystudio-stage18-native-evidence.json
/tmp/proxystudio-stage18-packaged.json
/tmp/proxystudio-stage18-packaged-minimize-ax.txt
/tmp/proxystudio-stage18-minimize-prepare.json
/tmp/proxystudio-stage18-minimize-result.json
/tmp/proxystudio-stage18-probe-refusals.json
/tmp/proxystudio-stage18-appkit-control.json
/tmp/proxystudio-stage18-regression.log
/tmp/proxystudio-stage18-final-result.json
```

临时目录可能被系统清理。后续应在可以呈现状态菜单、并能实际进入原生
最小化状态的 macOS 会话中复验，再补齐本轮门槛。菜单栏继续显式试用，
Windows 原生验收继续暂缓；真实授权取消／拒绝、网络变化、最低系统版本和
签名／分发仍未由本轮覆盖。
