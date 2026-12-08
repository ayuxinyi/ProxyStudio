#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
for unit in endpoint terminal snapshot toolconfig; do
  "$script_dir/check-rust-$unit.sh"
done
