//go:build windows

package proxy

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type DailyTraffic struct {
	Date     string `json:"date"`
	AppID    string `json:"appId"`
	Name     string `json:"name"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}
type HistoryResult struct {
	Rows     []DailyTraffic `json:"rows"`
	Warning  string         `json:"warning"`
	Timezone string         `json:"timezone"`
}
type trafficArchive struct {
	Version int            `json:"version"`
	Rows    []DailyTraffic `json:"rows"`
}
type trafficLedger struct {
	mu         sync.Mutex
	flushMu    sync.Mutex
	root, path string
	rows       map[string]DailyTraffic
	dirty      bool
	warning    string
	stop, done chan struct{}
	started    bool
	closed     bool
	now        func() time.Time
}

func newTrafficLedger(root string) *trafficLedger {
	dir := filepath.Join(root, "traffic-daily")
	return &trafficLedger{root: dir, path: filepath.Join(dir, randomID()+".json"), rows: map[string]DailyTraffic{}, stop: make(chan struct{}), done: make(chan struct{}), now: time.Now}
}

// Each manager owns one archive, so two instances cannot overwrite each other's totals.
func (l *trafficLedger) add(app, name string, n int, up bool) {
	if n <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	if !l.started {
		l.started = true
		go func() {
			defer close(l.done)
			t := time.NewTicker(5 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					l.flush()
				case <-l.stop:
					return
				}
			}
		}()
	}
	date := l.now().Format("2006-01-02")
	key := date + "/" + app
	r := l.rows[key]
	r.Date = date
	r.AppID = app
	r.Name = name
	if up {
		r.Upload += int64(n)
	} else {
		r.Download += int64(n)
	}
	l.rows[key] = r
	l.dirty = true
}
func (l *trafficLedger) flush() {
	l.flushMu.Lock()
	defer l.flushMu.Unlock()
	l.mu.Lock()
	if !l.dirty {
		l.mu.Unlock()
		return
	}
	archive := trafficArchive{Version: 1, Rows: make([]DailyTraffic, 0, len(l.rows))}
	for _, r := range l.rows {
		archive.Rows = append(archive.Rows, r)
	}
	l.dirty = false
	l.mu.Unlock()
	err := atomicJSON(l.path, archive)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.dirty = true
		l.warning = "流量历史保存失败：" + err.Error()
	} else {
		l.warning = ""
	}
}
func (l *trafficLedger) close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	started := l.started
	if started {
		close(l.stop)
	}
	l.mu.Unlock()
	if started {
		<-l.done
	}
	l.flush()
}
func (l *trafficLedger) history(start, end string) (HistoryResult, error) {
	begin, err := time.Parse("2006-01-02", start)
	if err != nil {
		return HistoryResult{}, fmt.Errorf("开始日期格式错误")
	}
	finish, err := time.Parse("2006-01-02", end)
	if err != nil || finish.Before(begin) || finish.Sub(begin) > 366*24*time.Hour {
		return HistoryResult{}, fmt.Errorf("日期范围需为 0–366 天")
	}
	l.mu.Lock()
	own := make([]DailyTraffic, 0, len(l.rows))
	for _, r := range l.rows {
		own = append(own, r)
	}
	warning := l.warning
	l.mu.Unlock()
	files, err := os.ReadDir(l.root)
	if err != nil && !os.IsNotExist(err) {
		warning = "读取流量历史失败：" + err.Error()
	}
	all := map[string]DailyTraffic{}
	merge := func(rows []DailyTraffic) {
		for _, r := range rows {
			if r.Date < start || r.Date > end {
				continue
			}
			key := r.Date + "/" + r.AppID
			v := all[key]
			v.Date = r.Date
			v.AppID = r.AppID
			v.Name = r.Name
			v.Upload += r.Upload
			v.Download += r.Download
			all[key] = v
		}
	}
	for _, entry := range files {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(l.root, entry.Name())
		if path == l.path {
			continue
		}
		var archive trafficArchive
		if e := readJSON(path, &archive); e != nil || archive.Version != 1 {
			warning = "部分历史文件无法读取，已保留原文件；统计可能不完整"
			continue
		}
		valid := true
		for _, r := range archive.Rows {
			if _, e := time.Parse("2006-01-02", r.Date); e != nil || r.AppID == "" || r.Upload < 0 || r.Download < 0 {
				valid = false
				break
			}
		}
		if !valid {
			warning = "历史数据校验失败，已保留原文件；统计可能不完整"
			continue
		}
		merge(archive.Rows)
	}
	merge(own)
	result := HistoryResult{Rows: []DailyTraffic{}, Warning: warning, Timezone: "本地日期（记录时所在时区）"}
	for _, v := range all {
		result.Rows = append(result.Rows, v)
	}
	sort.Slice(result.Rows, func(i, j int) bool {
		if result.Rows[i].Date == result.Rows[j].Date {
			return result.Rows[i].AppID < result.Rows[j].AppID
		}
		return result.Rows[i].Date < result.Rows[j].Date
	})
	return result, nil
}
func (a *Apps) TrafficHistory(start, end string) (HistoryResult, error) {
	r, err := a.ledger.history(start, end)
	if err != nil {
		return r, err
	}
	a.mu.Lock()
	apps, e := a.load()
	a.mu.Unlock()
	if e != nil {
		r.Warning = "应用名称读取失败；显示历史名称"
		return r, nil
	}
	names := map[string]string{}
	for _, app := range apps {
		names[app.ID] = app.Name
	}
	for i := range r.Rows {
		if name, ok := names[r.Rows[i].AppID]; ok {
			r.Rows[i].Name = name
		}
	}
	return r, nil
}
