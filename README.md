<div align="center">
  <img src="resources/kks.png" width="96" height="96" alt="KKS Logo" />
  <h1>KKS</h1>
  <p><strong>轻量、原生的跨平台 Kubernetes 桌面客户端</strong></p>
  <p>纯 Go（无 cgo）+ <a href="https://github.com/egoist/mygo">MyGo</a> 构建，支持 macOS、Windows 与 Linux</p>

  <p>
    <a href="https://github.com/lemonsoul-x/kks/actions/workflows/ci.yml">
      <img src="https://github.com/lemonsoul-x/kks/actions/workflows/ci.yml/badge.svg" alt="CI" />
    </a>
    <a href="https://github.com/lemonsoul-x/kks/actions/workflows/release.yml">
      <img src="https://github.com/lemonsoul-x/kks/actions/workflows/release.yml/badge.svg" alt="Release" />
    </a>
    <a href="https://github.com/lemonsoul-x/kks/releases">
      <img src="https://img.shields.io/github/v/release/lemonsoul-x/kks?include_prereleases" alt="Latest Release" />
    </a>
    <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white" alt="Go 1.27+" />
    <img src="https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-555555" alt="Platforms" />
  </p>
</div>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="doc/screenshots/overview-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="doc/screenshots/overview-light.png" />
    <img src="doc/screenshots/overview-dark.png" alt="KKS 集群概览" width="100%" />
  </picture>
</p>

---

## 核心特性

- **多集群自动发现与切换**：自动读取 `KUBECONFIG`、`~/.kube/config`、K3s（`/etc/rancher/k3s/k3s.yaml`）与 `/etc/kubernetes/admin.conf`，支持多 Context 随时切换。首次启动时可选择已发现的配置或手动打开 kubeconfig。
- **集群概览与「需要关注」视图**：集中呈现节点、Pod、Deployment、容量请求、资源利用率趋势与最新事件，自动聚合异常节点与问题 Pod，并提供分级桌面通知与系统托盘 / 菜单栏快速面板。
- **资源地图（Topology）**：可视化梳理 `Ingress → Service → Workload → Pod → ConfigMap / Secret / Node` 关联关系，支持按命名空间、节点或应用分组与状态筛选。
- **全功能 Pod 诊断与运维**：
  - **多容器日志**：支持多容器切换、实时日志查看与关键词查找（`⌘F` / `Ctrl+F`）
  - **YAML 查看与在线编辑**：语法高亮、字段折叠、编辑校验与二次确认应用
  - **内置原生容器终端**：基于 `libghostty-vt`，支持容器 `exec` / `attach` 以及独立终端页
  - **端口转发（Port Forward）**：可视化创建、查看与管理本地到 Pod 的端口转发会话
  - **批量与快捷操作**：支持单选 / 批量重启、停止、删除 Pod，并记录操作审计
- **全量 Kubernetes 资源浏览**：覆盖集群、节点、命名空间、Pod、Deployment、网络（Service / Ingress / NetworkPolicy）、存储（PVC / PV / StorageClass）、配置（ConfigMap / Secret）、访问控制（ServiceAccount / Role / ClusterRole / Binding）、Helm、CRD 与集群事件。
- **原生外观与高效交互**：支持深浅色平滑切换、macOS 玻璃 / Windows Mica 窗口材质、可折叠侧边栏、全局搜索面板（`⌘K` / `Ctrl+K`）以及简体中文 / 英文界面切换。

<details>
<summary>查看更多界面截图（资源地图 / Pod 详情）</summary>
<br />
<p><strong>资源地图</strong></p>
<img src="doc/screenshots/map-dark.png" alt="KKS 资源地图" width="100%" />
<br /><br />
<p><strong>Pod 详情</strong></p>
<img src="doc/screenshots/pod-detail-dark.png" alt="KKS Pod 详情" width="100%" />
</details>

---

## 快捷键

| 功能 | macOS | Windows / Linux |
| --- | --- | --- |
| 切换 概览 / Pod / 节点 / 命名空间 | `⌘1` – `⌘4` | `Ctrl+1` – `Ctrl+4` |
| 打开全局搜索面板 | `⌘K` | `Ctrl+K` |
| 折叠 / 展开侧边栏 | `⌘\` | `Ctrl+\` |
| 日志 / YAML 页内查找 | `⌘F` | `Ctrl+F` |
| 从详情页 / 需关注页返回或关闭浮层 | `Esc` | `Esc` |

---

## 安装使用

### 从 GitHub Releases 下载

前往 [Releases](https://github.com/lemonsoul-x/kks/releases) 页面下载对应平台的安装包：

| 平台 | 架构 | 产物格式 |
| --- | --- | --- |
| **macOS** | Apple Silicon (`arm64`) / Intel (`amd64`) | `kks-<version>-<arch>.dmg` |
| **Windows** | `amd64` / `arm64` | `kks-setup-<version>-<arch>.exe` |
| **Linux** | `amd64` / `arm64` | `.deb` / `.rpm` / `.tar.gz` |

> [!NOTE]
> 当前发布的 macOS 安装包默认采用 ad-hoc 签名。如果首次打开遇到系统拦截提示，可在终端中执行 `xattr -dr com.apple.quarantine /Applications/kks.app` 后再打开。

---

## 本地开发与构建

### 环境要求

- Go **1.27.3+**（与 `go.mod` 保持一致，纯 Go 无需 cgo）
- 如需在本地打包 Windows 安装程序，需安装 [NSIS (`makensis`)](https://nsis.sourceforge.io/)

### 常用命令

```bash
# 克隆仓库
git clone https://github.com/lemonsoul-x/kks.git
cd kks

# 启动热重载开发模式
go tool mygo dev

# 编译检查
go build ./...

# 格式与静态检查
gofmt -l .
go vet ./...
go tool mygo vet .

# 运行测试
go test ./...
```

### 打包发布产物

MyGo 无需 cgo，支持跨平台编译与打包（生成 macOS `.dmg` 需在 macOS 环境下执行）：

```bash
# macOS (Apple Silicon / Intel)
go tool mygo build -platform darwin/arm64,darwin/amd64

# Windows (NSIS 安装包)
go tool mygo build -platform windows/amd64,windows/arm64

# Linux (.tar.gz / .deb / .rpm / PKGBUILD)
go tool mygo build -platform linux/amd64,linux/arm64
```

构建产物默认输出至 `build/` 目录。

---

## GitHub Actions 自动化

仓库已内置两套工作流：

1. **持续集成（`.github/workflows/ci.yml`）**
   - 在推送到 `main`、发起 PR 或手动触发时运行。
   - 自动执行 `gofmt` 检查、`go vet`、`go tool mygo vet .`、`go test ./...`，并验证 macOS / Windows / Linux 六个桌面架构的交叉编译。
2. **多平台自动构建与发布（`.github/workflows/release.yml`）**
   - 推送以 `v` 开头的标签（如 `v0.1.2` 或预发布标签 `v0.2.0-beta.1`）后自动触发：
     ```bash
     git tag v0.1.2
     git push origin v0.1.2
     ```
   - 并行构建 macOS（`arm64`/`amd64`）、Windows（`amd64`/`arm64`）与 Linux（`amd64`/`arm64`）安装包，自动生成 `SHA256SUMS.txt` 并发布到 GitHub Releases。
   - 也可在 GitHub Actions 页面通过 **Run workflow** 手动触发预构建，直接下载工作流产物进行验证，而不会创建 Release。

---

## 目录结构

```text
.
├── main.go                 # 程序入口
├── mygo.json               # MyGo 应用与打包配置
├── internal/
│   ├── deck/               # 桌面端 UI、路由、各功能页面与组件
│   ├── k8s/                # Kubernetes 客户端、多集群管理、Watch 与端口转发
│   └── i18n/               # 中英文语言包（zh-CN / en）
├── resources/              # 应用图标与平台附带资源
├── doc/screenshots/        # README 预览截图
└── .github/workflows/      # CI 与多平台发布 GitHub Actions 工作流
```
