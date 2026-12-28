// Package i18n 以中文原文为消息键。默认语言仅保存与原文不同的文案，其他语言按 en.json 的键翻译。
package i18n

import (
	"embed"
	"encoding/json"
	"strings"
	"sync/atomic"
)

//go:embed locales/*.json
var files embed.FS

type catalog struct {
	Code     string `json:"-"`
	Name     string
	Messages map[string]string
}

const Default = "zh-CN"

var catalogs = map[string]*catalog{}
var codes []string

// 后台采样、系统通知和主窗口共享只读语言包。
var active atomic.Pointer[catalog]

func init() {
	entries, err := files.ReadDir("locales")
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		data, err := files.ReadFile("locales/" + entry.Name())
		if err != nil {
			panic(err)
		}
		var c catalog
		if err := json.Unmarshal(data, &c); err != nil {
			panic(err)
		}
		code := strings.TrimSuffix(entry.Name(), ".json")
		c.Code = code
		catalogs[code] = &c
		codes = append(codes, code)
	}
	if catalogs[Default] == nil {
		panic("缺少默认语言包")
	}
	Set(Default)
}

func Codes() []string         { return codes }
func Name(code string) string { return catalogs[code].Name }

// Messages 返回指定语言包的消息副本，供测试核对文案完整性。
func Messages(code string) map[string]string {
	c := catalogs[code]
	if c == nil {
		return nil
	}
	out := make(map[string]string, len(c.Messages))
	for k, v := range c.Messages {
		out[k] = v
	}
	return out
}

func Current() string {
	return active.Load().Code
}

func Set(code string) {
	c := catalogs[code]
	if c == nil {
		c = catalogs[Default]
	}
	active.Store(c)
}

func T(key string) string {
	if s := active.Load().Messages[key]; s != "" {
		return s
	}
	if s := catalogs[Default].Messages[key]; s != "" {
		return s
	}
	return key
}
