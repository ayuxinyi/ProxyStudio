//! All unsafe code is confined to this allocator-matched, synchronous C ABI.
use std::ffi::{CStr, CString, c_char, c_int};

unsafe extern "C" {
    pub(super) fn ps_system_services(error: *mut *mut c_char) -> *mut c_char;
    pub(super) fn ps_system_read(id: *const c_char, error: *mut *mut c_char) -> *mut c_char;
    pub(super) fn ps_system_prepare(
        value: *const c_char,
        exists: c_int,
        enabled: c_int,
        http: *const c_char,
        http_port: c_int,
        socks: *const c_char,
        socks_port: c_int,
        error: *mut *mut c_char,
    ) -> *mut c_char;
    pub(super) fn ps_system_status(
        value: *const c_char,
        exists: c_int,
        error: *mut *mut c_char,
    ) -> *mut c_char;
    pub(super) fn ps_system_equal(
        left: *const c_char,
        left_exists: c_int,
        right: *const c_char,
        right_exists: c_int,
    ) -> c_int;
    pub(super) fn ps_system_write(
        id: *const c_char,
        before: *const c_char,
        before_exists: c_int,
        after: *const c_char,
        after_exists: c_int,
        error: *mut *mut c_char,
    ) -> c_int;
}

pub(super) fn string(value: &str) -> Result<CString, String> {
    CString::new(value).map_err(|_| "原生参数包含无效空字符".into())
}

pub(super) fn result(call: impl FnOnce(*mut *mut c_char) -> *mut c_char) -> Result<String, String> {
    let mut error = std::ptr::null_mut();
    let pointer = call(&mut error);
    // SAFETY: the shared bridge returns separate strdup allocations or NULL.
    // Each non-null allocation is read as a NUL-terminated string and freed once
    // using the same C allocator, including the result on an error path.
    unsafe {
        let output = if !error.is_null() {
            let message = CStr::from_ptr(error).to_string_lossy().into_owned();
            libc::free(error.cast());
            Err(message)
        } else if pointer.is_null() {
            Err("系统配置接口未返回结果".into())
        } else {
            Ok(CStr::from_ptr(pointer).to_string_lossy().into_owned())
        };
        if !pointer.is_null() {
            libc::free(pointer.cast());
        }
        output
    }
}

pub(super) fn write(
    id: &CString,
    before: &CString,
    before_exists: bool,
    after: &CString,
    after_exists: bool,
) -> Result<(), String> {
    let mut error = std::ptr::null_mut();
    // SAFETY: all inputs remain owned NUL-terminated strings throughout the call;
    // the out pointer is initialized to NULL and owned only by this invocation.
    let ok = unsafe {
        ps_system_write(
            id.as_ptr(),
            before.as_ptr(),
            before_exists.into(),
            after.as_ptr(),
            after_exists.into(),
            &mut error,
        )
    };
    if !error.is_null() {
        // SAFETY: non-null errors are strdup allocations owned by the caller.
        let message = unsafe { CStr::from_ptr(error).to_string_lossy().into_owned() };
        // SAFETY: free matches the bridge's strdup allocator, exactly once.
        unsafe { libc::free(error.cast()) };
        return Err(message);
    }
    if ok == 0 {
        return Err("系统代理配置未能提交，请刷新状态并检查备份".into());
    }
    Ok(())
}
