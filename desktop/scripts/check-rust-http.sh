#!/usr/bin/env bash
set -euo pipefail
[[ $# -eq 0 && "$(uname -s)" == Darwin ]] || { echo '只支持 macOS，无参数；仅使用本地代理及 TLS 夹具。' >&2; exit 1; }
desktop_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for tool in cargo go python3; do command -v "$tool" >/dev/null || { echo "缺少工具：$tool" >&2; exit 1; }; done
manifest="$desktop_root/rust/proxy-network/Cargo.toml"
cargo fmt --manifest-path "$manifest" --check
cargo clippy --locked --manifest-path "$manifest" --all-targets --features test-support -- -D warnings
cargo test --locked --manifest-path "$manifest" --all-targets --features test-support
cargo build --locked --manifest-path "$manifest" --features test-support --bin proxy-http-check
target="$(cargo metadata --locked --manifest-path "$manifest" --format-version 1 --no-deps | python3 -c 'import json,sys;print(json.load(sys.stdin)["target_directory"])')"
cd "$desktop_root"
PROXYSTUDIO_RUST_HTTP="$target/debug/proxy-http-check" go test -race -tags=desktop,production ./internal/proxy -run '^TestRustHTTPProxyMatchesGo$' -timeout 120s -count=1 -v
