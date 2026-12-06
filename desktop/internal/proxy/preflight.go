//go:build windows

package proxy

import (
	"errors"
	"fmt"
	"net"
	"time"
)

func checkLaunchEndpoints(app ManagedApp, settings Settings) error {
	if err := validateSettings(settings); err != nil {
		return err
	}
	decision, err := resolveMode(app)
	if err != nil {
		return err
	}
	app.Mode = decision.Mode
	if _, err := launchEnvironment(app.Mode, settings); err != nil {
		return err
	}
	addresses := []string{settings.HTTP}
	if !app.Monitor && settings.SOCKS != "" { // ALL_PROXY points at SOCKS for every launch
		addresses = append(addresses, settings.SOCKS)
	}
	for _, address := range addresses {
		c, err := net.DialTimeout("tcp", address, 800*time.Millisecond)
		if err != nil {
			return fmt.Errorf("代理端口 %s 无法连接。请检查 v2rayN 实际监听端口；若未启用 SOCKS，请清空 SOCKS 字段。未启动或关闭任何应用", address)
		}
		c.Close()
	}
	return nil
}

func (a *Apps) CheckLaunch(id string, settings Settings) error {
	a.mu.Lock()
	apps, err := a.load()
	a.mu.Unlock()
	if err != nil {
		return err
	}
	for _, app := range apps {
		if app.ID == id {
			return checkLaunchEndpoints(app, settings)
		}
	}
	return errors.New("应用不存在")
}
