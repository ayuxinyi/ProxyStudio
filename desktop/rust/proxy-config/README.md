# proxy-config

Pure decoding of user-scoped Git/npm output. No filesystem, environment,
subprocess or network access; unsafe code is forbidden. `serde`/`serde_json` are
used for the JSON boundary, leaving the std-only `proxy-core` independent.

- Git preserves NUL-separated multivalues, embedded newlines and explicit empties.
- npm preserves absent versus empty values and rejects unsupported value types.
- Go JSON behavior is retained for duplicate keys, isolated UTF-16 surrogates and
  invalid UTF-8 bytes from config files.

`toolconfig-bridge` is a temporary FFI calibration entry. `proxy-tools` uses this
crate directly; the desktop app still uses the equivalent Go reference.

From the repository root:

```sh
./desktop/scripts/check-rust-toolconfig.sh
```
