#!/usr/bin/env bash
set -euo pipefail

desktop_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
crate_dir="$desktop_dir/rust/proxy-tools"

if [[ "$(uname -s)" != Darwin ]]; then
  printf 'The read-only adapter currently targets macOS; native Windows acceptance is a later phase.\n' >&2
  exit 1
fi
for tool in go cargo git node npm; do
  command -v "$tool" >/dev/null || { printf 'Required tool missing: %s\n' "$tool" >&2; exit 1; }
done

cargo fmt --manifest-path "$crate_dir/Cargo.toml" -- --check
cargo clippy --manifest-path "$crate_dir/Cargo.toml" --all-targets -- -D warnings
cargo test --manifest-path "$crate_dir/Cargo.toml"
cargo build --manifest-path "$crate_dir/Cargo.toml" --bin proxy-readonly-check

cd "$desktop_dir"
PROXYSTUDIO_RUST_READONLY="$crate_dir/target/debug/proxy-readonly-check" \
  go test -tags=desktop,production -count=1 -v ./internal/proxy -run '^TestRustReadOnly'
