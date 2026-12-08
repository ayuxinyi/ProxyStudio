# Rust macOS 手动 HTTP 代理测试

## 第十三阶段范围

2026-12-06，在 `dev_safety_rust` 继续 macOS 渐进迁移。Windows 原生验收按用户
要求暂缓，本阶段不推进 Windows 进程修改。保留默认 Go/Wails 入口，在独立
Tauri 的默认只读和显式写入试用两种模式中，启用用户点击的手动“测试”。
启动、刷新仪表盘以及编辑地址均不自动执行 HTTP 功能测试；原有 TCP 可达性
提示仍只表示端口能连接。自动发现、托盘和更新能力仍关闭。

## 行为边界

- `proxy-network::http_proxy::test_http_proxy` 先校验 HTTP，再校验可选 SOCKS，
  然后按 Go `net/url.Parse` 的相关约束检查代理 URL。基础验证接受的 `+` 端口
  和方括号 DNS，仍在 URL 阶段拒绝；不将它们默默正规化为可用地址。
- 生产目标固定为 `https://www.gstatic.com/generate_204`。只解析和连接用户
  指定的 HTTP 代理，通过 CONNECT 建立 TLS 隧道，不读取环境或系统代理，
  不直连目标、不跟随重定向。CONNECT 必须返回 200，目标 GET 必须返回
  204 才算成功。不增加 SOCKS 协议检测，也不使用 SOCKS 地址作为回退。
- 使用 Hyper 的 HTTP/1 实现和 macOS native-tls 证书／主机名校验。
  不自行解析 HTTP，不跳过证书检查，不向 Keychain 安装测试证书。
- 总请求 10 秒，TLS 握手 5 秒，GET 完整写出后等待响应头 8 秒。
  CONNECT 的等待由总期限约束。收到响应头即结束，不主动读取响应体。
  连接驱动由请求持有，future 取消或完成时关闭；不留下脱离请求的网络任务。
  调度和系统 TLS 调用可能影响墙钟观测，期限不是硬实时承诺。
- 返回沿用 `endpoint/target/success/message/durationMs/checkedAt`。
  校验／代理 URL 错误走拒绝通道；网络、TLS、超时及非 204 状态是正常的
  `success=false` 检测结果。普通 HTTP 状态消息与 Go 一致；底层 OS/TLS 错误
  文本受栈和系统影响，不声称逐字等价。

`test_http_proxy` 只对本地 `main` 窗口开放。IPC 无自定义目标、根证书或文件
路径参数，额外传入这些字段不能覆盖后端常量。检测不要求 `--enable-write`，
也不会保存草稿、创建备份或修改代理。前端只有确认 `probe=true` 后才发送
检测 IPC；仍兼容旧的 `probe=false`，能力刷新中或失败时关闭调用门控。
返回值检查固定目标、对应请求端点、布尔类型、非负安全整数耗时和时间戳。

## 本地验证

```sh
./desktop/scripts/check-rust-http.sh
./desktop/scripts/check-rust-network.sh
./desktop/scripts/check-rust-writes.sh
```

需要 macOS、Go、Rust/Cargo、Python 3，以及原有 Bun、Node/npm、Git 和桌面
构建工具。写入回归使用隔离 HOME／配置与合成系统存储。没有运行真实代理
修改、重复申请系统授权或访问生产检测目标。

HTTP 对照使用 `test-support` 下独立的 `proxy-http-check`，生产 Tauri 依赖
不启用该功能。仅该校准入口可指定本地目标和本次 TLS 连接的根证书。
本地 Go TLS 服务提供临时证书，验证后销毁，不修改系统信任设置。

已完成的专项验证：

- 网络模块 14 项单元测试通过，其中新增校验顺序、取消清理、响应体不等待、
  写出通知测试。取消分别覆盖 HTTP 响应头、CONNECT 和 TLS 握手阶段，
  在同一进程中确认 socket 关闭，避免用进程退出掩盖连接泄漏。
- 16 组 macOS Go/Rust 本地对照通过并启用 Go race：HTTP 204/302/407/502、
  TLS CONNECT 成功、无信任根和主机名不匹配、CONNECT 204/302/407/502 拒绝、
  代理关闭不直连、四类校验错误，以及实际 5/8/10 秒期限。
- 设置大小写 HTTP_PROXY／HTTPS_PROXY／ALL_PROXY 和 NO_PROXY 干扰，
  明确的代理路径仍生效。重定向目标命中为零；关闭代理时存活的本地目标
  命中为零。超时后对端连接结束。
- 前端契约检查手动触发、当前草稿、重复点击抑制、成功／失败反馈、旧能力
  兼容和能力刷新失败。完整 65 项前端／IPC 测试通过；34/34 TCP 对照、
  快照／事务／双向恢复差分、Vue 类型检查、格式、Clippy、内嵌资源校验和
  macOS Tauri 桌面构建通过。写入回归脚本已包含完整 Tauri 检查，不重复
  运行其相同部分。
- 真实 Git/npm／应用设置共四个路径的存在状态、内容指纹和权限核对未变。
  原有 95 个工作区文件基线中，变化仅涉及本阶段文件及 Vite 替换的构建资产，
  `.openidea/` 及其他既有工作保留。生产依赖树不启用网络模块 test-support。

IPC 夹具让本地代理仅返回 407，不向外转发。真实处理器、序列化响应和 ACL
经过前端运行时解析，分别检查只读／写入试用、本地其他窗口、远程来源、
非法 SOCKS 和自定义目标覆盖。窗口仍为 MockRuntime；这不是新一轮原生 GUI
或真实外网可用性验收，也不是 rust-anything 纯函数 gate。

日志与最终核对记录位于本机：

```text
/tmp/proxystudio-stage13-http.log
/tmp/proxystudio-stage13-network.log
/tmp/proxystudio-stage13-regression.log
/tmp/proxystudio-stage13-final-result.json
```

## 下一阶段

继续 macOS 托盘与窗口生命周期，先核对现有 Go 行为，再做独立 Rust 适配。
Windows 10/11、真实授权取消／拒绝、活动网络切换／冲突、macOS 13、签名公证
及分发仍保留独立门槛。默认切换、提交、推送和发布不是本阶段动作。
