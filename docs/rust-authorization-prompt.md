# Rust 生产参数授权验收：仅申请权限

## 当前结果

2026-12-06 在 `dev_safety_rust` 完成第九阶段的独立入口及一次真实授权请求。
生产原生桥接以 `system.preferences.network`、空环境和
`InteractionAllowed | ExtendRights`（flags=3）调用 Security；本次直接返回
成功。随后命中测试会话拦截，真实网络偏好会话和系统代理写入均为 0。

这补充了第八阶段 flags=0 查询之外的生产参数证据，但**没有完成真实弹窗取消／
拒绝验收**。结果中 `realCancellationObserved` 和 `realDenialObserved` 均为
false，`promptUIObserved` 为 null；没有采集系统授权窗口或人工取消的证据。
不得把 `passed: true` 理解为全部原生授权门槛已经通过。

Go/Wails 继续作为默认入口，Tauri 写入保持显式试点。没有重复第七阶段的
Thunderbolt Bridge 写入，没有更改 authdb、清除共享授权、收集密码或调用
特权 shell。原有分支及此前全部未提交工作保留，没有提交、推送或发布。

## 准备与执行边界

```sh
# 只构建并冻结验收程序，不申请授权
./desktop/scripts/prepare-rust-authorization-prompt.sh

# 准备器输出的启动器；默认只校验产物、显示准备信息及运行标记
<准备结果中的 native-authorization 路径>

# 仅此显式动作会申请权限；每份准备结果只允许开始一次
<准备结果中的 native-authorization 路径> request
```

准备脚本不接受参数。默认启动不会请求授权；未知动作、多余参数、文件权限
错误、符号链接、损坏清单、二进制或执行器哈希变化均在请求前拒绝。
`request-started.json` 采用独占创建，已经启动的请求不能用同一启动器重复。
直接运行底层二进制会绕过启动器的执行记录，不应以此重复验收。

若系统显示授权窗口，由用户手动选择“取消”，无需输入密码。执行器最多等待
120 秒；超时只记为未完成，不能当作真实取消。失败或超时后仍尝试独立回读；
读取失败会使结果不通过，不报告“配置未变”。这里没有恢复写入，因为整个
入口不具有网络偏好写入能力。

`manifest.json` 的 `prepared-only`、`authorizationAttempted: false` 等字段
保留准备时的历史状态；默认检查同时显示是否存在启动记录及结果文件。真实
执行情况以 `request-started.json`、`process.json` 和 `result.json` 为准，
不通过重写准备清单来改变历史。

## 开发包与写入拦截

`proxy-native/authorization-check` 新增显式 `interactive-check` feature 及
独立的 `proxy-authorization-prompt` 二进制。其默认动作只输出 ready，只有
单独的 `request` 参数进入真实授权。第八阶段的默认构建没有启用这个 feature，
原 `proxy-authorization-check` 仍拒绝交互／写入参数，保持八项无交互检查。

两个开发二进制通过 `boundary.rs` 复用生产 `proxy-native/src/ffi.rs`，链接
未修改的生产 Objective-C 源码。只有此开发构建的 hooks 在显式模式下原样
转发生产授权 flags；创建／释放授权仍使用 Defaults，不使用 DestroyRights。
生产 Go、Rust 服务与 Tauri 不依赖该开发包，也未增加 IPC 权限。

偏好会话创建始终被拦截：带授权的创建返回 NULL，普通创建记为契约错误。
锁定、设置、提交与应用若被调用，会在进入系统 API 前终止进程。准备器检查
冻结二进制的实际导入，只允许已知只读 SystemConfiguration 和三项授权 API；
未知的授权或系统配置调用会阻止准备。成功授权因此只产生预期的会话打开错误，
这不是生产 SystemConfiguration 故障。

## 一次真实执行及独立比较

本轮冻结入口只执行一次 `request`，退出码为 0：

- AuthorizationCreate、AuthorizationCopyRights、AuthorizationFree 各 1 次。
- 创建／请求状态均为 0，实际请求 flags 为 3；契约违例为 0。
- 会话拦截 1 次，真实系统代理写入为 0。
- 系统偏好文件中 8 个已保存服务的代理记录前后一致；不是当前网络集合枚举数。
- `system.preferences.network` 策略前后一致，3 个真实 Git/npm 配置候选路径
  的存在性、链接、字节哈希、权限、mtime 与 inode 一致。
- `readError` 为 null；没有将直接成功推断为弹窗取消或拒绝。

已执行的私有临时产物：

```text
/private/var/folders/vz/qx4r0j_d78l9g2wfzgwbspmm0000gn/T/proxystudio-authprompt-sxt8prqd/
```

`guard-checks.json` 是二进制默认／参数与导入检查；`runner-guard-checks.json`
是冻结启动器和执行器的保护检查；`before.json`、`after.json` 是独立前后证据；
`process.json` 保存原生完整输出；`result.json` 保存最终比较及授权结果。
目录权限 0700，JSON 和冻结 Python 执行器为 0600，可执行文件为 0700。

冻结二进制 SHA-256：

```text
4c5a64c6bdc2d6637c73f9b2bb0d349a9e2c6cdf4b0f0b85b2990d4b865ada99
```

临时产物可能被系统清理；即使仍存在，本轮请求也已消费，不应再次执行。

## 回归与剩余工作

- 4 项 Rust 结果语义测试通过，覆盖成功不误报取消、取消／拒绝／禁止交互的
  区分、未知错误不判成功，以及 flags／释放／会话顺序错误的拒绝。
- 冻结二进制的默认无授权检查及 7 项非法参数检查通过。
- 冻结启动器／执行器共 11 项检查通过，包含默认检查、动作／参数拒绝、
  产物哈希、清单版本／目录、权限、符号链接及已启动请求拒绝。
- 默认无 feature 的第八阶段回归通过：8 项原生场景、6 项参数拒绝，未请求
  交互授权，真实配置比较不变。
- 新增开发包的格式、全部 target Clippy（警告视为错误）、构建及脚本语法
  检查通过。生产服务库检查与依赖树确认未引入此开发包。

本轮没有修改前端、Go 或生产原生实现，不重复此前的原生窗口、单服务写入和
完整跨平台矩阵。真实弹窗取消／拒绝仍需在合适的用户会话中由人工完成，不能
靠清空共享授权或修改系统策略强制制造。活动网络变化与冲突、macOS 13、
Windows 原生 Rust 及签名、公证、分发仍是后续门槛。
