// Harmless GUI-subsystem fixture: records the injected proxy and exits by itself.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 3 {
		os.Exit(2)
	}
	if err := os.WriteFile(os.Args[1], []byte(os.Getenv("HTTP_PROXY")), 0600); err != nil {
		os.Exit(4)
	}
	switch os.Args[2] {
	case "observe":
		os.WriteFile(os.Args[1]+".webview", []byte(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")), 0600)
		os.WriteFile(os.Args[1]+".allproxy", []byte(os.Getenv("ALL_PROXY")), 0600)
		client := &http.Client{Timeout: 3 * time.Second}
		response, err := client.Get("http://traffic-probe.invalid/test")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(9)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		os.WriteFile(os.Args[1]+".result", body, 0600)
		time.Sleep(2 * time.Second)
	case "fail":
		fmt.Fprintln(os.Stderr, "launch-probe-failure")
		os.Exit(7)
	case "stay":
		time.Sleep(2 * time.Second)
	case "electron":
		os.WriteFile(os.Args[1]+".args", []byte(strings.Join(os.Args[3:], " ")), 0600)
		os.WriteFile(os.Args[1]+".node", []byte(os.Getenv("NODE_USE_ENV_PROXY")), 0600)
		time.Sleep(2 * time.Second)
	case "child":
		time.Sleep(12 * time.Second)
	case "tree":
		path, _ := os.Executable()
		child := exec.Command(path, os.Args[1]+".child", "child")
		if err := child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(8)
		}
		time.Sleep(250 * time.Millisecond)
	}
}
