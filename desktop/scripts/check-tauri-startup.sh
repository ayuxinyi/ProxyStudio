#!/usr/bin/env bash
set -euo pipefail

[[ "$(uname -s)" == Darwin ]] || { echo '启动自检需要 macOS。' >&2; exit 1; }
desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for tool in bun cargo python3; do
  command -v "$tool" >/dev/null || { echo "缺少构建工具：$tool" >&2; exit 1; }
done
cd "$desktop_root/frontend"
bun run check
bun run build
cargo build --locked --manifest-path src-tauri/Cargo.toml --features custom-protocol --bin proxystudio-readonly
target="$(cargo metadata --manifest-path src-tauri/Cargo.toml --format-version 1 --no-deps | bun -e 'process.stdout.write(JSON.parse(await Bun.stdin.text()).target_directory)')"
python3 "$desktop_root/scripts/verify-tauri-startup.py" "$target/debug/proxystudio-readonly"
