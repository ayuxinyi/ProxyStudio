#[allow(dead_code)]
#[path = "../../src/ffi.rs"]
mod ffi;

use serde_json::Value;
use std::ffi::{c_char, c_int};

unsafe extern "C" {
    fn ps_transaction_begin(mode: c_int, error: *mut *mut c_char) -> *mut c_char;
    fn ps_transaction_report(error: *mut *mut c_char) -> *mut c_char;
}

fn config(value: &Value) -> Result<(std::ffi::CString, bool), String> {
    let encoded = value["encoded"].as_str().ok_or("missing encoded config")?;
    let exists = value["exists"].as_bool().ok_or("missing config presence")?;
    Ok((ffi::string(encoded)?, exists))
}

pub(crate) fn equal(left: &Value, right: &Value) -> Result<bool, String> {
    let (left, left_exists) = config(left)?;
    let (right, right_exists) = config(right)?;
    // SAFETY: all strings are owned, NUL-terminated plists. This pure bridge
    // entrypoint neither accesses OS state nor retains input buffers.
    Ok(unsafe {
        ffi::ps_system_equal(
            left.as_ptr(),
            left_exists.into(),
            right.as_ptr(),
            right_exists.into(),
        ) != 0
    })
}

pub(crate) fn invoke(mode: i32) -> Result<(Result<(), String>, Value), String> {
    // SAFETY: cases run serially on the main thread. The hook resets only after
    // the preceding report verified that no leases, locks or auth remain live.
    let input = ffi::result(|error| unsafe { ps_transaction_begin(mode, error) })?;
    let input: Value = serde_json::from_str(&input).map_err(|error| error.to_string())?;
    let (before, before_exists) = config(&input["before"])?;
    let (target, target_exists) = config(&input["target"])?;
    let id = ffi::string("synthetic-selected-id")?;
    let outcome = ffi::write(&id, &before, before_exists, &target, target_exists);
    // SAFETY: report returns a separate strdup allocation, consumed by the
    // production FFI's matching libc free, exactly like its error messages.
    let report = ffi::result(|error| unsafe { ps_transaction_report(error) })?;
    Ok((
        outcome,
        serde_json::from_str(&report).map_err(|error| error.to_string())?,
    ))
}
