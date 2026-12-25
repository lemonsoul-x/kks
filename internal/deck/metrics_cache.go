package deck

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"kube-deck/internal/i18n"
)

func (a *app) metricsFile() string {
	if a.cacheFile == "" || a.client == nil || a.demoMetrics() {
		return ""
	}
	cfg := a.client.Config()
	key := sha256.Sum256([]byte(cfg.Host + "\x00" + cfg.Name))
	return filepath.Join(filepath.Dir(a.cacheFile), "metrics", fmt.Sprintf("%x.json", key))
}

func (a *app) restoreSamples() {
	path := a.metricsFile()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	var history []usageSample
	if err != nil || json.Unmarshal(raw, &history) != nil {
		return
	}
	now := time.Now()
	last := now.Add(-time.Hour)
	for _, s := range history {
		if !s.At.After(last) || s.At.After(now) || s.CPU < 0 || s.CPU > 1 || s.Mem < 0 || s.Mem > 1 {
			continue
		}
		a.pushSample(s)
		last = s.At
	}
}

func (a *app) saveSamples() {
	path := a.metricsFile()
	if path == "" {
		return
	}
	raw, err := json.Marshal(a.samples)
	if err == nil {
		err = saveSetting(path+".tmp", string(raw))
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		log.Printf(i18n.T("保存采样数据失败：%v"), err)
	}
}
