# ProxyStudio

> 反重力（Antigravity）登不上？命令行代理不生效？试试这个。

ProxyStudio 是 Windows 上 v2rayN / Clash 等代理软件的**「开关面板」**：一键把代理端口填到系统代理、Git、npm、命令行等地方，或者只让某个软件带着代理启动，省去到处手动改设置。

![ProxyStudio 截图](docs/screenshot.png)

## 下载

到 [Releases](https://github.com/xxll569/ProxyStudio/releases) 下载 `ProxyStudio-v*.exe`，双击运行即可。无需安装、无需管理员权限。

> ProxyStudio 本身不提供代理，请先打开 v2rayN / Clash 并连上节点。

## 能做什么

| 功能 | 说明 |
| --- | --- |
| 一键开关代理 | 大按钮一键开 / 关；系统代理、Git、npm、命令行也能单独开关 |
| 自动识别代理软件 | 按「谁在监听端口」识别正在运行的 v2rayN、Clash Verge、Sing-box 等，自动填好端口 |
| 单独给某个软件走代理 | 不改系统设置，只让指定程序（Antigravity、Cursor、VS Code……）带着代理启动 |
| 流量统计 | 按应用统计今天 / 近 7 天 / 本月的用量 |
| 改坏了能撤销 | 每次修改前自动备份，可一键撤销，或恢复到任意一次之前的状态 |

## 常见问题

**开启代理后，命令行还是不生效？**

- 已经打开的终端不会生效：开启「命令行」后，要把终端（包括 VS Code、IDEA 里的终端）完全关掉再重新打开。
- 只开「系统代理」对命令行无效，命令行工具一般只认环境变量（「命令行」这一项）。
- 不想重开终端：在「代理开关」页底部复制 PowerShell 命令，粘贴到当前窗口立即生效。
- `ping` 永远不走代理，测试请用 `curl -I https://www.google.com`。

**Antigravity（反重力）、Cursor、Claude 等登录不了？**

- 这类软件很多不读系统代理：在「应用启动」里添加它，用 ProxyStudio 的「启动」按钮打开（先关掉已打开的窗口）。
- 登录会跳转到浏览器，浏览器那一步也要能访问 Google，确保「系统代理」开着。
- Google / Anthropic 的服务不支持香港等地区节点，换成美国、日本、新加坡等节点。
- 终极办法：在 v2rayN / Clash 里开启 TUN 模式。

**Git 还是很慢？** 只对 `https://` 地址生效，`git@github.com:` 这种 SSH 地址不走这里的代理。

**突然全部断网？** 多半是代理软件被关掉了但代理开关还开着，点大按钮关闭即可。

## 从源码构建

需要 Go 1.23+、Node.js 18+。

```powershell
cd desktop/frontend
npm install
npm run build
cd ..
go build -tags desktop,production -ldflags "-w -s -H windowsgui" -o ProxyStudio.exe .
```

也可以使用 `wails build`。测试：`go test ./...`。图标由 `desktop/build/make_icon.py` 生成。

旧版详细技术说明见 [docs/notes-v3.4.md](docs/notes-v3.4.md)；仓库中还保留了最初的 PowerShell 版（`ProxyManager.ps1`）。

## 许可

见 [LICENSE](LICENSE)。
