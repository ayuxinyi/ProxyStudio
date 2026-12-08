# Rust 原生授权边界检查

## 第八阶段记录

2026-12-06 在 `dev_safety_rust` 完成第八阶段的**原生故障路径检查与无交互
Security 校准**。本阶段没有运行真实系统代理写入，也没有请求可由用户取消的
交互授权。真实生产授权弹窗的取消／拒绝仍未验收，不能将下面的注入结果当作
该门槛已经通过。Go/Wails 保持默认，Tauri 写入仍须显式启用。

第七阶段已经完成经授权的 Thunderbolt Bridge 开启、关闭和恢复；本轮没有
重复该流程，也没有使用它来触发授权。执行记录见
[真实系统验收](rust-system-acceptance.md)。

## 复验入口与隔离方式

在 macOS、Rust 1.97+、Xcode 命令行工具及 Python 3 可用时执行：

```sh
./desktop/scripts/check-rust-authorization.sh
```

脚本不接受任何参数。开发二进制不带参数运行八个固定场景；同样不接受
`--enable-write`、`--interactive`、`run`、`restore` 等参数。没有隐藏的真实写入
或交互授权模式。第九阶段另增显式 feature 和独立的仅授权二进制，不改变
这里的默认行为，见 [生产参数授权验收](rust-authorization-prompt.md)。

独立包位于 `desktop/rust/proxy-native/authorization-check`，不在生产依赖树中。
它直接编译未修改的 `desktop/internal/proxy/system_darwin.m`，并通过 `#[path]`
使用生产 `proxy-native/src/ffi.rs`，因此实际执行原生分支、中文错误传递及
C 分配器匹配释放，而不是在 Rust 服务层直接返回预设错误。

只有此开发包的构建会替换 Authorization 调用符号。检查会核对生产调用的
权限名 `system.preferences.network`、空环境、创建／释放 flags 为 0，以及
请求 flags 为 `InteractionAllowed | ExtendRights`（3）。注入失败后必须在
创建偏好会话前返回；创建成功的授权引用必须恰好释放一次，且不用 DestroyRights。

所有偏好会话创建均被拦截：带授权的会话创建固定返回 NULL，普通会话创建记为
契约违例。锁定、设置字典、提交及应用若被调用，检查进程会立即终止，绝不转调
系统实现。脚本还用 `nm -u` 检查最终二进制，不允许导入对应的真实会话创建／
修改 API。因此即使实际查询或注入授权成功，也无法进入真实系统写入。
生产 Go 与 Rust 的原生构建均未接入这些 hooks。

## 已运行的场景

| 场景 | 证据与结果 |
| --- | --- |
| 非法原字典 | 生产原生解析器拒绝；授权创建／请求均为 0 |
| 非法目标字典 | 同样在授权前拒绝 |
| 授权创建失败 | 注入 -60005；返回“无法创建系统网络配置授权”，不请求权限或创建偏好会话 |
| 授权取消 | 注入 -60006；返回“已取消”，释放一次授权，不创建偏好会话 |
| 授权拒绝 | 注入 -60005；返回“授权被拒绝”，释放一次授权，不创建偏好会话 |
| 不允许交互 | 注入 -60007；保留生产拒绝消息，释放一次授权，不创建偏好会话 |
| 授权成功保护 | 注入成功；命中一次会话拦截，返回预期会话打开错误，释放一次授权 |
| 真实 Security 无交互查询 | 实际 AuthorizationCreate 成功；AuthorizationCopyRights 以 flags=0 查询返回 0；命中会话拦截并释放真实引用 |

最后一项**不是生产 flags=3 的权限申请**。它不设置 ExtendRights 或
InteractionAllowed，也不提交凭据；返回 0 不作为获得生产写权限、真实拒绝或
弹窗取消的证明。本轮真实交互授权尝试为 0。

八项均通过，契约违例为 0；另有六项二进制和三项脚本参数拒绝检查通过。成功场景的
“无法打开已授权的网络偏好设置”是固定返回 NULL 的预期结果，不能当作真实
SystemConfiguration 打开失败。

## 独立核对与本机证据

运行前后独立读取系统偏好文件和 `system.preferences.network` 授权策略，并
比较真实 Git/npm 候选配置路径的存在性、链接、字节哈希、权限、mtime 和 inode。
结果为：

- 系统偏好文件内 8 个已保存服务的代理记录一致；这不是当前网络集合的服务枚举数。
- 授权策略一致，没有修改 authdb 或清除共享授权。
- 3 个真实工具配置候选路径指纹一致。
- 最终二进制的真实偏好修改 API 导入检查通过；没有真实系统代理写入。

最终冻结副本及结果位于私有临时目录：

```text
/private/var/folders/vz/qx4r0j_d78l9g2wfzgwbspmm0000gn/T/proxystudio-authorization-ro03ca39/
```

`result.json` 保存八项结果、六项参数检查计数及独立比较；`before.json`、
`after.json` 保存私有前后证据；`process.json` 保存退出码和输出；
`argument-checks.json` 保存逐项参数检查。根目录权限 0700，JSON 为 0600。
`native-authorization-check` 是权限 0700 的冻结二进制，其 SHA-256 为：

```text
bcc04bf378a417d51b7c8554220ec60777fca4798abc3ecadbfeac38ed88fbcf
```

最初直接在开发目录运行时，真实 AuthorizationCreate 返回 -60008，authd 日志
记录代码引用创建失败；该次结果保留在 `proxystudio-authorization-_e4zr3e3`。
该次构建的同一 SHA-256 副本移到私有临时目录后查询通过。脚本已采用冻结副本并验证其
本地签名；这一观察不等于已确定所有 -60008 的原因，也不替代分发签名验证。

## 回归与剩余门槛

本阶段新增包的格式、全部 target Clippy（警告视为错误）及构建通过；原
`proxy-native` 的格式、全部 target Clippy 和 3 项测试通过；生产
`proxy-service` 库检查通过。前端、Go 与生产原生实现未改动，没有重复之前
的窗口、单服务写入或整套跨平台矩阵。

后续仍需真实用户会话下的交互授权取消／拒绝，随后还有活动网络变化与冲突、
macOS 13、Windows 原生 Rust、Developer ID 签名、公证和分发。若要准备真实
弹窗验收，应继续拦截偏好写入、由用户手动取消；不能通过更改系统授权策略、
清除共享凭据或重跑第七阶段已消费的计划来强制弹窗。

第九阶段已用独立入口请求一次真实 flags=3 授权；直接成功后被会话拦截，
配置比较不变，真实取消／拒绝门槛仍保留。上述“没有请求交互授权”限定于
第八阶段；后续记录见 [生产参数授权验收](rust-authorization-prompt.md)。
