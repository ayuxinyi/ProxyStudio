package proxy

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DetectedPort is one local listening port owned by a known proxy client.
type DetectedPort struct {
	Software string `json:"software"`
	Process  string `json:"process"`
	PID      uint32 `json:"pid"`
	Port     int    `json:"port"`
	HTTP     bool   `json:"http"`
	SOCKS    bool   `json:"socks"`
	Internet bool   `json:"internet"`
	Latency  int64  `json:"latencyMs"`
}

// DetectResult is the best guess of the running proxy client and its ports.
type DetectResult struct {
	Found      bool           `json:"found"`
	Software   string         `json:"software"`
	HTTP       string         `json:"http"`
	SOCKS      string         `json:"socks"`
	Internet   bool           `json:"internet"`
	Latency    int64          `json:"latencyMs"`
	Message    string         `json:"message"`
	Candidates []DetectedPort `json:"candidates"`
}

type procInfo struct {
	name   string
	parent uint32
}

// Known proxy executables (lower-case, without .exe) and the GUI they usually belong to.
var coreNames = map[string]string{
	"v2rayn": "v2rayN", "xray": "Xray", "v2ray": "V2Ray", "sing-box": "Sing-box",
	"mihomo": "Clash", "clash": "Clash", "clash-meta": "Clash", "clash-win64": "Clash",
	"verge-mihomo": "Clash Verge", "verge-mihomo-alpha": "Clash Verge", "clash-verge": "Clash Verge", "clash-verge-service": "Clash Verge",
	"clash for windows": "Clash for Windows", "clash-nyanpasu": "Clash Nyanpasu", "flclash": "FlClash", "flclashcore": "FlClash",
	"nekoray": "NekoBox", "nekobox": "NekoBox", "nekobox_core": "NekoBox", "hiddify": "Hiddify", "hiddifycli": "Hiddify",
	"gui.for.singbox": "GUI.for.SingBox", "gui.for.clash": "GUI.for.Clash", "shadowsocks": "Shadowsocks", "sslocal": "Shadowsocks",
	"trojan-go": "Trojan", "naive": "NaiveProxy", "tuic-client": "TUIC", "hysteria": "Hysteria", "clash-party": "Clash Party", "mihomo-party": "Clash Party",
}

// GUI names win over core names when found among ancestors (v2rayN → xray.exe).
var guiPriority = []string{"v2rayN", "Clash Verge", "Clash Party", "Clash for Windows", "Clash Nyanpasu", "FlClash", "NekoBox", "Hiddify", "GUI.for.SingBox", "GUI.for.Clash", "Shadowsocks"}

func allProcesses() (map[uint32]procInfo, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	result := map[uint32]procInfo{}
	for err = windows.Process32First(h, &entry); err == nil; err = windows.Process32Next(h, &entry) {
		name := strings.TrimSuffix(windows.UTF16ToString(entry.ExeFile[:]), ".exe")
		name = strings.TrimSuffix(name, ".EXE")
		result[entry.ProcessID] = procInfo{name: name, parent: entry.ParentProcessID}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return result, nil
}

// softwareFor walks up to 6 ancestors and returns the most specific proxy client name.
func softwareFor(pid uint32, procs map[uint32]procInfo) (string, bool) {
	seen := map[string]bool{}
	first := ""
	for i, cur := 0, pid; i < 6 && cur != 0; i++ {
		p, ok := procs[cur]
		if !ok {
			break
		}
		if s, ok := coreNames[strings.ToLower(p.name)]; ok {
			seen[s] = true
			if first == "" {
				first = s
			}
		}
		if p.parent == cur {
			break
		}
		cur = p.parent
	}
	if first == "" {
		return "", false
	}
	for _, g := range guiPriority {
		if seen[g] {
			return g, true
		}
	}
	return first, true
}

var iphlpapi = windows.NewLazySystemDLL("iphlpapi.dll")
var getExtendedTCPTable = iphlpapi.NewProc("GetExtendedTcpTable")

type listener struct {
	host string
	port int
	pid  uint32
}

// listeners returns loopback/any TCP listeners with owning PIDs (IPv4 and IPv6).
func listeners() ([]listener, error) {
	result := []listener{}
	for _, af := range []uint32{windows.AF_INET, windows.AF_INET6} {
		var size uint32
		getExtendedTCPTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(af), 3, 0)
		if size == 0 {
			continue
		}
		var buf []byte
		var ret uintptr
		for attempt := 0; attempt < 3; attempt++ {
			buf = make([]byte, size+4096)
			size = uint32(len(buf))
			ret, _, _ = getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(af), 3, 0)
			if ret != 122 { // ERROR_INSUFFICIENT_BUFFER
				break
			}
		}
		if ret != 0 {
			return nil, fmt.Errorf("读取端口列表失败（%d）", ret)
		}
		n := int(binary.LittleEndian.Uint32(buf[0:4]))
		if af == windows.AF_INET {
			for i := 0; i < n; i++ {
				o := 4 + i*24
				if o+24 > len(buf) {
					break
				}
				addr := buf[o+4 : o+8]
				port := int(binary.BigEndian.Uint16(buf[o+8 : o+10]))
				pid := binary.LittleEndian.Uint32(buf[o+20 : o+24])
				if addr[0] == 127 || (addr[0] == 0 && addr[1] == 0 && addr[2] == 0 && addr[3] == 0) {
					result = append(result, listener{"127.0.0.1", port, pid})
				}
			}
		} else {
			for i := 0; i < n; i++ {
				o := 4 + i*56
				if o+56 > len(buf) {
					break
				}
				ip := net.IP(buf[o : o+16])
				port := int(binary.BigEndian.Uint16(buf[o+20 : o+22]))
				pid := binary.LittleEndian.Uint32(buf[o+52 : o+56])
				if ip.IsUnspecified() {
					result = append(result, listener{"127.0.0.1", port, pid}) // dual-stack listeners accept IPv4 loopback
				} else if ip.IsLoopback() {
					result = append(result, listener{"[::1]", port, pid})
				}
			}
		}
	}
	return result, nil
}

// probeHTTPPort sends one absolute-form request; any HTTP status line means it is an HTTP proxy.
func probeHTTPPort(ctx context.Context, addr string) (isHTTP, internet bool, ms int64) {
	start := time.Now()
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(7 * time.Second))
	fmt.Fprintf(c, "GET http://www.gstatic.com/generate_204 HTTP/1.1\r\nHost: www.gstatic.com\r\nConnection: close\r\n\r\n")
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "HTTP/") {
		return
	}
	fields := strings.Fields(line)
	return true, len(fields) > 1 && fields[1] == "204", time.Since(start).Milliseconds()
}

// probeSOCKSPort checks the SOCKS5 greeting only (no-auth method accepted).
func probeSOCKSPort(ctx context.Context, addr string) bool {
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return false
	}
	reply := make([]byte, 2)
	if _, err := c.Read(reply); err != nil {
		return false
	}
	return reply[0] == 5 && reply[1] == 0
}

// DetectProxy identifies the running proxy client by the process that owns each local port,
// not by guessing from well-known port numbers.
func DetectProxy(ctx context.Context) (DetectResult, error) {
	procs, err := allProcesses()
	if err != nil {
		return DetectResult{}, err
	}
	ls, err := listeners()
	if err != nil {
		return DetectResult{}, err
	}
	type cand struct {
		DetectedPort
		host string
	}
	seen := map[string]bool{}
	cands := []*cand{}
	for _, l := range ls {
		sw, ok := softwareFor(l.pid, procs)
		key := l.host + ":" + strconv.Itoa(l.port)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		cands = append(cands, &cand{DetectedPort{Software: sw, Process: procs[l.pid].name, PID: l.pid, Port: l.port}, l.host})
	}
	if len(cands) > 40 {
		cands = cands[:40]
	}
	var wg sync.WaitGroup
	for _, c := range cands {
		wg.Add(1)
		go func(c *cand) {
			defer wg.Done()
			addr := c.host + ":" + strconv.Itoa(c.Port)
			c.HTTP, c.Internet, c.Latency = probeHTTPPort(ctx, addr)
			c.SOCKS = probeSOCKSPort(ctx, addr)
		}(c)
	}
	wg.Wait()

	r := DetectResult{Candidates: []DetectedPort{}}
	for _, c := range cands {
		if c.HTTP || c.SOCKS {
			r.Candidates = append(r.Candidates, c.DetectedPort)
		}
	}
	// Best HTTP port: internet works > HTTP-only (not mixed) > lowest port.
	sort.SliceStable(r.Candidates, func(i, j int) bool {
		a, b := r.Candidates[i], r.Candidates[j]
		if a.Internet != b.Internet {
			return a.Internet
		}
		if a.HTTP != b.HTTP {
			return a.HTTP
		}
		return a.Port < b.Port
	})
	if len(r.Candidates) == 0 || !r.Candidates[0].HTTP {
		if len(cands) > 0 {
			r.Message = fmt.Sprintf("发现 %s 正在运行，但没有找到可用的 HTTP 代理端口，请在它的设置里开启本地 HTTP/混合端口。", cands[0].Software)
		} else {
			r.Message = "没有发现正在运行的代理软件，请先打开 v2rayN / Clash 等软件。"
		}
		return r, nil
	}
	best := r.Candidates[0]
	host := "127.0.0.1"
	for _, c := range cands {
		if c.Port == best.Port && c.Software == best.Software {
			host = c.host
			break
		}
	}
	r.Found, r.Software, r.Internet, r.Latency = true, best.Software, best.Internet, best.Latency
	r.HTTP = host + ":" + strconv.Itoa(best.Port)
	// SOCKS: prefer a separate SOCKS-only port of the same software, then a mixed port.
	for _, pass := range []bool{true, false} {
		for _, c := range r.Candidates {
			if c.Software == best.Software && c.SOCKS && (!pass || !c.HTTP) {
				r.SOCKS = "127.0.0.1:" + strconv.Itoa(c.Port)
				break
			}
		}
		if r.SOCKS != "" {
			break
		}
	}
	if r.Internet {
		r.Message = fmt.Sprintf("识别到 %s，HTTP 端口 %d，可以上网（%d ms）", r.Software, best.Port, r.Latency)
	} else {
		r.Message = fmt.Sprintf("识别到 %s，HTTP 端口 %d，但测试网站没有打开，请检查节点是否可用", r.Software, best.Port)
	}
	return r, nil
}
