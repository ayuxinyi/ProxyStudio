# ProxyStudio

已开始支持 **macOS Apple Silicon MVP**：按网络服务管理系统手动代理、Git/npm 用户配置、终端命令复制，以及修改前备份和恢复。macOS 使用系统原生授权，数据保存在用户的 Application Support 目录。

macOS 源码构建需要 Apple Silicon Mac、Xcode 命令行工具、Go 1.26+ 和 Node.js 22+：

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

需要 Go 1.26+、Node.js 22+。

```powershell
cd desktop/frontend
npm ci
npm run build
cd ..
go build -tags desktop,production -ldflags "-w -s -H windowsgui -X main.version=3.6.0" -o ProxyStudio.exe .
```

也可以用 `wails build`。测试：`go test ./...`。图标由 `desktop/build/make_icon.py` 生成。旧版技术说明见 [docs/notes-v3.4.md](docs/notes-v3.4.md)，仓库里还保留了最早的 PowerShell 版（`ProxyManager.ps1`）。

</details>

## Rust 渐进迁移

已完成配置安全修复、Rust 纯策略核心及 macOS Git/npm 只读适配；当前应用默认仍使用 Go/Wails，下一阶段接入 Tauri 只读调用。
迁移边界、验证命令和后续阶段见 [Rust 迁移说明](docs/rust-migration.md)。

## 社区

欢迎加入 [LINUX DO](https://linux.do/)，一个「新的理想型社区」。

## 许可

[Apache-2.0](LICENSE)
