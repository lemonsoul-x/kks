# Changelog

所有值得注意的版本变更都会记录在此文件中。
发版时 GitHub Actions 会优先读取对应版本段落作为 Release 说明；如果未在本文中编写，则自动按提交前缀（`feat:` / `fix:` 等）从 Git 历史分组生成。

## [Unreleased]

## v0.1.1 - 2026-12-26

### ✨ 新特性 (Features)

- **多集群自动发现与演示模式**：自动识别本地 `KUBECONFIG`、`~/.kube/config`、K3s 等配置并支持多 Context 切换；无集群时提供内置演示模式。
- **集群概览与「需要关注」视图**：汇总节点、Pod、Deployment、集群容量、资源利用率趋势与最新事件，并支持分级桌面通知及系统托盘 / 菜单栏快速面板。
- **资源地图（Topology）**：可视化呈现 `Ingress → Service → Workload → Pod → ConfigMap / Secret / Node` 拓扑关联。
- **完整 Pod 诊断与运维**：支持多容器实时日志与页内查找、YAML 语法高亮/折叠/在线编辑、内置原生容器终端（`libghostty-vt`）、端口转发管理以及单选/批量重启、停止、删除操作。
- **全量资源浏览与原生外观**：支持网络、存储、配置、RBAC、Helm、CRD 与事件浏览；提供全新中性深浅色主题平滑切换、macOS 玻璃 / Windows Mica 窗口材质及中英文界面。

### 🐛 问题修复 (Bug Fixes)

- 修复 Linux 字体度量下 YAML 折叠胶囊高度超出单行导致折叠首帧轻微跳动的问题，并同步增强跨平台 UI 测试稳定性。
- 修复 `resources/kks.png` 与 Linux 打包自动生成的桌面图标重名导致构建失败的问题。
