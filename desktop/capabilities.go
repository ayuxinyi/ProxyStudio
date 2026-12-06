package main

import "proxystudio/internal/proxy"

// version is injected by the release build, independently of platform.
var version = "dev"

type Capabilities struct {
	Platform   string   `json:"platform"`
	Scopes     []string `json:"scopes"`
	Apps       bool     `json:"apps"`
	Traffic    bool     `json:"traffic"`
	Tray       bool     `json:"tray"`
	AutoUpdate bool     `json:"autoUpdate"`
	AutoDetect bool     `json:"autoDetect"`
	Terminal   string   `json:"terminal"`
}

func (a *App) AppVersion() string { return version }

func (a *App) TerminalCommand(settings proxy.Settings) (string, error) {
	return proxy.TerminalCommand(a.Capabilities().Terminal, settings)
}
