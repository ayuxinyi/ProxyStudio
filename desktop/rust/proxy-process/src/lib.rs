//! Read-only identity acquisition. This does not verify an approved identity,
//! enumerate descendants, open a terminating handle, or authorize an operation.
#![deny(unsafe_op_in_unsafe_fn)]

#[cfg(any(windows, test, feature = "test-support"))]
mod reader;
#[cfg(windows)]
mod windows;

#[cfg(any(test, feature = "test-support"))]
pub mod test_support;

use serde::Serialize;

/// Narrow projection of the existing Go ProcessNode; FILETIME stays a decimal
/// string, without Unix-time conversion or loss through a JavaScript number.
#[derive(Clone, Debug, Eq, PartialEq, Serialize)]
pub struct ProcessIdentity {
    pub pid: u32,
    pub birth: String,
    pub path: String,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum ErrorStage {
    Unsupported,
    Open,
    CreationTime,
    ExitCode,
    Exited,
    ImagePath,
}

#[derive(Clone, Debug, Eq, PartialEq, Serialize)]
pub struct IdentityError {
    pub stage: ErrorStage,
    pub code: Option<u32>,
}

impl std::fmt::Display for IdentityError {
    fn fmt(&self, output: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        // Do not log executable paths or reformat localized Windows messages as
        // if they were the old Go error API. The OS code remains available.
        write!(output, "process identity {:?}", self.stage)?;
        if let Some(code) = self.code {
            write!(output, " (Windows error {code})")?;
        }
        Ok(())
    }
}

impl std::error::Error for IdentityError {}

pub fn identity(pid: u32) -> Result<ProcessIdentity, IdentityError> {
    #[cfg(windows)]
    {
        reader::read(pid, &windows::Windows)
    }
    #[cfg(not(windows))]
    {
        let _ = pid;
        Err(IdentityError {
            stage: ErrorStage::Unsupported,
            code: None,
        })
    }
}

#[cfg(all(test, not(windows)))]
mod host_tests {
    #[test]
    fn unsupported_host_does_not_return_a_synthetic_native_identity() {
        let error = super::identity(std::process::id()).expect_err("Windows only");
        assert_eq!(error.stage, super::ErrorStage::Unsupported);
        assert_eq!(error.code, None);
    }
}
