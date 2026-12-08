#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 0 ]] || { echo '仅准备授权验收入口，不接受执行参数。' >&2; exit 1; }
[[ "$(uname -s)" == Darwin ]] || { echo '需要 macOS。' >&2; exit 1; }
desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for tool in cargo python3; do command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }; done
manifest="$desktop_root/rust/proxy-native/authorization-check/Cargo.toml"
cargo build --locked --manifest-path "$manifest" --features interactive-check --bin proxy-authorization-prompt
target="$(cargo metadata --manifest-path "$manifest" --format-version 1 --no-deps | python3 -c 'import json,sys;print(json.load(sys.stdin)["target_directory"])')"
# Preparation never requests authorization. Only the frozen launcher's explicit
# request action forwards production's flags; all preferences writes stay fenced.
python3 "$desktop_root/scripts/rust-authorization-prompt.py" prepare "$target/debug/proxy-authorization-prompt"
