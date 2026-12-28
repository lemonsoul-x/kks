package i18n_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"kks/internal/i18n"
)

func TestCatalogs(t *testing.T) {
	verb := regexp.MustCompile(`%[.\d]*[a-zA-Z%]`)
	names := map[string]bool{}
	enMessages := i18n.Messages("en")
	for _, code := range i18n.Codes() {
		name := i18n.Name(code)
		if name == "" || names[name] {
			t.Errorf("语言名称为空或重复 %s", code)
		}
		names[name] = true
		if code == i18n.Default {
			continue
		}
		msgs := i18n.Messages(code)
		for key := range enMessages {
			value := msgs[key]
			if value == "" || !slices.Equal(verb.FindAllString(key, -1), verb.FindAllString(value, -1)) {
				t.Errorf("%s 缺少翻译或格式不符 %q → %q", code, key, value)
			}
		}
	}
}

func TestFallback(t *testing.T) {
	defer i18n.Set(i18n.Default)
	i18n.Set("en")
	if i18n.T("设置") != "Settings" || i18n.T("未收录") != "未收录" {
		t.Fatal("翻译或回退异常")
	}
	i18n.Set("unknown")
	if i18n.Current() != i18n.Default || i18n.T("设置") != "设置" || i18n.T("应用分组") != "应用" {
		t.Fatal("未知语言应回退到中文")
	}
}

// 中文直接使用原文，独立核对源码中的固定文案，避免漏掉英文翻译。
func TestLiteralTranslations(t *testing.T) {
	literal := regexp.MustCompile(`i18n\.T\(("(?:[^"\\]|\\.)*")\)`)
	enMessages := i18n.Messages("en")
	err := filepath.WalkDir("../../internal", func(path string, entry os.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range literal.FindAllSubmatch(data, -1) {
			key, err := strconv.Unquote(string(match[1]))
			if err != nil || enMessages[key] == "" {
				t.Errorf("%s 缺少英文文案 %s", path, match[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
