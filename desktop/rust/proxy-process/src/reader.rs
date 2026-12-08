#![forbid(unsafe_code)]

use crate::{ErrorStage, IdentityError, ProcessIdentity};

pub(crate) trait Process {
    fn creation_time(&self) -> Result<u64, u32>;
    fn exit_code(&self) -> Result<u32, u32>;
    fn image_path(&self) -> Result<Vec<u16>, u32>;
}

pub(crate) trait Backend {
    type Handle: Process;
    fn open(&self, pid: u32) -> Result<Self::Handle, u32>;
}

#[cfg(any(windows, test, feature = "test-support"))]
pub(crate) fn read(pid: u32, backend: &impl Backend) -> Result<ProcessIdentity, IdentityError> {
    let failure = |stage| {
        move |code| IdentityError {
            stage,
            code: Some(code),
        }
    };
    // The handle stays owned until this function returns, including every error.
    // All reads target that same opened object; PID is never reopened midway.
    let process = backend.open(pid).map_err(failure(ErrorStage::Open))?;
    let created = process
        .creation_time()
        .map_err(failure(ErrorStage::CreationTime))?;
    let exit_code = process.exit_code().map_err(failure(ErrorStage::ExitCode))?;
    if exit_code != 259 {
        return Err(IdentityError {
            stage: ErrorStage::Exited,
            code: Some(1168),
        });
    }
    let path = process
        .image_path()
        .map_err(failure(ErrorStage::ImagePath))?;
    // Match windows.UTF16ToString: stop at the first NUL and replace isolated
    // UTF-16 surrogates. No case-folding, path cleanup or identity approval here.
    let end = path
        .iter()
        .position(|unit| *unit == 0)
        .unwrap_or(path.len());
    Ok(ProcessIdentity {
        pid,
        birth: created.to_string(),
        path: String::from_utf16_lossy(&path[..end]),
    })
}
