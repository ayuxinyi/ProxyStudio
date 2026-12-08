//! Synthetic API outcomes only; not a native Windows acceptance backend.
#![forbid(unsafe_code)]

use crate::reader::{Backend, Process};
use crate::{IdentityError, ProcessIdentity};
use serde::Deserialize;
use std::{cell::RefCell, rc::Rc};

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default, rename_all = "camelCase", deny_unknown_fields)]
pub struct Fixture {
    pub pid: u32,
    pub high: u32,
    pub low: u32,
    pub exit_code: Option<u32>,
    pub path: Vec<u16>,
    pub fail: String,
    pub error: Option<u32>,
}

struct FixtureBackend {
    value: Fixture,
    calls: Rc<RefCell<Vec<String>>>,
}
struct FixtureProcess {
    value: Fixture,
    calls: Rc<RefCell<Vec<String>>>,
}

impl FixtureProcess {
    fn step(&self, name: &str) -> Result<(), u32> {
        self.calls.borrow_mut().push(name.into());
        if self.value.fail == name {
            Err(self.value.error.unwrap_or(5))
        } else {
            Ok(())
        }
    }
}

impl Backend for FixtureBackend {
    type Handle = FixtureProcess;
    fn open(&self, _pid: u32) -> Result<FixtureProcess, u32> {
        self.calls.borrow_mut().push("open".into());
        if self.value.fail == "open" {
            return Err(self.value.error.unwrap_or(5));
        }
        Ok(FixtureProcess {
            value: self.value.clone(),
            calls: self.calls.clone(),
        })
    }
}

impl Drop for FixtureProcess {
    fn drop(&mut self) {
        self.calls.borrow_mut().push("close".into());
    }
}

impl Process for FixtureProcess {
    fn creation_time(&self) -> Result<u64, u32> {
        self.step("times")?;
        Ok(u64::from(self.value.high) << 32 | u64::from(self.value.low))
    }
    fn exit_code(&self) -> Result<u32, u32> {
        self.step("exitCode")?;
        Ok(self.value.exit_code.unwrap_or(259))
    }
    fn image_path(&self) -> Result<Vec<u16>, u32> {
        self.step("imagePath")?;
        Ok(self.value.path.clone())
    }
}

pub fn run(value: Fixture) -> (Result<ProcessIdentity, IdentityError>, Vec<String>) {
    let calls = Rc::new(RefCell::new(Vec::new()));
    let pid = value.pid;
    let result = crate::reader::read(
        pid,
        &FixtureBackend {
            value,
            calls: calls.clone(),
        },
    );
    let calls = calls.borrow().clone();
    (result, calls)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ErrorStage;

    #[test]
    fn all_errors_close_only_an_opened_handle_and_stop_later_queries() {
        for (fail, stage, expected) in [
            ("open", ErrorStage::Open, vec!["open"]),
            (
                "times",
                ErrorStage::CreationTime,
                vec!["open", "times", "close"],
            ),
            (
                "exitCode",
                ErrorStage::ExitCode,
                vec!["open", "times", "exitCode", "close"],
            ),
            (
                "imagePath",
                ErrorStage::ImagePath,
                vec!["open", "times", "exitCode", "imagePath", "close"],
            ),
        ] {
            let (result, calls) = run(Fixture {
                fail: fail.into(),
                error: Some(5),
                ..Fixture::default()
            });
            let error = result.expect_err("injected error");
            assert_eq!(error.stage, stage);
            assert_eq!(error.code, Some(5));
            assert_eq!(calls, expected);
        }
    }

    #[test]
    fn exited_process_does_not_read_path_or_return_identity() {
        for code in [0, 1, 258, 260, u32::MAX] {
            let (result, calls) = run(Fixture {
                exit_code: Some(code),
                ..Fixture::default()
            });
            let error = result.expect_err("not STILL_ACTIVE");
            assert_eq!(error.stage, ErrorStage::Exited);
            assert_eq!(error.code, Some(1168));
            assert_eq!(calls, ["open", "times", "exitCode", "close"]);
        }
    }

    #[test]
    fn filetime_and_utf16_keep_the_original_representation() -> Result<(), IdentityError> {
        let (identity, calls) = run(Fixture {
            pid: u32::MAX,
            high: u32::MAX,
            low: u32::MAX,
            path: vec![0x43, 0x3a, 0x5c, 0xd83d, 0xde80, 0xd800, 0, 0x78],
            ..Fixture::default()
        });
        let identity = identity?;
        assert_eq!(identity.birth, u64::MAX.to_string());
        assert_eq!(identity.path, "C:\\🚀�");
        assert_eq!(identity.pid, u32::MAX);
        assert_eq!(calls, ["open", "times", "exitCode", "imagePath", "close"]);
        Ok(())
    }

    #[test]
    fn json_birth_is_a_string_and_empty_path_is_not_fabricated()
    -> Result<(), Box<dyn std::error::Error>> {
        let (identity, _) = run(Fixture::default());
        assert_eq!(
            serde_json::to_value(identity?)?,
            serde_json::json!({"pid":0,"birth":"0","path":""})
        );
        Ok(())
    }
}
