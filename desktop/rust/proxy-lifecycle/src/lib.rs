//! Route native macOS Quit through the application's existing exit policy.
#![cfg(target_os = "macos")]
#![deny(unsafe_op_in_unsafe_fn)]

use std::io::Write;
use std::panic::{AssertUnwindSafe, catch_unwind};
use std::sync::{Arc, Mutex};

type ExitRequest = Arc<dyn Fn() + Send + Sync>;
static REQUEST: Mutex<Option<ExitRequest>> = Mutex::new(None);

unsafe extern "C" {
    fn ps_route_application_termination(request: extern "C" fn()) -> i32;
}

extern "C" fn request_exit() {
    // No lock crosses the callback, and no Rust panic may unwind into AppKit.
    let result = catch_unwind(AssertUnwindSafe(|| {
        let request = REQUEST
            .lock()
            .unwrap_or_else(|error| error.into_inner())
            .clone();
        if let Some(request) = request {
            request();
        }
    }));
    if result.is_err() {
        let _ = writeln!(
            std::io::stderr().lock(),
            "lifecycle: native exit request failed; termination canceled"
        );
    }
}

/// Install once on the actual AppKit delegate, before accepting UI operations.
/// The native bridge keeps only a static function pointer. The owned callback
/// remains valid until `clear` during normal application exit.
pub fn install(request: impl Fn() + Send + Sync + 'static) -> Result<(), &'static str> {
    {
        let mut current = REQUEST
            .lock()
            .map_err(|_| "native exit callback lock poisoned")?;
        if current.is_some() {
            return Err("native exit routing is already installed");
        }
        *current = Some(Arc::new(request));
    }
    // SAFETY: the C ABI accepts a process-lifetime function pointer only. It
    // checks the main thread and current delegate before changing its method.
    let installed = unsafe { ps_route_application_termination(request_exit) };
    if installed != 1 {
        clear();
        return Err("cannot install native exit routing on the current macOS delegate");
    }
    Ok(())
}

/// Release the captured application handle after the exit policy allows exit.
pub fn clear() {
    REQUEST
        .lock()
        .unwrap_or_else(|error| error.into_inner())
        .take();
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicUsize, Ordering};

    #[test]
    fn rejected_install_releases_ownership_and_callback_never_unwinds_or_holds_lock() {
        let calls = Arc::new(AtomicUsize::new(0));
        let owned = calls.clone();
        // Cargo's test worker is not AppKit's main thread: fail before NSApp use.
        assert!(
            install(move || {
                owned.fetch_add(1, Ordering::Relaxed);
            })
            .is_err()
        );
        assert_eq!(Arc::strong_count(&calls), 1);
        request_exit();
        assert_eq!(calls.load(Ordering::Relaxed), 0);

        let owned = calls.clone();
        *REQUEST.lock().unwrap() = Some(Arc::new(move || {
            assert!(REQUEST.try_lock().is_ok());
            owned.fetch_add(1, Ordering::Relaxed);
        }));
        assert!(install(|| {}).is_err());
        request_exit();
        assert_eq!(calls.load(Ordering::Relaxed), 1);
        clear();
        assert_eq!(Arc::strong_count(&calls), 1);
        *REQUEST.lock().unwrap() = Some(Arc::new(|| panic!("synthetic callback failure")));
        request_exit();
        clear();
        assert!(REQUEST.lock().unwrap().is_none());
    }
}
