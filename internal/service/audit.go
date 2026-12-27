// Package service 实现集群核心业务服务层：资源快照、健康巡检、指标采集、拓扑图、端口转发、集群发现、审计与调度抽象。
// 本包严格隔离 UI 层，不依赖任何 mygo/ui 包。
package service

import "time"

// AuditEntry 表示单条操作审计记录（仅保存操作类型与结果，不保存日志、终端输入或清单内容）。
type AuditEntry struct {
	At          time.Time
	Key, Action string
	Failed      bool
}

// RecordAudit 追加一条审计记录，保留最新 500 条。
func RecordAudit(entries []AuditEntry, key, action string, err error) []AuditEntry {
	entries = append(entries, AuditEntry{At: time.Now(), Key: key, Action: action, Failed: err != nil})
	if len(entries) > 500 {
		entries = entries[1:]
	}
	return entries
}
