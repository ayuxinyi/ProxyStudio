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
- 有操作在途时，关闭按钮、应用菜单／Cmd+Q 及 Dock 普通“退出”会保留并显示窗口，标题提示
  等待；操作结束后恢复标题，用户可再次退出。托盘退出走同一 `app.exit()` 路径。
  不进行强制中断，也不在后台完成后自动退出。
- 原生验收发现 Tauri/muda 的预定义 macOS Quit 直接调用 AppKit `terminate:`，
  没有经过可阻止的 Tauri `ExitRequested`。现保留默认菜单，只将其最终 Quit 项
  替换为自定义 Cmd+Q 项，统一经过上述守卫；不重新设计其他原生菜单。
- Dock 普通退出经 `applicationShouldTerminate:` 转入同一 `app.exit()` 路径，
  AppKit 的直接终止先返回 Cancel，再由 Tauri 检查守卫并清理。2026-12-12 的
  无托盘／托盘忙态与空闲原生复验见文末；注销／系统关机及强制终止仍未验证，
  不能宣传为任意退出都等待事务完成。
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
./desktop/scripts/prepare-tauri-native-check.sh busy
./desktop/scripts/prepare-tauri-native-check.sh tray
./desktop/scripts/prepare-tauri-native-check.sh tray-busy
```

准备器只创建临时应用。执行输出清单的 `launcher`，由 LaunchServices 直接启动
冻结的 Mach-O 文件，并传入隔离 HOME、Git/npm、数据目录及模式参数；不要直接
双击 `.app`。原先用 shell 作为 `.app` 主程序的准备方式在本机让托盘窗口保持
零高度，已修正准备器。该发现属于验收启动方式，不是修改用户系统菜单栏设置。
`busy`／`tray-busy` 仅用真实生命周期守卫保持 15 秒的合成任务，不进行写入或授权。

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
- 以上为第十四阶段记录；Dock 普通退出已在文末补验。OS 退出、真实授权取消／拒绝、活动网络切换、macOS 13、Windows 10/11、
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

## Dock 退出修复与复验（2026-12-12）

2026-12-10 的验收复现了独立缺陷：15 秒合成任务持有生产 `MutationGuard`
时，Cmd+Q 被阻止，但 Dock 普通“退出”直接结束进程，任务尚未完成。
Tao 0.38 的 delegate 只有 `applicationWillTerminate:`，该路径绕过 Tauri
`ExitRequested`。原有菜单修复并未覆盖 Dock，此前的失败证据继续保留。

新增独立 macOS `proxy-lifecycle` crate，在主线程对当前 delegate 增加类型
正确的 `applicationShouldTerminate:`，保留 delegate 对象及其余方法，并刷新
AppKit 的可选方法缓存。若发现已有或继承的退出策略，则拒绝覆盖并中止启动。
原生回调只排入 `AppHandle::exit(0)` 请求并返回 `NSTerminateCancel`；是否允许
退出继续由原有会话互斥锁和在途计数决定，忙时不自动安排稍后退出。

该桥接仅由真实桌面启动插件安装，排在单实例插件之后；MockRuntime IPC 不
初始化 AppKit。Rust 回调持有应用句柄，调用前释放回调锁，拦截 panic 避免跨
FFI 展开，正常 `RunEvent::Exit` 时释放句柄。应用 crate 保留 `forbid(unsafe_code)`。

本机 macOS 27.2.1／arm64，以新冻结的隔离应用实际操作 System Events 的 Dock
普通“退出”，没有调用强制退出：

| 场景 | 实际结果 |
| --- | --- |
| 无托盘忙态 `busy` | Cmd+Q、关闭及连续两次 Dock 退出均在任务结束前被阻止；任务结束后进程仍在、标题恢复，再次 Dock 退出成功 |
| 托盘忙态 `tray-busy` | 同上；两次 Dock 退出均有新增的守卫阻止日志，没有被关闭转隐藏替代 |
| 无托盘空闲 `readonly` | Dock 正常退出并生成退出报告 |
| 托盘空闲 `tray` | Dock 正常退出并生成退出报告 |

另用新托盘应用验证关闭隐藏后再次启动，首实例保持同一 PID 恢复窗口；第二实例
携带 `--enable-write` 仍唤回首实例，最终后端退出报告保持 `readonly`。首轮 AX
采集器没有取得只读界面文本，其失败记录保留。后续独立补测确认第二实例参数后
仍为首实例 PID 99104，AX 显示只读版本和提示，总开关及 Git/npm 写入控件禁用；
正常 Cmd+Q 退出，后端仍为 `readonly`，socket 清理。隐藏唤回与本次界面证据
来自分别记录的两轮检查，没有把普通可见窗口计作真实最小化恢复。

重新构建的真实 Tauri 主入口 `.app` 通过只读启动：原生 AX 确认版本、只读提示、
禁用的 Git/npm 和总开关，取得窗口截图，并验证 Cmd+Q 正常退出及 socket 清理。
工具错误场景最初受 `SCStreamErrorDomain Code=-3811` 和辅助访问错误阻塞，
原失败记录保留。后续复用哈希核对通过的同一冻结包，实际确认 Git 退出码 74、
非标准 npm 提示及合成输出脱敏；仅移开隔离故障工具并点击原生刷新按钮后，
错误清除，刷新前后 PID 均为 90349，仍为只读。Cmd+Q 正常退出，socket 清理，
临时故障工具已恢复，npm 包装器没有执行，数据目录未创建。

最小化自动化探针的 40 次采样均为 `minimized=false`，未观测到状态变化；用户随后
手动确认最小化生效，并通过 Dock 图标唤回同一窗口。因此自动化观测记为环境／
采集未确认，不据此判断功能失效。
此前认为状态项不可见的结论已由用户截图纠正：截图显示 `PS` 菜单已打开，包含
“界面配置状态：未开启”“显示 ProxyStudio”“退出 ProxyStudio”；见
[菜单截图](../.diagnostics/dock-fix-20261212/native-recheck/caller-visible-menu.png)。
用户实测补齐了菜单打开及文字证据。两个菜单项的点击行为没有单独确认。
自动化菜单点击后的 AX／截图错误记录仍保留；后续隔离实例已结束并生成只读退出
报告，进程及 socket 清理完成。真实代理服务未变，隔离 Git/npm 夹具未变。
细节见[状态菜单复核](../.diagnostics/dock-fix-20261212/native-recheck/status-menu-followup.json)。
最小化与 Dock 唤回、菜单显示均由用户手动确认；菜单项点击行为仍保留待验。

四个退出报告分别核对 6 个当前网络服务代理字典不变、合成系统写入尝试为 0；
隔离 Git/npm 内容与权限不变。合成任务证明生命周期控制流，不是正在写真实
代理的验收，也不替代文件事务、快照、授权及恢复验证。

完整 `check-rust-writes.sh` 通过 38 项 Rust／Tauri 测试、72 项前端／真实 IPC
测试和隔离 Go/Rust 写入恢复对照，Vue 类型、格式、Clippy 及桌面构建通过。
脚本同时编译执行 AppKit 检查，验证已有／继承策略不被覆盖、delegate 保留、
重复回调及 Cancel 返回；Rust 检查覆盖安装失败的资源释放和 panic 边界。

Dock 专项脚本自行启动新准备的隔离应用，检查忙态、完成及最终退出并写入
`native-dock-result.json`。每次使用全新的 manifest；准备阶段不打开应用：

```sh
./desktop/scripts/prepare-tauri-native-check.sh busy
python3 ./desktop/scripts/check-tauri-dock.py '<输出 root>/manifest.json'
# 分别对 tray-busy、readonly、tray 重复上述流程
```

持久本地证据保存在 Git 忽略的 `.diagnostics/dock-fix-20261212/`，包括冻结产物
manifest、原生 AX／退出记录和集成日志；底层临时 `.app` 仍可能被系统清理。
后续补测结果见该目录的 `followup/`，单实例只读界面由 System Events AX 确认，
截图工具再次返回 `-3811`，没有宣称取得该界面截图。先前临时修复日志已经清理，
本节只使用本次重新执行并保存的结果。

独立比较 5 个真实 Git/npm／应用配置路径、8 个已保存网络服务代理字典及网络
授权策略均未变化。Python 验收工具的 24 项回归通过；常规构建在打包复验后恢复。
补测结束后再次核对相同真实配置、18 个隔离配置哨兵、冻结二进制及 7 个实现／
脚本指纹，均未变化；所有临时测试进程和单实例 socket 已清理。补测没有修改
实现，沿用已通过的完整回归，另检查文档差异和证据链接。

注销／系统关机、强制终止、事件循环已经失效时的退出不属于本次通过结论。
状态项 `PS` 与菜单文字可见、最小化后 Dock 唤回均由用户确认；菜单项点击行为、真实授权取消／拒绝、活动网络变化、
macOS 13、Windows 原生及签名公证仍保留各自门槛。
