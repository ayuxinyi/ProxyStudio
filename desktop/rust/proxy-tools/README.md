# proxy-tools

Read-only macOS Git/npm adapter, prepared for the next Tauri integration phase.
Go/Wails remains the default application backend. This crate is macOS-only;
Windows native behavior is not implemented or verified here.

`ReadOnlyTools::target` locates the same user config as `MacCLIStore::Target`.
`ReadOnlyTools::read` reads the same two proxy fields and returns the existing
`exists`/`items` shape. Only `Scope::Git` and `Scope::Npm` are supported; no
set/delete/restore/system-proxy methods are exposed.

- Direct executable invocation; no shell or profile loading. PATH/Homebrew
  discovery resolves tool symlinks and rejects relative PATH hits as Go does.
- Git: explicit file, `--no-includes`, NUL-delimited multivalues.
- npm: installed standard npm CLI for the user path, and its own INI parser for
  raw values. It still requires Node/npm; this phase does not replace INI parsing
  with a Rust approximation or remove those runtime dependencies.
- Shared `proxy-config` handles output decoding. No unsafe code in this crate;
  this does not assert that third-party dependencies contain no unsafe code.
- Tokio handles async pipes and process waiting, an eight-second per-command
  deadline and one-second pipe drain after exit. Timeouts kill and reap the
  direct child. Dropping a read kills its direct child; inherited descendant
  pipes cannot indefinitely block completion. Descendant process-tree control
  remains a later native-platform concern.
- Failed commands expose only the executable name and status. Success values
  can contain credentials, as in the Go contract; do not log them.

The optional path override is for a backend-selected file, not unrestricted
frontend IPC input. The included `proxy-readonly-check` binary is a JSON-lines
calibration harness, not the desktop entry point or a public IPC service. The
acceptance tests supply synthetic files and isolate HOME, XDG and npm cache/logs.
npm itself may create diagnostic cache/log files even for reads; those go to
temporary scratch space, outside the configuration tree checked for mutations.

From the repository root on macOS with Go, Cargo, Git, Node and standard npm on
PATH:

```sh
./desktop/scripts/check-rust-readonly.sh
```

This runs Clippy, four process-lifecycle tests, and 82 Go/Rust calls against real
tools and failure fixtures. Configuration contents, permissions, symlinks and
directory entries must remain unchanged. No real proxy settings are written.
