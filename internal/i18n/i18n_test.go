package i18n

import (
	"regexp"
	"slices"
	"testing"
)

func TestCatalogs(t *testing.T) {
	verb := regexp.MustCompile(`%[.\d]*[a-zA-Z%]`)
	names := map[string]bool{}
	for code, c := range catalogs {
		if c.Name == "" || names[c.Name] {
			t.Errorf("语言名称为空或重复 %s", code)
		}
		names[c.Name] = true
		for key := range catalogs[Default].Messages {
			value := c.Messages[key]
			if value == "" || !slices.Equal(verb.FindAllString(key, -1), verb.FindAllString(value, -1)) {
				t.Errorf("%s 缺少翻译或格式不符 %q → %q", code, key, value)
			}
		}
	}
}
func TestFallback(t *testing.T) {
	defer Set(Default)
	Set("en")
	if T("设置") != "Settings" || T("未收录") != "未收录" {
		t.Fatal("翻译或回退异常")
	}
	Set("unknown")
	if Current() != Default || T("设置") != "设置" {
		t.Fatal("未知语言应回退到中文")
	}
}
