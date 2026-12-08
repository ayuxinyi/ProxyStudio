use super::*;

fn plist(fields: &str) -> Value {
    let xml = format!(r#"<?xml version="1.0"?><plist version="1.0"><dict>{fields}</dict></plist>"#);
    Value {
        exists: true,
        items: Some(vec![STANDARD.encode(xml)]),
        kind: "plist".into(),
    }
}

#[test]
fn preserves_native_types_and_pac_definitions() -> Result<(), String> {
    let preserved = r#"<key>ExceptionsList</key><array><string>*.internal</string></array><key>UnknownData</key><data>AAEC</data><key>UnknownDate</key><date>2025-12-01T01:02:03Z</date><key>UnknownNested</key><dict><key>x</key><integer>7</integer></dict><key>ProxyAutoConfigURLString</key><string>https://pac.invalid/proxy</string>"#;
    let before = plist(&format!(
        "{preserved}<key>ProxyAutoConfigEnable</key><integer>1</integer>"
    ));
    let after = prepare(&before, true, "[::1]:7897", "localhost:7898")?;
    let expected = plist(&format!(
        "{preserved}<key>ProxyAutoConfigEnable</key><integer>0</integer><key>ProxyAutoDiscoveryEnable</key><integer>0</integer><key>HTTPEnable</key><integer>1</integer><key>HTTPSEnable</key><integer>1</integer><key>SOCKSEnable</key><integer>1</integer><key>HTTPProxy</key><string>::1</string><key>HTTPSProxy</key><string>::1</string><key>HTTPPort</key><integer>7897</integer><key>HTTPSPort</key><integer>7897</integer><key>SOCKSProxy</key><string>localhost</string><key>SOCKSPort</key><integer>7898</integer>"
    ));
    assert!(equal(&after, &expected));
    assert!(status(&after)?.enabled);
    assert!(!status(&after)?.summary.contains("PAC 已启用"));
    let disabled = prepare(&before, false, "", "")?;
    assert!(status(&disabled)?.summary.contains("PAC 已启用"));
    assert!(!status(&disabled)?.enabled);
    Ok(())
}

#[test]
fn invalid_or_authenticated_dictionaries_are_not_replaced() -> Result<(), String> {
    for key in ["HTTPUser", "HTTPSUser", "SOCKSUser", "HTTPPassword"] {
        let value = plist(&format!(
            "<key>{key}</key><string>synthetic-secret</string>"
        ));
        let error = prepare(&value, true, "localhost:80", "")
            .expect_err("authentication must be preserved");
        assert!(error.contains("认证"));
        assert!(!error.contains("synthetic-secret"));
        assert!(prepare(&value, false, "", "").is_ok());
    }
    for value in [
        Value::text("not-plist"),
        Value {
            exists: true,
            items: Some(vec![STANDARD.encode("broken")]),
            kind: "plist".into(),
        },
        Value {
            exists: false,
            items: Some(vec!["hidden".into()]),
            kind: "".into(),
        },
    ] {
        assert!(status(&value).is_err());
        assert!(prepare(&value, false, "", "").is_err());
        assert!(!equal(&value, &value));
        // Invalid dictionaries are rejected before the shared bridge requests authorization.
        assert!(write("invalid-service", &value, &value).is_err());
    }
    assert!(prepare(&Value::default(), true, "bad;touch", "").is_err());
    Ok(())
}

#[test]
fn actual_network_services_are_read_only() -> Result<(), String> {
    let services = services()?;
    let mut ids = std::collections::BTreeSet::new();
    for service in services {
        assert!(!service.id.is_empty());
        assert!(ids.insert(service.id.clone()));
        if let Ok(value) = read(&service.id) {
            status(&value)?;
            assert!(equal(&value, &value));
        }
    }
    Ok(())
}
