# ProxyStudio

已开始支持 **macOS Apple Silicon MVP**：按网络服务管理系统手动代理、Git/npm 用户配置、终端命令复制，以及修改前备份和恢复。macOS 使用系统原生授权，数据保存在用户的 Application Support 目录。

macOS 源码构建需要 Apple Silicon Mac、Xcode 命令行工具、Go 1.26+、Bun 1.3.14 和 Node.js 22+：

```bash
bash desktop/scripts/build-macos.sh
open desktop/build/bin/ProxyStudio.app
```

当前产物用于本机测试，使用临时签名；本机代理切换与恢复已实测，发布前仍需补验授权取消、网络切换与最低系统版本，并完成 Developer ID 签名和公证。首版没有应用启动、流量统计、菜单栏常驻和自动更新。详细边界、构建与恢复说明见 [macOS MVP](docs/macos-mvp.md)。以下功能介绍主要对应 Windows 版。

### 反重力登不上？命令行代理不生效？git clone 卡半天？试试这个。

开着 v2rayN / Clash，浏览器能上 Google，可是——

- 😩 Antigravity（反重力）、Cursor、Claude 一直登录不上
- 😩 设了代理，终端里还是不生效
- 😩 `git clone`、`npm install` 慢到怀疑人生
- 😩 不知道代理端口是多少，到处翻设置
- 😩 网上都说「开 TUN 模式就好了」，可又不想开 TUN

**ProxyStudio 帮你点一下就搞定**：不用开 TUN，系统代理、Git、npm、命令行一键走代理，也可以只让某个软件走代理。

## 为什么不直接开 TUN？

TUN 模式会接管整台电脑的网络，能解决问题，但副作用也不少：

| | TUN 模式 | ProxyStudio |
| --- | --- | --- |
| 管理员权限 | 需要，还要装虚拟网卡 | 不需要 |
| 影响范围 | 全部流量都被接管 | 只有你打开的地方 / 指定的软件走代理 |
| 公司 VPN、内网 | 容易冲突，内网系统打不开 | 不受影响 |
| 游戏、局域网、远程桌面 | 可能变卡或连不上 | 不受影响 |
| 出问题时 | 不好排查，常常整机断网 | 点一下关掉，或一键撤销 |

一句话：**哪里需要代理就开哪里，其它保持原样。**

![ProxyStudio 截图](docs/screenshot.png)

## 三步用起来

1. 打开 v2rayN / Clash，连上节点
2. 到 [Releases](https://github.com/xxll569/ProxyStudio/releases) 下载 `ProxyStudio-v*.exe`，双击打开（免安装、不需要管理员权限）
3. 点中间的大按钮，搞定 ✅

代理软件和端口会自动识别，不用自己填。

- **托盘常驻**：点 × 会缩到右下角托盘，右键托盘图标就能一键开关代理、退出。
- **自动更新**：每次打开软件自动检查，有新版本直接弹出提示，点「立即更新」自动下载、校验、重启。

## 遇到问题，这样点

| 遇到的问题 | 在 ProxyStudio 里这样做 |
| --- | --- |
| 反重力 / Cursor / Claude 登不上 | 先正常打开它 →「应用启动」→「从正在运行的添加」→ 关掉它 → 用 ProxyStudio 的「启动」打开，详见下方 👇 |
| 命令行代理不生效 | 打开「命令行」开关，然后**关掉终端重新打开** |
| `git clone` 很慢 | 打开「Git」开关 |
| `npm install` 很慢 | 打开「npm」开关 |
| 不知道代理端口 | 点「自动识别」 |
| 改乱了想恢复 | 点提示条上的「撤销」，或左下角「备份与恢复」 |
| 突然全部断网 | 代理软件被关了但代理还开着，点大按钮关掉 |

## 小技巧：反重力（Antigravity）这样添加，不漏进程

反重力、Cursor、VS Code 这类软件，自己不读系统代理，而且一开就是一大串后台进程（插件、语言服务、登录助手……）。推荐这样添加：

1. **先像平时一样打开反重力**
2. 在 ProxyStudio 里进入「应用启动」→ 点「**从正在运行的添加**」→ 在列表里找到 Antigravity → 点「**添加**」
   - 这样程序路径、启动参数都是自动读出来的，不用自己去翻安装目录
3. **把反重力完全关掉**（包括右下角托盘图标，确认没有残留窗口）
4. 回到 ProxyStudio，点 Antigravity 后面的「**启动**」

> 💡 第 2～4 步也可以一步完成：在「从正在运行的添加」里直接点「**带代理重启**」，它会先正常关闭再带代理重新打开。

**为什么要这样？** 由 ProxyStudio 启动时，反重力和它后面拉起的所有子进程都会带上代理，不会有「主窗口走了代理、后台进程却没走」的情况。
一定要先完全关掉再启动：这类软件只允许开一个实例，如果旧的还在后台，新打开的窗口会直接交给旧进程，代理就不生效了。

## 还是不行？

- **反重力还是登不上**：Google 的服务不支持香港节点，换成美国 / 日本 / 新加坡节点；登录要跳浏览器，记得「系统代理」也开着。以上都试过还不行，再考虑在 v2rayN / Clash 里开 TUN 模式。
- **终端已经开着不想关**：在「代理开关」页底部点「复制 PowerShell 命令」，粘贴进去当前窗口马上生效。
- **Git 开了还是慢**：只对 `https://` 地址有效，`git@github.com:` 这种 SSH 地址不走代理。
- **用 `ping` 测试不通**：正常，`ping` 本来就不走代理，改用 `curl -I https://www.google.com`。

更多问题见软件里的「使用说明」页。

## 说明

- ProxyStudio 本身不提供代理，只是帮你把 v2rayN / Clash 的代理设置到各个地方。
- 每次修改前都会自动备份，随时可以恢复。
- 支持 Windows 10 / 11。

<details>
<summary>从源码构建</summary>

需要 Go 1.26+、Bun 1.3.14、Node.js 22+。前端依赖统一由 Bun 和 `bun.lock` 管理。

```powershell
cd desktop/frontend
bun install --frozen-lockfile --ignore-scripts
bun run build
cd ..
go build -tags desktop,production -ldflags "-w -s -H windowsgui -X main.version=3.6.0" -o ProxyStudio.exe .
```

也可以用 `wails build`。测试：`go test ./...`。图标由 `desktop/build/make_icon.py` 生成。旧版技术说明见 [docs/notes-v3.4.md](docs/notes-v3.4.md)，仓库里还保留了最早的 PowerShell 版（`ProxyManager.ps1`）。

</details>

## Rust 渐进迁移

已完成配置安全修复、Rust 纯策略核心、macOS Git/npm 适配及独立 Tauri 2 入口；第五阶段增加了需要显式启用的快照、事务写入和恢复试点。当前应用默认仍使用 Go/Wails。
开发安装、检查与构建已改用 Bun；软件管理的 npm 代理配置仍保留原语义，因此运行时读取 npm 配置仍需要标准 Node/npm。
在 `desktop/frontend` 执行 `bun run tauri dev` 启动默认只读入口；`bun run dev:tauri:write` 主动启用 macOS 写入试点。写入前会保存私有快照，恢复核对原网络服务与配置路径。请勿同时使用两个入口修改同一配置。
写入与恢复已通过隔离 Git/npm、合成系统存储及 Go/Rust 对照；第六阶段已补验真实 Tauri/WebKit 窗口、剪贴板、隔离写入恢复和失败反馈。第七阶段经授权完成 inactive Thunderbolt Bridge 的真实写入与原配置恢复，其他服务代理及真实 Git/npm 核对未变。真实授权取消／拒绝、最低系统版本等门槛仍保留，未切换默认实现或发布。详见 [原生隔离验收](docs/rust-native-acceptance.md) 与 [真实系统验收记录](docs/rust-system-acceptance.md)。
第八阶段补充了原生授权错误注入与无写入 Security 校准；该结果不替代真实授权弹窗取消／拒绝。详见 [原生授权边界检查](docs/rust-authorization-acceptance.md)。
第九阶段已通过独立入口请求生产参数的真实授权，成功后被会话拦截，未写入系统代理；真实弹窗取消／拒绝仍待验收。详见 [生产参数授权验收](docs/rust-authorization-prompt.md)。
第十阶段新增独立 Windows 只读进程身份基础层，模拟边界对照和 Windows 目标类型检查通过；尚未进行 Windows 原生运行，也未启用进程关闭或重启。详见 [Windows 进程身份基础层](docs/rust-windows-process.md)。
第十一阶段已准备 Windows 原生只读 Go/Rust 对照工具及证据校验；当前缺少 Windows 环境，原生执行仍待验收，身份校验与 Job Object 迁移尚未推进。运行方式见 [Windows 验收准备](docs/rust-windows-process.md#第十一阶段windows-原生只读验收准备)。
按用户要求暂缓 Windows 验收，第十二阶段继续 macOS：Rust 两种仪表盘已接入实际 TCP 端口可达性，保留 450ms 预算及 Go 双栈回退语义；端口可连接不代表外网代理可用。详见 [macOS TCP 可达性](docs/rust-macos-network.md)。
第十三阶段已接入手动 HTTP 代理测试：只经显式代理访问固定 HTTPS 目标，保留 TLS 校验、无重定向／直连回退及 5/8/10 秒期限；本阶段通过本地代理与 TLS 夹具验证，不代表真实外网验收。详见 [macOS 手动代理测试](docs/rust-macos-http-probe.md)。
第十四阶段新增显式 `--enable-tray` 菜单栏试用、内存中的本次关闭行为设置、单实例窗口唤回，以及关闭按钮／应用菜单 Cmd+Q 的在途操作保护。默认仍为关闭窗口即退出；托盘开关不授予写入权限。窗口隐藏、第二实例不提权、会话设置和忙时退出已做原生隔离验证；托盘菜单点击及最小化恢复仍待原生验收。详见 [macOS 窗口生命周期](docs/rust-macos-lifecycle.md)。
第十五阶段新增独立 `--diagnose` 运行依赖路径诊断，在 GUI、数据目录和单实例初始化前输出 JSON；不执行 Git/Node/npm 或读取其配置。真实二进制的临时 `.app` 已通过迁移位置和 LaunchServices 精简 PATH 启动检查；这只证明诊断启动与路径解析，不代表 GUI、工具实际可运行或签名分发通过。运行方式和退出码见 [macOS 启动自检](docs/rust-macos-startup.md)。
第十六阶段已通过真实 Tauri `.app` 的隔离只读 GUI 验收：正常启动、Git 执行失败／非标准 npm 提示，以及修复临时工具后同进程刷新恢复均通过。验收包使用独立编译标识、临时配置和原图生成的 ICNS，显式跳过签名；没有切换默认后端。准备方式与证据见 [macOS 打包只读验收](docs/rust-macos-packaged.md)。
第十七阶段新增独立 macOS arm64 debug `.app` 构建入口和资源清单复验，复用 ICNS 与共享包结构检查；构建／复验不启动 GUI，也不显式签名或发布。运行 `python3 desktop/scripts/build-rust-macos.py`，或使用 `--verify <manifest>` 校验已有产物；本机证据与边界见 [Rust macOS 本地构建](docs/rust-macos-build.md)。
第十八阶段复核菜单栏与最小化交互，并新增只读 `tray-minimize` 原生状态探针。当前会话中项目应用和纯 AppKit 对照均未获得可确认的最小化及状态菜单交互证据，两项门槛继续保留；详见 [原生交互复核](docs/rust-macos-lifecycle.md#第十八阶段原生交互复核与最小化状态探针)。
第十九阶段补齐授权后的共享原生事务故障注入：20 个合成场景覆盖稳定服务 ID、锁冲突、完整字典比较和提交／应用失败，全部系统边界在独立开发包中拦截。运行 `./desktop/scripts/check-rust-transaction.sh` 复验；该结果不替代真实网络切换或部分应用失败验收。详见 [原生事务边界检查](docs/rust-native-transaction.md)。
第二十阶段修复 Go/Rust Git/npm 事务在暂存期间锁被替换后的错误提交，以及 Go 失败清理误删外部锁的问题；28 个隔离场景覆盖正常写入、既有锁、文件／链接／目录替换、锁移走和 CLI 失败。运行方式及仍存在的最终文件系统竞争边界见 [CLI 事务锁归属](docs/rust-cli-locks.md)。
第二十一阶段统一快照文件边界：Go 列表与恢复现在都拒绝符号链接，并从经身份核对的普通文件描述符读取；Go/Rust 隔离测试使用有效的外置快照链接验证列表、恢复和写入前拒绝。详见 [快照文件边界](docs/rust-snapshot-files.md)。
第二十二阶段修复 Rust 列表／恢复在打开无人写入的命名管道时阻塞的问题，保留符号链接与普通文件检查；Go/Rust 隔离差分和真实 Tauri IPC 回归通过。详见 [命名管道边界](docs/rust-snapshot-files.md#第二十二阶段命名管道拒绝与阻塞边界)。
第二十三阶段补齐 Go/macOS 检查后替换为命名管道或回指原文件链接的打开边界；7 项确定性替换回归、完整 Go/Rust 差分及 macOS／Windows 目标编译通过。Windows 原生验收仍暂缓，详见 [Go 快照打开边界](docs/rust-snapshot-files.md#第二十三阶段go-检查后文件替换与-macos-打开方式)。
第二十四阶段将 Go/macOS 与 Rust 的快照列表、恢复及恢复前撤销快照锚定到已打开的 `backups` 目录句柄，隔离替换复现不再转向外部目录；非 macOS Go 路径使用 `os.Root`，Windows 原生验收仍暂缓。详见 [备份目录句柄锚定](docs/rust-snapshot-files.md#第二十四阶段备份目录句柄锚定)。
迁移边界、验证命令和后续阶段见 [Rust 迁移说明](docs/rust-migration.md)。

## 社区

欢迎加入 [LINUX DO](https://linux.do/)，一个「新的理想型社区」。

## 许可

[Apache-2.0](LICENSE)
