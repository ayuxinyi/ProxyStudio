package snapshotpolicy

import "testing"

func TestSnapshotCompatibilityContract(t *testing.T) {
	for _, tc := range []struct {
		current            string
		version            int
		platform, service  string
		system, compatible bool
		reason             string
	}{
		{"windows", 3, "", "", false, true, ""},
		{"windows", 3, "windows", "", true, true, ""},
		{"darwin", 4, "darwin", "wifi-id", true, true, ""},
		{"darwin", 4, "darwin", "", false, true, ""},
		{"darwin", 3, "", "", false, false, "此备份属于其他平台，不能在当前平台恢复"},
		{"darwin", 4, "", "", false, false, "此备份属于其他平台，不能在当前平台恢复"},
		{"windows", 4, "windows", "", false, false, "备份格式不兼容，请使用创建备份的原版本恢复"},
		{"darwin", 5, "darwin", "wifi-id", true, false, "备份格式不兼容，请使用创建备份的原版本恢复"},
		{"darwin", 4, "darwin", "", true, false, "备份缺少网络服务标识，不能安全恢复"},
	} {
		compatible, reason := SnapshotCompatibility(tc.current, tc.version, tc.platform, tc.service, tc.system)
		if compatible != tc.compatible || reason != tc.reason {
			t.Fatalf("unexpected compatibility for %+v: %v %q", tc, compatible, reason)
		}
	}
}

func TestFieldValidationContractAndOrder(t *testing.T) {
	for _, tc := range []struct {
		scope           string
		allowed, exists bool
		count           int
		message         string
	}{
		{"npm", false, true, 0, "快照包含未知字段"},
		{"npm", true, true, 0, "快照字段值无效"},
		{"git", true, true, 2, ""},
		{"npm", true, true, 2, "快照包含无效多值字段"},
		{"environment", true, false, 2, "快照包含无效多值字段"},
		{"system", true, true, 1, ""},
		{"windows", true, false, 0, ""},
	} {
		err := ValidateFieldValue(tc.scope, tc.allowed, tc.exists, tc.count)
		message := ""
		if err != nil {
			message = err.Error()
		}
		if message != tc.message {
			t.Fatalf("unexpected field validation for %+v: %q", tc, message)
		}
	}
}
