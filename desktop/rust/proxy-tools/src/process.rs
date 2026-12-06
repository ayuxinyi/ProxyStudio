use std::ffi::OsStr;
use std::path::Path;
use std::process::Stdio;
use std::time::Duration;

use tokio::io::AsyncReadExt;
use tokio::process::Command;
use tokio::time::timeout;

pub(crate) struct RunResult {
    pub output: String,
    pub code: i32,
    failed: bool,
    timed_out: bool,
}

impl RunResult {
    pub fn check(&self, executable: &Path) -> Result<(), String> {
        let name = executable.file_name().unwrap_or_default().to_string_lossy();
        if self.timed_out {
            return Err(format!("{name} 执行取消或超时"));
        }
        if self.failed {
            // Never expose stderr or stdout on failure: either can contain proxy
            // credentials, npm tokens or untrusted configuration content.
            return Err(format!("{name} 执行失败（退出码 {}）", self.code));
        }
        Ok(())
    }
}

pub(crate) async fn run<I, S>(executable: &Path, args: I, deadline: Duration) -> RunResult
where
    I: IntoIterator<Item = S>,
    S: AsRef<OsStr>,
{
    let failed = || RunResult {
        output: String::new(),
        code: -1,
        failed: true,
        timed_out: false,
    };
    let mut command = Command::new(executable);
    command
        .args(args)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true);
    let Ok(mut child) = command.spawn() else {
        return failed();
    };
    let (Some(mut stdout), Some(mut stderr)) = (child.stdout.take(), child.stderr.take()) else {
        let _ = child.kill().await;
        return failed();
    };
    let mut output = Vec::new();
    let mut errors = Vec::new();
    let mut code = -1;
    let completion = timeout(deadline, async {
        let streams = async {
            tokio::try_join!(
                stdout.read_to_end(&mut output),
                stderr.read_to_end(&mut errors)
            )?;
            Ok::<_, std::io::Error>(())
        };
        tokio::pin!(streams);
        let mut captured = false;
        let status = tokio::select! {
            status = child.wait() => status?,
            result = &mut streams => {
                result?;
                captured = true;
                child.wait().await?
            }
        };
        code = status.code().unwrap_or(-1);
        // Match Go's WaitDelay: descendants holding the output pipes cannot
        // indefinitely retain a completed read, or an async reader thread.
        let drained = captured
            || matches!(
                timeout(Duration::from_secs(1), &mut streams).await,
                Ok(Ok(()))
            );
        Ok::<_, std::io::Error>(drained)
    })
    .await;
    let timed_out = completion.is_err();
    let drained = matches!(completion, Ok(Ok(true)));
    if !drained {
        let _ = child.kill().await;
    }
    RunResult {
        output: proxy_config::decode_go_utf8(&output),
        code,
        failed: code != 0 || !drained,
        timed_out,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Instant;

    #[tokio::test]
    async fn timeout_is_bounded_and_does_not_expose_output() {
        let start = Instant::now();
        let result = run(Path::new("/bin/sleep"), ["5"], Duration::from_millis(40)).await;
        assert_eq!(
            result.check(Path::new("/bin/sleep")),
            Err("sleep 执行取消或超时".into())
        );
        assert!(start.elapsed() < Duration::from_secs(2));
    }

    #[tokio::test]
    async fn failures_redact_both_output_streams() {
        let result = run(
            Path::new("/bin/sh"),
            [
                "-c",
                "printf synthetic-secret; printf synthetic-secret >&2; exit 7",
            ],
            Duration::from_secs(2),
        )
        .await;
        assert_eq!(
            result.check(Path::new("/bin/sh")),
            Err("sh 执行失败（退出码 7）".into())
        );
    }

    #[tokio::test]
    async fn inherited_pipe_is_closed_after_wait_delay() {
        let start = Instant::now();
        let result = run(
            Path::new("/bin/sh"),
            ["-c", "sleep 2 & exit 0"],
            Duration::from_secs(4),
        )
        .await;
        assert_eq!(
            result.check(Path::new("/bin/sh")),
            Err("sh 执行失败（退出码 0）".into())
        );
        assert!(start.elapsed() < Duration::from_millis(1800));
    }

    #[tokio::test]
    async fn dropping_a_read_kills_and_reaps_its_child() -> Result<(), Box<dyn std::error::Error>> {
        struct PidFile(std::path::PathBuf);
        impl Drop for PidFile {
            fn drop(&mut self) {
                let _ = std::fs::remove_file(&self.0);
            }
        }
        let stamp = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)?
            .as_nanos();
        let pid_file = PidFile(
            std::env::temp_dir().join(format!("proxystudio-cancel-{}-{stamp}", std::process::id())),
        );
        let args = vec![
            std::ffi::OsString::from("-c"),
            std::ffi::OsString::from("echo $$ > \"$1\"; exec /bin/sleep 10"),
            std::ffi::OsString::from("cancel-test"),
            pid_file.0.clone().into_os_string(),
        ];
        let task =
            tokio::spawn(
                async move { run(Path::new("/bin/sh"), args, Duration::from_secs(10)).await },
            );
        let pid = timeout(Duration::from_secs(2), async {
            loop {
                if let Ok(pid) = std::fs::read_to_string(&pid_file.0)
                    && pid.trim().parse::<u32>().is_ok()
                {
                    break pid.trim().to_owned();
                }
                tokio::time::sleep(Duration::from_millis(10)).await;
            }
        })
        .await;
        task.abort();
        let _ = task.await;
        let pid = pid?;
        timeout(Duration::from_secs(2), async {
            loop {
                let status = Command::new("/bin/kill")
                    .args(["-0", &pid])
                    .stdout(Stdio::null())
                    .stderr(Stdio::null())
                    .status()
                    .await?;
                if !status.success() {
                    return Ok::<_, std::io::Error>(());
                }
                tokio::time::sleep(Duration::from_millis(10)).await;
            }
        })
        .await??;
        Ok(())
    }
}
