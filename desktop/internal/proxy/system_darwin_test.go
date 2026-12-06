package proxy

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

func plistFixture(entries string) Value {
	xml := `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict>` + entries + `</dict></plist>`
	return Value{Exists: true, Kind: "plist", Items: []string{base64.StdEncoding.EncodeToString([]byte(xml))}}
}

const preservedProxyFields = `
<key>ExceptionsList</key><array><string>*.internal.example</string><string>localhost</string></array>
<key>ExcludeSimpleHostnames</key><integer>1</integer>
<key>ProxyAutoConfigURLString</key><string>https://pac.example/proxy.pac</string>
<key>ProxyAutoConfigJavaScript</key><string>function FindProxyForURL() { return "DIRECT"; }</string>
<key>FTPEnable</key><integer>1</integer>
<key>UnknownData</key><data>AAECAw==</data>
<key>UnknownDate</key><date>2025-12-01T01:02:03Z</date>
<key>UnknownNested</key><dict><key>list</key><array><string>keep</string><integer>7</integer></array></dict>`

func TestMacPreparePreservesFullProxyDictionary(t *testing.T) {
	system := MacSystem{}
	before := plistFixture(preservedProxyFields + `
<key>HTTPEnable</key><integer>0</integer><key>HTTPProxy</key><string>old.example</string><key>HTTPPort</key><integer>8080</integer>
<key>HTTPSEnable</key><integer>0</integer><key>HTTPSProxy</key><string>old.example</string><key>HTTPSPort</key><integer>8080</integer>
<key>SOCKSEnable</key><integer>1</integer><key>SOCKSProxy</key><string>old-socks.example</string><key>SOCKSPort</key><integer>1080</integer>
<key>ProxyAutoConfigEnable</key><integer>1</integer><key>ProxyAutoDiscoveryEnable</key><integer>1</integer>`)
	settings := Settings{HTTP: "[::1]:7897", SOCKS: "localhost:7898"}
	after, err := system.Prepare(before, true, settings)
	if err != nil {
		t.Fatal(err)
	}
	want := plistFixture(preservedProxyFields + `
<key>HTTPEnable</key><integer>1</integer><key>HTTPProxy</key><string>::1</string><key>HTTPPort</key><integer>7897</integer>
<key>HTTPSEnable</key><integer>1</integer><key>HTTPSProxy</key><string>::1</string><key>HTTPSPort</key><integer>7897</integer>
<key>SOCKSEnable</key><integer>1</integer><key>SOCKSProxy</key><string>localhost</string><key>SOCKSPort</key><integer>7898</integer>
<key>ProxyAutoConfigEnable</key><integer>0</integer><key>ProxyAutoDiscoveryEnable</key><integer>0</integer>`)
	if !system.Equal(want, after) {
		t.Fatal("unrelated PAC, bypass, or native property-list values changed")
	}
	if system.Equal(before, after) {
		t.Fatal("enable produced no change")
	}
	if on, summary, err := system.Status(after); err != nil || !on || strings.Contains(summary, "PAC 已启用") || strings.Contains(summary, "pac.example") {
		t.Fatalf("unexpected enabled status: on=%v summary=%q err=%v", on, summary, err)
	}
}

func TestMacDisablePreservesAutomaticProxiesAndAddresses(t *testing.T) {
	system := MacSystem{}
	fields := preservedProxyFields + `
<key>HTTPProxy</key><string>proxy.example</string><key>HTTPPort</key><integer>80</integer>
<key>ProxyAutoConfigEnable</key><integer>1</integer><key>ProxyAutoDiscoveryEnable</key><integer>1</integer>`
	before := plistFixture(fields + `<key>HTTPEnable</key><integer>1</integer><key>HTTPSEnable</key><integer>1</integer><key>SOCKSEnable</key><integer>1</integer>`)
	after, err := system.Prepare(before, false, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	want := plistFixture(fields + `<key>HTTPEnable</key><integer>0</integer><key>HTTPSEnable</key><integer>0</integer><key>SOCKSEnable</key><integer>0</integer>`)
	if !system.Equal(want, after) {
		t.Fatal("disable changed automatic configuration or retained addresses")
	}
	if on, summary, err := system.Status(after); err != nil || on || !strings.Contains(summary, "PAC 已启用") || !strings.Contains(summary, "自动发现已启用") {
		t.Fatalf("unexpected disabled status: on=%v summary=%q err=%v", on, summary, err)
	}
}

func TestMacEmptySOCKSDisablesOldSOCKSWithoutDeletingDefinition(t *testing.T) {
	system := MacSystem{}
	before := plistFixture(`<key>SOCKSEnable</key><integer>1</integer><key>SOCKSProxy</key><string>keep.example</string><key>SOCKSPort</key><integer>1080</integer>`)
	after, err := system.Prepare(before, true, Settings{HTTP: "localhost:7897"})
	if err != nil {
		t.Fatal(err)
	}
	want := plistFixture(`
<key>SOCKSEnable</key><integer>0</integer><key>SOCKSProxy</key><string>keep.example</string><key>SOCKSPort</key><integer>1080</integer>
<key>HTTPEnable</key><integer>1</integer><key>HTTPProxy</key><string>localhost</string><key>HTTPPort</key><integer>7897</integer>
<key>HTTPSEnable</key><integer>1</integer><key>HTTPSProxy</key><string>localhost</string><key>HTTPSPort</key><integer>7897</integer>
<key>ProxyAutoConfigEnable</key><integer>0</integer><key>ProxyAutoDiscoveryEnable</key><integer>0</integer>`)
	if !system.Equal(want, after) {
		t.Fatal("empty SOCKS setting left SOCKS enabled or deleted its definition")
	}
}

func TestMacRefusesAuthenticatedProxyReplacement(t *testing.T) {
	system := MacSystem{}
	for _, field := range []string{
		`<key>HTTPUser</key><string>original-user</string>`,
		`<key>HTTPSUser</key><string>original-user</string>`,
		`<key>SOCKSUser</key><string>original-user</string>`,
		`<key>HTTPPassword</key><string>original-secret</string>`,
		`<key>HTTPSProxyAuthenticated</key><integer>1</integer>`,
	} {
		before := plistFixture(field)
		if _, err := system.Prepare(before, true, Settings{HTTP: "localhost:7897"}); err == nil || !strings.Contains(err.Error(), "认证") || strings.Contains(err.Error(), "original-") {
			t.Fatalf("authenticated proxy was accepted or sensitive data leaked: %v", err)
		}
		if _, err := system.Prepare(before, false, Settings{}); err != nil {
			t.Fatal("disable should retain authentication fields", err)
		}
	}
	if _, err := system.Prepare(plistFixture(`<key>HTTPUser</key><string></string><key>HTTPProxyAuthenticated</key><integer>0</integer>`), true, Settings{HTTP: "localhost:7897"}); err != nil {
		t.Fatal("empty or disabled authentication marker should be preserved", err)
	}
}

func TestMacPropertyListValidationAndEquality(t *testing.T) {
	system := MacSystem{}
	valid := plistFixture(`<key>HTTPEnable</key><integer>1</integer><key>ExceptionsList</key><array><string>localhost</string></array>`)
	reordered := plistFixture(`<key>ExceptionsList</key><array><string>localhost</string></array><key>HTTPEnable</key><integer>1</integer>`)
	if !system.Equal(valid, reordered) || !system.Equal(Value{}, Value{}) || system.Equal(Value{}, plistFixture("")) {
		t.Fatal("equality must compare native dictionaries and distinguish missing configuration")
	}
	for _, value := range []Value{
		{Exists: true, Kind: "json", Items: []string{"{}"}},
		{Exists: true, Kind: "plist", Items: []string{"!invalid-base64!"}},
		{Exists: true, Kind: "plist", Items: []string{base64.StdEncoding.EncodeToString([]byte("invalid property list"))}},
		{Exists: true, Kind: "plist", Items: []string{base64.StdEncoding.EncodeToString([]byte(`<plist version="1.0"><array/></plist>`))}},
		{Exists: true, Kind: "plist", Items: []string{}},
		{Exists: false, Items: []string{"hidden"}},
	} {
		if _, err := system.Prepare(value, false, Settings{}); err == nil {
			t.Fatal("invalid property list accepted by Prepare")
		}
		if _, _, err := system.Status(value); err == nil {
			t.Fatal("invalid property list accepted by Status")
		}
		if system.Equal(value, value) {
			t.Fatal("invalid property list considered equal")
		}
		// Both native and Go validation happen before AuthorizationCopyRights.
		if err := system.Write(context.Background(), "nonexistent-service", valid, value); err == nil {
			t.Fatal("invalid property list accepted by Write")
		}
	}
	if _, err := system.Prepare(Value{}, true, Settings{HTTP: "localhost:80;touch"}); err == nil {
		t.Fatal("invalid endpoint accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := system.Write(ctx, "nonexistent-service", Value{}, valid); err == nil {
		t.Fatal("canceled context reached authorization")
	}
}

func TestMacNetworkServicesReadOnly(t *testing.T) {
	system := MacSystem{}
	services, err := system.Services(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	read := 0
	for _, service := range services {
		if service.ID == "" || service.Name == "" || seen[service.ID] {
			t.Fatal("network services must have unique stable IDs and display names")
		}
		seen[service.ID] = true
		value, err := system.Read(context.Background(), service.ID)
		if err != nil {
			// Some services (for example VPN or bridge devices) have no proxy protocol.
			t.Logf("unmanaged network service %q: %v", service.Name, err)
			continue
		}
		if _, _, err := system.Status(value); err != nil || !system.Equal(value, value) {
			t.Fatal("native read did not produce a valid complete dictionary", err)
		}
		read++
	}
	if len(services) > 0 && read == 0 {
		t.Fatal("no network service proxy configuration was readable")
	}
	t.Logf("read %d of %d current network service configurations without authorization or writes", read, len(services))
}
