# Rust macOS 端口可达性

本页记录第十二阶段的交付状态。第十三阶段已另行接入手动 HTTP 代理测试，
当前 `probe=true`，`autoDetect=false`，详见 [手动代理测试](rust-macos-http-probe.md)。

## 第十二阶段范围

2026-12-06，按用户要求暂缓 Windows 原生验收，继续在 `dev_safety_rust`
迁移本机可以验证的 macOS 功能。新增独立 `desktop/rust/proxy-network`，
将现有 Go `reachable` 的 TCP 可达性谓词接入两种 Rust 仪表盘：默认只读入口
以及显式 `--enable-write` 的服务。Go/Wails 默认入口和原 Go 函数保留。

Windows 第十、十一阶段的实现和准备证据不变，原生运行仍未通过；本阶段
不继续 Windows 身份比较、操作审批或 Job Object，也不重复已消耗的
Thunderbolt Bridge／仅授权验收。

## 行为与契约

- 复用 `proxy-core` 的 Go 兼容地址验证；空 SOCKS、无效地址和连接失败返回
  false。保留括号 DNS、IPv6、前导 `+` 与前导零端口的已有语法。
- 每个端点以 450ms 为 DNS 与 TCP 连接的共同预算。按 Go 默认双栈策略，
  保持各地址族内部顺序，优先尝试解析结果首个地址的地址族；另一族在 300ms
  后启动，或在优先族全部失败时立即启动。成功后丢弃另一条连接 future。
- HTTP／SOCKS 两个端点并行检查，使用保存的后端设置；dashboard IPC 参数
  不能指定额外探测目标。不会因 HTTP_PROXY／ALL_PROXY 改走其他代理。
- 成功仅表示 TCP 可连接；立即释放连接，不发送 HTTP、CONNECT 或 SOCKS
  数据，不测试外网，不把 TCP 成功标为“可以上网”。HTTP 代理功能测试和
  自动发现仍未启用，`probe`／`autoDetect` 能力保持 false。
- 新仪表盘返回 `reachabilityChecked=true` 与实际布尔结果，复用已有端口
  提示。前端同时接受旧的 false／false／false 未检查状态；拒绝缺失、错误
  类型、未检查却为可达，以及空 SOCKS 地址却报告可达的响应。

450ms 是连接 future 的超时预算，不是包含 Git/npm 读取的整个仪表盘耗时承诺。
执行器调度可能影响实际观测耗时。取消请求会停止等待并丢弃连接 future；
已开始的系统 DNS 阻塞解析可能仍在后台完成，不声称能强制中断 getaddrinfo。
本机对照不证明所有远程 DNS、地址排序及故障网络环境的行为完全相同。

模块禁止 unsafe。JSONL 校准程序仅在 `test-support` 功能下构建，不是生产
IPC 命令；生产服务依赖树不启用该功能。未增加注册表、代理配置或进程修改操作。

## 验证

```sh
./desktop/scripts/check-rust-network.sh
./desktop/scripts/check-rust-writes.sh
./desktop/scripts/check-tauri-readonly.sh
```

需要 macOS、Rust／Cargo、Go、Python 3；集成脚本另需 Bun、Node/npm、Git
与原有 macOS 桌面构建工具。网络脚本不接受参数，不扫描已运行的代理软件。

本阶段已执行的网络验证：

- 10 项 Rust 测试通过：真实 IPv4/IPv6 loopback、地址兼容、关闭／无效端点、
  socket EOF／无协议数据；虚拟时钟检查 450ms 超时、取消、300ms 双栈回退、
  快速成功不启动备用族，以及任一族先失败后另一族仍可成功。
- macOS 上直接调用未改动的 Go `reachable`，与 Rust 校准程序进行 34/34
  精确布尔对照，包含 19 个可达与 15 个拒绝／关闭结果；Go race 检查通过。
  真实监听器验证连接关闭且没有发送协议数据，IPv6 不做静默跳过。
- 新增 IPC 集成场景对默认只读及写入试用各验证两种真实端口组合：HTTP 可达／
  空 SOCKS，以及 HTTP 关闭／SOCKS 可达；实际序列化响应经过前端运行时解析器，
  同时比较隔离配置的字节、权限、链接和目录项不变。
- 完整快照／事务／恢复差分回归通过；最终 58 项前端／IPC 测试全部通过，
  Vue 类型检查、格式、Clippy、内嵌资源检查及 macOS Tauri 桌面构建通过。
- 真实 Git/npm／应用设置共四个配置路径的存在状态、内容指纹与权限核对未变；
  其余原有工作区改动保留。生产依赖树未启用网络模块的 test-support。

双栈故障与期限测试使用确定性的模拟连接 future／虚拟时钟，不访问外网黑洞
地址。IPC 使用真实 Rust 处理器和 ACL，但窗口为 MockRuntime、系统配置为
合成存储；本阶段没有重新做原生 GUI 操作、真实授权弹窗或真实系统写入验收。
此网络 IO 单元采用实际 socket 对照与集成验证，不宣称通过 rust-anything
的纯函数 record／diff／gate，没有强制为带 context／网络 IO 的原函数生成桥接。

日志保存在本机：

```text
/tmp/proxystudio-stage12-network.log
/tmp/proxystudio-stage12-regression.log
/tmp/proxystudio-stage12-final-ipc.log
/tmp/proxystudio-stage12-final-result.json
```

## 后续 macOS 顺序

下一小步可以迁移 Go `TestHTTPProxy` 的显式 HTTP 代理请求，先用临时本地代理
验证 204／重定向／407／502、取消与超时、无直连回退，再决定启用手动检测能力。
之后处理托盘与窗口生命周期。真实授权取消／拒绝、活动网络变化、macOS 13、
签名公证和分发继续保留为独立门槛，不能由本阶段 TCP／IPC 检查替代。
