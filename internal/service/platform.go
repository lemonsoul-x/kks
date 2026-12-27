package service

import (
	"os"
	"path/filepath"
)

// SaveSetting 创建父目录并写入本地配置项文件（0600 权限）。
func SaveSetting(file, value string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(value), 0600)
}
