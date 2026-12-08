# 第二十阶段：Git/npm 事务锁归属

## 范围与已复现问题

2026-12-07，在 `dev_safety_rust` 继续第十九阶段之后的文件事务边界验证。
本阶段使用真实 Git/Node/npm，但 HOME、配置、缓存、工作目录及备份均在临时
目录中；Go 与 Rust 服务均注入合成系统存储，不请求真实授权或写入网络代理。

原 Go 和 Rust 实现都会独占创建目标的 `.lock`，在私有暂存文件完成 CLI 操作，
再把 `.lock` 重命名为配置。但如果在暂存期间将原锁移走、在同一路径放入另一
文件或符号链接，两端都会提交替换后的对象。回读虽然能报告失败，原配置已经
被替换。Go 的失败清理还会无条件删除该路径，可能移除另一个写入者的锁或空目录。

新增隔离回归先在未修复的两端复现：28 个场景中 18 个失败，正常写入及已有锁
的对照通过。由具体失败推动修复，没有修改参考结果来迁就 Rust 行为。

## 修复

- Rust 的 `Lock::owns_path()` 比较持有描述符与 `.lock` 路径的设备号、inode
  及普通文件类型；提交前和失败清理复用同一检查。
- Go 的 `ownsConfigLock()` 比较打开文件与 `Lstat` 的对象身份及普通文件类型；
  同样在提交和清理前检查。描述符保持打开直到重命名或清理结束，避免提前关闭
  后旧 inode 被回收复用。成功重命名后仍检查显式关闭的结果。
- 锁被移除、替换为其他文件、符号链接或目录时，提交前返回
  `用户配置锁已被其他程序替换，请刷新后重试`，不提交替换对象。
  CLI 已经失败时保留原有 CLI 错误，但清理不得删除替换后的锁。
- 保留原服务报告结构和“失败，可能部分生效”提示，不改变快照格式、恢复范围、
  npm 原始值语义、权限保留、Go/Wails 默认入口或 Rust 显式写入开关。

变动集中在 Go/Rust 的锁归属检查及同一份隔离契约测试，没有新增依赖或重构
解析器、网络原生桥接、界面或服务 API。Go 参考入口因同一个已确认缺陷同步修复，
仍保留用于差分和回退。

## 回归矩阵

`desktop/internal/proxy/cli_lock_darwin_test.go` 对 Go、Rust 两端的 Git、npm 各运行：

| 场景 | 预期 |
| --- | --- |
| 正常写入 | 更新代理，保留其他字段和权限，移除本次锁 |
| 开始前已有锁 | 拒绝写入，保留外部锁及原配置 |
| 暂存期间替换为普通文件 | 拒绝提交，保留外部文件及原配置 |
| 替换为符号链接 | 拒绝提交，保留链接本身及其目标哨兵 |
| 替换为空目录 | 拒绝提交和误清理，保留外部目录 |
| 暂存期间移走锁 | 拒绝提交，不重建锁或修改原配置 |
| 替换锁后 CLI 失败 | 保留 CLI 失败结果，不删除外部锁 |

共 28 个场景。失败路径同时核对原配置的字节、inode 和权限；每个场景还核对
无关 CLI 范围不变、私有暂存文件已清理、修改前备份只包含本次范围及原代理值，
合成系统写入尝试为 0。

## 复验

需要 macOS、Go 1.26+、Rust 1.97+、Git、Node 和标准 npm；工具均需位于 PATH。
从仓库根目录执行：

```sh
cargo build --locked --manifest-path desktop/rust/proxy-service/Cargo.toml \
  --features test-support --bin proxy-service-check
service_target="$(cargo metadata --locked \
  --manifest-path desktop/rust/proxy-service/Cargo.toml --format-version 1 --no-deps |
  python3 -c 'import json,sys;print(json.load(sys.stdin)["target_directory"])')"
(cd desktop && PROXYSTUDIO_RUST_SERVICE="$service_target/debug/proxy-service-check" \
  go test -race -tags=desktop,production -count=1 -v ./internal/proxy \
  -run '^(TestMacCLITransactionLockOwnership|TestRustServiceCLITransactionLockOwnership)$')
```

`check-rust-writes.sh` 已把两端测试纳入原有写入回归入口。
未设置 `PROXYSTUDIO_RUST_SERVICE` 时，Rust 场景明确跳过，不能据此认定跨实现通过。
本轮额外运行完整 Go race／vet、原有 Go/Rust 隔离读写差分、Rust 检查、Tauri／
前端实际 IPC 回归，以及第十九阶段原生事务检查。具体结果与真实配置前后指纹
保存在 `/tmp/proxystudio-stage20-final-result.json`。

本机最终结果：28 项锁归属场景通过；Go 全包 race／vet、Go/Rust 真实 Git/npm
只读对照、服务差分和双向快照恢复通过。Rust 工具层 10 项、服务层 2 项、原生
验收守卫 8 项，Python 24 项、Tauri 13 项、前端／实际 IPC 71 项及原生事务
20 场景通过；格式、Clippy、Vue 类型及常规 Tauri 构建通过。
五个真实配置路径和磁盘中的 8 个网络服务代理记录前后不变。
HTTP/TCP 的两个可选 Go/Rust 差分本轮未启用，明确保留为跳过，未计入通过。

## 保留边界

身份检查与最终 `rename`／失败清理的 `unlink` 之间仍存在文件系统竞态；它们不
构成原子的 compare-and-swap，也不防御任意非合作进程对同一 inode 的直接篡改。
npm 本身仍不遵循应用锁协议，修改配置期间应避免同时运行 npm config 或手动编辑。
本阶段只保证在检查时发现已经发生的锁替换并停止提交／清理，不宣称消除全部竞争。

真实系统授权取消／拒绝、活动网络变化、菜单栏／最小化、最低系统版本和签名
分发仍待独立验收；Windows 原生验收继续暂缓。没有提交、推送、切换默认后端或发布。
