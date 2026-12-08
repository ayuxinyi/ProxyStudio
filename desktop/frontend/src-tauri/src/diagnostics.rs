use std::ffi::OsString;
use std::io::Write;

pub(crate) fn requested(args: &[OsString]) -> Result<bool, &'static str> {
    if !args.iter().any(|arg| arg == "--diagnose") {
        return Ok(false);
    }
    if args.len() != 1 {
        return Err("--diagnose 必须单独使用，不能与数据目录、写入或菜单栏参数混用");
    }
    Ok(true)
}

pub(crate) fn print() -> i32 {
    let dependencies = proxy_tools::runtime_dependencies();
    let code = if dependencies["allResolved"].as_bool() == Some(true) {
        0
    } else {
        1
    };
    let report = serde_json::json!({
        "schemaVersion":1,"application":"ProxyStudio","version":env!("CARGO_PKG_VERSION"),
        "platform":"darwin","architecture":std::env::consts::ARCH,
        "checkKind":"pathsOnly","dependencies":dependencies,
    });
    let mut output = std::io::stdout().lock();
    if writeln!(output, "{report}")
        .and_then(|()| output.flush())
        .is_err()
    {
        eprintln!("无法输出运行依赖诊断");
        return 1;
    }
    code
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn diagnostic_mode_is_explicit_and_cannot_mix_with_application_options() {
        assert_eq!(requested(&[]), Ok(false));
        assert_eq!(requested(&["--enable-tray".into()]), Ok(false));
        assert_eq!(requested(&["--diagnose".into()]), Ok(true));
        for args in [
            vec!["--diagnose", "--diagnose"],
            vec!["--diagnose", "--enable-write"],
            vec!["--enable-tray", "--diagnose"],
            vec!["--diagnose", "--data-dir", "/ignored"],
            vec!["--diagnose", "unexpected"],
        ] {
            assert!(requested(&args.into_iter().map(OsString::from).collect::<Vec<_>>()).is_err());
        }
    }
}
