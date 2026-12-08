// Both development binaries exercise the production FFI's error ownership.
#[allow(dead_code)]
#[path = "../../src/ffi.rs"]
mod ffi;

#[repr(C)]
#[derive(Default)]
pub(crate) struct Report {
    pub creates: u32,
    pub requests: u32,
    pub frees: u32,
    pub preferences: u32,
    pub violations: u32,
    pub create_flags: u32,
    pub request_flags: u32,
    pub query_flags: u32,
    pub free_flags: u32,
    pub create_status: i32,
    pub request_status: i32,
}

unsafe extern "C" {
    fn ps_check_begin(mode: std::ffi::c_int);
    fn ps_check_report() -> Report;
}

pub(crate) fn invoke(mode: i32, invalid: Option<bool>) -> Result<(String, Report), String> {
    // SAFETY: each binary invokes this synchronously on its main thread; the
    // previous call releases its authorization before resetting private state.
    unsafe { ps_check_begin(mode) };
    let id = ffi::string("authorization-check-not-a-real-service")?;
    let empty = ffi::string("")?;
    let broken = ffi::string("!")?;
    let before = if invalid == Some(false) {
        &broken
    } else {
        &empty
    };
    let after = if invalid == Some(true) {
        &broken
    } else {
        &empty
    };
    let outcome = ffi::write(
        &id,
        before,
        invalid == Some(false),
        after,
        invalid == Some(true),
    );
    // SAFETY: returns only the matching repr(C) plain value, with no pointers.
    let report = unsafe { ps_check_report() };
    let error = outcome.map_or_else(Ok, |_| Err("native write fence was bypassed".to_owned()))?;
    Ok((error, report))
}
