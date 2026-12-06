#!/usr/bin/env bash
set -euo pipefail

desktop_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
crate_dir="$desktop_dir/rust/toolconfig-bridge"

for tool in go cargo rust-anything; do
  command -v "$tool" >/dev/null || { printf 'Required tool missing: %s\n' "$tool" >&2; exit 1; }
done

cd "$desktop_dir"
go test ./internal/toolconfig
cargo fmt --manifest-path "$desktop_dir/rust/proxy-config/Cargo.toml" -- --check
cargo clippy --manifest-path "$desktop_dir/rust/proxy-config/Cargo.toml" -- -D warnings
cargo test --manifest-path "$desktop_dir/rust/proxy-config/Cargo.toml"
rust-anything build "$crate_dir"
rust-anything gate "$crate_dir"

for mode in old shadow new; do
  (
    cd "$crate_dir/go/shadow"
    RUST_ANYTHING_UNIT_TOOLCONFIG_BRIDGE='' RUST_ANYTHING_MODE="$mode" go test -count=1 -v ./...
  )
done

(
  cd "$crate_dir/go/shadow"
  RUST_ANYTHING_UNIT_TOOLCONFIG_BRIDGE=original RUST_ANYTHING_MODE=new go test -count=1 ./...
)

rust-anything bench "$crate_dir"
