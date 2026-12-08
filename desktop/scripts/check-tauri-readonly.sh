#!/bin/bash
set -euo pipefail

if [[ "$(uname -s)" != Darwin ]]; then
  echo "Tauri 只读入口当前仅支持 macOS。" >&2
  exit 1
fi

desktop_root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$desktop_root/frontend"
for tool in bun cargo git node npm; do
  command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }
done

bun install --frozen-lockfile --ignore-scripts
bun run check
bun run build
cargo fmt --manifest-path src-tauri/Cargo.toml --check
cargo clippy --locked --manifest-path src-tauri/Cargo.toml --all-targets --features custom-protocol -- -D warnings
cargo test --locked --manifest-path src-tauri/Cargo.toml --features custom-protocol
cargo build --locked --manifest-path src-tauri/Cargo.toml --features custom-protocol --example ipc_check
ipc_executable="$(cargo metadata --manifest-path src-tauri/Cargo.toml --format-version 1 --no-deps | bun -e 'process.stdout.write(JSON.parse(await Bun.stdin.text()).target_directory)')/debug/examples/ipc_check"
PROXYSTUDIO_TAURI_IPC="$ipc_executable" bun run test:contract
bun run build:tauri
echo "Tauri 只读契约、隔离配置及桌面构建通过；MockRuntime 不代表原生 GUI 验收。"
