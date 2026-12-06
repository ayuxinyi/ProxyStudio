# proxy-core

Shared Rust business rules for the future desktop backend. This crate uses only
the Rust standard library and forbids unsafe code. It performs no environment,
filesystem, subprocess or network operations.

- `endpoint`: address syntax and error ordering compatible with the Go reference.
- `terminal`: POSIX/PowerShell command generation, reusing endpoint validation.
- `snapshot`: platform/version compatibility and per-field shape validation.

Snapshot callers must still validate scope/field allowlists, duplicate scopes,
file targets, network services and native system configuration payloads. The
field validator's allowlist decision and item count are backend-derived values,
not trusted IPC input. JSON parsing and snapshot persistence remain in Go.

`endpoint-core`, `terminal-bridge` and `snapshot-bridge` contain temporary FFI
calibration entries. The current app retains the default Go/Wails path. A future
Tauri backend can depend directly on this crate without those bridges.

Run all pure-unit calibration checks from the repository root:

```sh
./desktop/scripts/check-rust-core.sh
```

The separate `proxy-config` crate handles Git/npm output decoding with serde;
`proxy-tools` adds macOS read-only tool/path adapters. Their IO acceptance entry
is `./desktop/scripts/check-rust-readonly.sh` and is not part of this pure core.

Set `PROXYSTUDIO_TEST_PWSH` to a PowerShell executable if it is not on `PATH`.
The terminal runtime tests explicitly skip PowerShell acceptance when neither
that variable nor a supported executable is available.
