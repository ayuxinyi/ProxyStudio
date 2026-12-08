#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 0 ]] || { echo '不接受参数；只运行身份读取边界检查，不执行进程操作。' >&2; exit 1; }
desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for tool in cargo go python3; do command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }; done
manifest="$desktop_root/rust/proxy-process/Cargo.toml"
cargo fmt --manifest-path "$manifest" --check
cargo clippy --locked --manifest-path "$manifest" --all-targets -- -D warnings
cargo clippy --locked --manifest-path "$manifest" --all-targets --features test-support -- -D warnings
cargo test --locked --manifest-path "$manifest" --all-targets --features test-support
cargo clippy --locked --manifest-path "$manifest" --target x86_64-pc-windows-msvc --all-targets --features test-support -- -D warnings
cargo build --locked --manifest-path "$manifest" --features test-support --bins
target="$(cargo metadata --manifest-path "$manifest" --format-version 1 --no-deps | python3 -c 'import json,sys;print(json.load(sys.stdin)["target_directory"])')"
python3 "$desktop_root/scripts/verify-rust-process.py" "$target/debug/proxy-process-check" "$target/debug/proxy-process-read"
