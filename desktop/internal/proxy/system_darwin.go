package proxy

/*
#cgo LDFLAGS: -framework Foundation -framework SystemConfiguration -framework Security
#include "system_darwin.h"
*/
import "C"

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"unsafe"
)

// MacSystem uses native preferences and authorization APIs. It never invokes a
// shell or handles an administrator password in the application process.
type MacSystem struct{}

var _ SystemConfiguration = MacSystem{}

func nativeResult(result, nativeErr *C.char) ([]byte, error) {
	if result != nil {
		defer C.free(unsafe.Pointer(result))
	}
	if nativeErr != nil {
		defer C.free(unsafe.Pointer(nativeErr))
		return nil, errors.New(C.GoString(nativeErr))
	}
	if result == nil {
		return nil, errors.New("系统配置接口未返回结果")
	}
	return []byte(C.GoString(result)), nil
}

func validServiceID(id string) error {
	if id == "" || len(id) > 256 || strings.ContainsAny(id, "\x00\r\n") {
		return errors.New("网络服务标识无效，请重新选择网络服务")
	}
	return nil
}

func nativeValue(v Value) (string, C.int, error) {
	if !v.Exists {
		if len(v.Items) != 0 || v.Kind != "" {
			return "", 0, errors.New("空系统代理配置格式无效")
		}
		return "", 0, nil
	}
	if v.Kind != "plist" || len(v.Items) != 1 || len(v.Items[0]) > 4<<20 {
		return "", 0, errors.New("系统代理配置格式无效")
	}
	if _, err := base64.StdEncoding.DecodeString(v.Items[0]); err != nil {
		return "", 0, errors.New("系统代理配置编码无效")
	}
	return v.Items[0], 1, nil
}

func (MacSystem) Services(ctx context.Context) ([]NetworkService, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var nativeErr *C.char
	result := C.ps_system_services(&nativeErr)
	data, err := nativeResult(result, nativeErr)
	if err != nil {
		return nil, err
	}
	var services []NetworkService
	if err = json.Unmarshal(data, &services); err != nil {
		return nil, errors.New("无法解析系统网络服务列表")
	}
	return services, nil
}

func (MacSystem) Read(ctx context.Context, id string) (Value, error) {
	if err := ctx.Err(); err != nil {
		return Value{}, err
	}
	if err := validServiceID(id); err != nil {
		return Value{}, err
	}
	serviceID := C.CString(id)
	defer C.free(unsafe.Pointer(serviceID))
	var nativeErr *C.char
	result := C.ps_system_read(serviceID, &nativeErr)
	data, err := nativeResult(result, nativeErr)
	if err != nil {
		return Value{}, err
	}
	var value Value
	if err = json.Unmarshal(data, &value); err != nil {
		return Value{}, errors.New("无法解析系统代理配置")
	}
	return value, nil
}

func (MacSystem) Prepare(current Value, enabled bool, cfg Settings) (Value, error) {
	value, exists, err := nativeValue(current)
	if err != nil {
		return Value{}, err
	}
	var httpHost, socksHost string
	var httpPort, socksPort int
	if enabled {
		if err = validateSettings(cfg); err != nil {
			return Value{}, err
		}
		host, port, _ := net.SplitHostPort(cfg.HTTP)
		httpHost, httpPort = host, mustPort(port)
		if cfg.SOCKS != "" {
			host, port, _ = net.SplitHostPort(cfg.SOCKS)
			socksHost, socksPort = host, mustPort(port)
		}
	}
	input, http, socks := C.CString(value), C.CString(httpHost), C.CString(socksHost)
	defer C.free(unsafe.Pointer(input))
	defer C.free(unsafe.Pointer(http))
	defer C.free(unsafe.Pointer(socks))
	var nativeErr *C.char
	on := C.int(0)
	if enabled {
		on = 1
	}
	result := C.ps_system_prepare(input, exists, on, http, C.int(httpPort), socks, C.int(socksPort), &nativeErr)
	data, err := nativeResult(result, nativeErr)
	if err != nil {
		return Value{}, err
	}
	var next Value
	if err = json.Unmarshal(data, &next); err != nil {
		return Value{}, errors.New("无法解析待写入的系统代理配置")
	}
	return next, nil
}

func mustPort(value string) int {
	// Called only after ValidateEndpoint has checked the range and syntax.
	n, _ := strconv.Atoi(value)
	return n
}

func (MacSystem) Status(current Value) (bool, string, error) {
	value, exists, err := nativeValue(current)
	if err != nil {
		return false, "", err
	}
	input := C.CString(value)
	defer C.free(unsafe.Pointer(input))
	var nativeErr *C.char
	result := C.ps_system_status(input, exists, &nativeErr)
	data, err := nativeResult(result, nativeErr)
	if err != nil {
		return false, "", err
	}
	var status struct {
		Enabled bool   `json:"enabled"`
		Summary string `json:"summary"`
	}
	if err = json.Unmarshal(data, &status); err != nil {
		return false, "", errors.New("无法解析系统代理状态")
	}
	return status.Enabled, status.Summary, nil
}

func (MacSystem) Equal(left, right Value) bool {
	a, aExists, err := nativeValue(left)
	if err != nil {
		return false
	}
	b, bExists, err := nativeValue(right)
	if err != nil {
		return false
	}
	first, second := C.CString(a), C.CString(b)
	defer C.free(unsafe.Pointer(first))
	defer C.free(unsafe.Pointer(second))
	return C.ps_system_equal(first, aExists, second, bExists) != 0
}

func (MacSystem) Write(ctx context.Context, id string, before, after Value) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validServiceID(id); err != nil {
		return err
	}
	a, aExists, err := nativeValue(before)
	if err != nil {
		return fmt.Errorf("原系统代理配置无效: %w", err)
	}
	b, bExists, err := nativeValue(after)
	if err != nil {
		return fmt.Errorf("目标系统代理配置无效: %w", err)
	}
	serviceID, first, second := C.CString(id), C.CString(a), C.CString(b)
	defer C.free(unsafe.Pointer(serviceID))
	defer C.free(unsafe.Pointer(first))
	defer C.free(unsafe.Pointer(second))
	var nativeErr *C.char
	ok := C.ps_system_write(serviceID, first, aExists, second, bExists, &nativeErr)
	if nativeErr != nil {
		defer C.free(unsafe.Pointer(nativeErr))
		return errors.New(C.GoString(nativeErr))
	}
	if ok == 0 {
		return errors.New("系统代理配置未能提交，请刷新状态并检查备份")
	}
	return nil
}
