use crate::reader::{Backend, Process};
use windows_sys::Win32::Foundation::{
    CloseHandle, ERROR_INSUFFICIENT_BUFFER, FILETIME, GetLastError, HANDLE,
};
use windows_sys::Win32::System::Threading::{
    GetExitCodeProcess, GetProcessTimes, OpenProcess, PROCESS_QUERY_LIMITED_INFORMATION,
    QueryFullProcessImageNameW,
};

pub(crate) struct Windows;
pub(crate) struct OwnedProcess(HANDLE);

impl Backend for Windows {
    type Handle = OwnedProcess;

    fn open(&self, pid: u32) -> Result<OwnedProcess, u32> {
        // SAFETY: only query-limited rights are requested, with inheritance off.
        // A non-null owned handle is closed exactly once by OwnedProcess::drop.
        let handle = unsafe { OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, pid) };
        if handle.is_null() {
            // SAFETY: capture the failing call's thread-local error immediately.
            Err(unsafe { GetLastError() })
        } else {
            Ok(OwnedProcess(handle))
        }
    }
}

impl Drop for OwnedProcess {
    fn drop(&mut self) {
        // SAFETY: this unique, non-null handle came from a successful OpenProcess
        // and has not escaped or been manually closed.
        unsafe { CloseHandle(self.0) };
    }
}

impl Process for OwnedProcess {
    fn creation_time(&self) -> Result<u64, u32> {
        let mut created = FILETIME {
            dwLowDateTime: 0,
            dwHighDateTime: 0,
        };
        let (mut exited, mut kernel, mut user) = (created, created, created);
        // SAFETY: the handle is live and every out pointer is a distinct, valid
        // FILETIME allocation for the duration of the synchronous call.
        if unsafe { GetProcessTimes(self.0, &mut created, &mut exited, &mut kernel, &mut user) }
            == 0
        {
            // SAFETY: no other OS call intervenes before reading GetLastError.
            return Err(unsafe { GetLastError() });
        }
        Ok(u64::from(created.dwHighDateTime) << 32 | u64::from(created.dwLowDateTime))
    }

    fn exit_code(&self) -> Result<u32, u32> {
        let mut code = 0;
        // SAFETY: live owned handle and a writable DWORD out parameter.
        if unsafe { GetExitCodeProcess(self.0, &mut code) } == 0 {
            // SAFETY: immediately reads this failing call's thread-local error.
            Err(unsafe { GetLastError() })
        } else {
            Ok(code)
        }
    }

    fn image_path(&self) -> Result<Vec<u16>, u32> {
        let mut path = vec![0_u16; 32768];
        let mut length = path.len() as u32;
        // SAFETY: buffer capacity and length are both 32768 UTF-16 code units;
        // the API writes at most that capacity. Flag 0 requests a Win32 path.
        if unsafe { QueryFullProcessImageNameW(self.0, 0, path.as_mut_ptr(), &mut length) } == 0 {
            // SAFETY: immediately captures the failed query's last error.
            return Err(unsafe { GetLastError() });
        }
        if length as usize > path.len() {
            return Err(ERROR_INSUFFICIENT_BUFFER);
        }
        path.truncate(length as usize);
        Ok(path)
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn reads_current_process_on_windows() -> Result<(), Box<dyn std::error::Error>> {
        let pid = std::process::id();
        let first = crate::identity(pid)?;
        let second = crate::identity(pid)?;
        assert_eq!(first, second);
        assert_eq!(first.pid, pid);
        assert!(first.birth.parse::<u64>()? > 0);
        assert!(!first.path.is_empty());
        Ok(())
    }

    #[test]
    fn invalid_process_id_is_an_open_error_on_windows() {
        let error = crate::identity(u32::MAX).expect_err("invalid PID");
        assert_eq!(error.stage, crate::ErrorStage::Open);
        assert!(error.code.is_some());
    }
}
