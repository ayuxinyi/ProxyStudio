// Package snapshotpolicy contains the pure part of snapshot validation. Callers
// still validate paths, scope membership and native configuration payloads.
package snapshotpolicy

import "errors"

func SnapshotCompatibility(currentPlatform string, version int, platform, networkService string, readableSystem bool) (bool, string) {
	if version == 3 && platform == "" {
		platform = "windows"
	}
	if platform != currentPlatform {
		return false, "此备份属于其他平台，不能在当前平台恢复"
	}
	if currentPlatform == "windows" && version == 3 {
		return true, ""
	}
	if currentPlatform == "darwin" && version == 4 {
		if readableSystem && networkService == "" {
			return false, "备份缺少网络服务标识，不能安全恢复"
		}
		return true, ""
	}
	return false, "备份格式不兼容，请使用创建备份的原版本恢复"
}

// ValidateFieldValue receives the actual item count and the caller's field
// allowlist decision. It does not replace the platform's native payload checks.
func ValidateFieldValue(scope string, allowed, exists bool, itemCount int) error {
	if !allowed {
		return errors.New("快照包含未知字段")
	}
	if exists && itemCount == 0 {
		return errors.New("快照字段值无效")
	}
	if scope != "git" && itemCount > 1 {
		return errors.New("快照包含无效多值字段")
	}
	return nil
}
