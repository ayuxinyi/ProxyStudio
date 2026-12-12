#!/usr/bin/env bash
set -euo pipefail

desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [[ "$(uname -s)" != Darwin ]]; then
  echo 'Rust 写入试点当前仅支持 macOS；不代表 Windows 原生适配。' >&2
  exit 1
fi
for tool in bun cargo go git node npm xcrun; do
  command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }
done

# No production system writes: IPC and differential tests inject a synthetic
# system store and confine real Git/npm to temporary HOME/config directories.
for crate in proxy-lifecycle proxy-native proxy-tools proxy-service; do
  manifest="$desktop_root/rust/$crate/Cargo.toml"
  rust_flags=(--all-targets)
  if [[ "$crate" == proxy-service ]]; then rust_flags+=(--features test-support); fi
  cargo fmt --manifest-path "$manifest" --check
  cargo clippy --locked --manifest-path "$manifest" "${rust_flags[@]}" -- -D warnings
  cargo test --locked --manifest-path "$manifest" "${rust_flags[@]}"
done

native_check_root="$(mktemp -d "${TMPDIR:-/tmp}/proxystudio-termination-check.XXXXXX")"
trap 'rm -rf -- "$native_check_root"' EXIT
xcrun clang -fobjc-arc -Wall -Wextra -Werror \
  "$desktop_root/rust/proxy-lifecycle/src/termination.m" \
  "$desktop_root/rust/proxy-lifecycle/tests/native_termination.m" \
  -framework AppKit -o "$native_check_root/native-termination-check"
"$native_check_root/native-termination-check"

cargo build --locked --manifest-path "$desktop_root/rust/proxy-service/Cargo.toml" --features test-support --bin proxy-service-check
service_executable="$(cargo metadata --manifest-path "$desktop_root/rust/proxy-service/Cargo.toml" --format-version 1 --no-deps | bun -e 'process.stdout.write(JSON.parse(await Bun.stdin.text()).target_directory)')/debug/proxy-service-check"
(cd "$desktop_root" && PROXYSTUDIO_RUST_SERVICE="$service_executable" go test -race -tags=desktop,production -count=1 -v ./internal/proxy -run '^(TestRustService|TestMacCLITransactionLockOwnership)')

cd "$desktop_root/frontend"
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
echo 'Rust 快照、事务、恢复、隔离 Go/Rust 差分和 IPC 通过；真实授权及 GUI 验收仍需单独完成。'
