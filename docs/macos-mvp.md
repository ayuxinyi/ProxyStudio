# macOS Apple Silicon MVP

Go/Wails 的 macOS MVP 最初在从 `main` 创建的 `dev_macos` 完成；后续 Rust 渐进迁移在 `dev_safety_rust` 进行。Windows 实现继续保留，macOS 使用独立入口和原生系统配置适配。当前目标是本机可构建、可启动的 MVP；没有创建发布版本。

## 功能与边界

| 功能 | macOS 首版行为 |
| --- | --- |
| 代理地址 | 保存 HTTP 和可选 SOCKS5 地址；按需进行连接测试 |
| 系统手动代理 | 从当前网络位置选择一个服务，用稳定服务 ID 管理 HTTP、HTTPS、SOCKS |
| Git | 修改用户主配置文件中的 `http.proxy`、`https.proxy`，保留多值和其他配置项 |
| npm | 修改 npm 用户配置中的 `proxy`、`https-proxy`，读取原始值，避免环境变量冒充持久配置 |
| 当前终端 | 复制 zsh/bash 命令，设置大小写代理变量并保留已有的 NO_PROXY；不修改 shell 配置文件 |
| 备份恢复 | 修改前落盘并校验备份，写入后回读校验；逐项报告成功、失败或跳过 |
| 应用启动、流量、菜单栏、更新 | 首版不提供，界面和启动调用均按能力关闭 |

系统代理只影响所选网络服务，应用是否遵循它由应用决定。Git 的 SSH 地址、仓库局部配置、Git include 文件、URL 专属代理配置和环境覆盖值不由这个开关管理。Git 同时有 `~/.gitconfig` 与 XDG 配置时，优先修改主文件；主文件不存在时使用已有 XDG 文件。npm 的项目级配置、环境覆盖值也可能使最终行为不同于用户配置。

启用手动系统代理会暂停 PAC 和自动发现，但保留它们的定义、绕过列表和其他原生字段。普通关闭只关闭手动 HTTP/HTTPS/SOCKS，不会自动重新启用 PAC；要还原之前的完整代理字典，请恢复备份。状态摘要会单独显示 PAC 或自动发现是否启用。

已配置认证的 HTTP/HTTPS/SOCKS 系统代理会拒绝启用覆盖。Keychain 凭据不读取、不修改、不备份；备份不能恢复之后由其他软件修改的 Keychain。程序不收集管理员密码，所需权限由 macOS 原生授权对话框处理。

## 数据与恢复

默认数据目录为 `~/Library/Application Support/ProxyStudio`，可通过二进制的 `--data-dir` 参数覆盖。目录与新备份文件分别使用 `0700`、`0600` 权限；不会写入 `.app` 内部。

macOS 快照使用版本 4，包含平台、网络服务 ID/名称，以及本次修改范围的原值。系统配置以原生 plist 保存，保留字典中原有的类型。Git/npm 快照还记录用户配置文件路径；路径改变时停止恢复，避免误写其他配置文件。Git/npm 备份保存代理字段，不保存整个配置文件的字节或排版。

恢复前也会备份当前值。撤销 Git 修改只恢复 Git。系统恢复指向备份中的服务，与当前界面选择无关；确认框会展示目标名称。服务已移除、属于其他网络位置或快照来自其他平台时拒绝恢复。Windows 版本 3 快照仍由 Windows 实现处理，原 PowerShell 格式由原版本恢复。

写系统配置前，在原生授权完成后锁定偏好设置，再比较当前字典与备份前读取的字典；其他程序改过配置时停止覆盖。Git/npm 也会核对配置文件位置与代理字段。工具的多个字段写入不构成跨范围事务；某一项失败可能部分生效，界面保留备份入口并显示失败结果，不自动声称全部成功。

备份可能含有原代理 URL、用户名等敏感信息，plist 的 base64 表示不提供加密。请按本地配置文件保管备份。

## 构建

需要 Apple Silicon Mac、macOS 13+、Xcode 命令行工具、Go 1.26+、Bun 1.3.14 和 Node.js 22+。前端使用 `bun.lock` 和冻结安装，不再维护 npm 锁文件。Node/npm 仍用于读取及管理 npm 用户代理配置；迁移开发包管理器不会改变这一功能。此轮原生验证在当前 macOS 上进行，尚未在 macOS 13 实机验证兼容性。

```bash
bash desktop/scripts/build-macos.sh
open desktop/build/bin/ProxyStudio.app
```

脚本先用锁文件安装依赖、运行类型检查并打包前端，再构建 `darwin/arm64`，生成图标、Info.plist 和本地 ad-hoc 签名。可传版本，例如 `bash desktop/scripts/build-macos.sh 3.6.2-macos.1`；自定义 Go 路径可设置 `PROXYSTUDIO_GO`。

Git、node/npm 优先从应用继承的 PATH 中查找，也检查 `/opt/homebrew/bin`、`/usr/local/bin`、`/usr/bin` 和 `~/.local/bin`。不执行 shell 配置文件。仅由 nvm 等 shell 初始化脚本提供的安装路径，可能需要从已配置 PATH 的终端启动应用；找不到工具时对应范围显示读取失败，不假装成功。

可选的 Wails CLI 开发模式仍可使用 `cd desktop && wails dev`。Windows 构建继续使用 `desktop,production` 标签；本轮仅做 Windows 交叉编译/静态检查，不能代替 Windows 实机验收。

## 验证

```bash
cd desktop
go test -count=1 ./...
go vet -tags=desktop,production ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet -tags=desktop,production ./...
cd frontend
bun install --frozen-lockfile --ignore-scripts
bun run check
bun run test:contract
bun run build
bun audit
```

Go 测试覆盖备份失败禁止写入、服务定位、跨平台/错配置路径恢复拒绝、部分失败、范围隔离、Git/npm 临时配置往返、首次创建符号链接配置后的撤销、终端注入拒绝和 NO_PROXY 保留。原生测试覆盖完整 plist 类型、PAC/绕过规则保留、认证配置拒绝、损坏配置，以及本机网络服务只读读取。前端以真实 Vue 响应式逻辑和模拟 Wails 提供方检查能力门控、服务切换和恢复反馈；原有 29 项测试保留，另补 Tauri 只读／显式写入门控和传输契约。完整 Rust IPC 验证命令见 [Rust 迁移说明](rust-migration.md)，没有提供校准二进制时会明确跳过 IPC 集成测试。

Rust 的 `bun run dev:tauri:write` 是需要显式启用的独立试点，默认 Tauri 仍为只读，应用默认入口仍为 Go/Wails。第五阶段的写入、恢复及失败路径通过了隔离 Git/npm、合成系统存储和 Go/Rust 对照；第六阶段补验真实 WebKit 窗口、剪贴板和隔离写入恢复，见 [原生隔离验收记录](rust-native-acceptance.md)。第七阶段又经授权完成 inactive Thunderbolt Bridge 的真实 Rust 服务写入与原配置恢复，其他服务代理及真实 Git/npm 核对未变，见 [真实系统验收记录](rust-system-acceptance.md)。真实授权取消／拒绝等门槛仍保留；下文的原有系统切换证据对应 Go/Wails MVP。

第八阶段已补原生授权边界的错误注入与无写入 Security 查询，真实交互授权取消／拒绝仍未验收，见 [原生授权边界检查](rust-authorization-acceptance.md)。
第九阶段独立入口以生产 flags=3 请求一次真实授权，成功后由会话拦截阻止后续写入；代理、授权策略及真实工具配置不变，取消／拒绝门槛仍保留，见 [生产参数授权验收](rust-authorization-prompt.md)。

2026-12-06 本地检查结果：macOS Go 测试和竞态检查通过，前端类型检查、29 项契约测试与构建通过；Windows 生产二进制及测试程序交叉编译通过；`npm audit` 和两平台生产路径的 `govulncheck` 未报告已知漏洞。产物确认为 `arm64`，最低版本声明为 macOS 13.0，本地 ad-hoc 签名验证通过。

2026-12-06 后续原生验收已完成窗口显示检查，并在非活动的 Thunderbolt Bridge 服务上实际执行 HTTP、HTTPS、SOCKS 的开启、关闭与备份恢复。独立回读确认，测试后的 6 个网络服务代理字典均与测试前一致；恢复确认框选择取消时未产生写入。本机原生授权直接通过，没有出现密码输入框。

可重复的 `acceptance_cli_darwin_test.go` 使用真实 Git、npm、zsh/bash 和 curl 请求验证开启、关闭、撤销及恢复后的代理行为，同时检查 NO_PROXY 仍生效。请求目标为 `.invalid` 域名，代理只监听本机回环地址；持久配置与 npm 缓存均位于测试临时目录，不修改用户真实配置，也不写入系统代理。

最初的 ScreenCaptureKit `-3811` 捕捉失败已通过获准使用的系统原生工具绕过。实际授权取消/拒绝、真实并发配置冲突、网络切换、macOS 13 实机兼容性，以及 Developer ID 签名、公证与分发验收仍未完成；合成测试不能替代这些实际验收。Intel 构建、菜单栏、应用启动与更新器属于后续工作。

## 关联安全修复

- Windows 更新器缺少 SHA256 清单时停止下载，避免绕过校验。
- Windows 系统 DLL 使用系统目录加载，避免从当前目录查找。
- 恢复/撤销根据逐项结果反馈，部分失败和空结果不会提示全部成功。
- Windows 环境代理及应用启动、macOS 终端命令保留既有 NO_PROXY。
- Wails 升级到 2.13.0，修复已知的绑定来源校验漏洞；网络依赖和 Vue 类型检查依赖同步更新，构建最低 Go 版本提升到 1.26。
