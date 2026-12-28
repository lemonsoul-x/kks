# Agent Development Guide

面向 AI 编程助手的本项目指南，对齐 [agents.md](https://agents.md/) 约定。

## 命令

都在项目根目录（`kks/`）下执行：

- **开发（热重载）：** `go run github.com/egoist/mygo/cmd/mygo dev`
  改代码自动重建并重启窗口；日志在 stdout。已有 dev 进程在跑时不要重复启动，先停旧的。
- **构建：** `go build ./...`
- **测试：** `go test ./...`（或 `go test ./test/...`）
  跑单个包/用例用 `go test ./test/deck -run 'TestName' -count=1`（按需替换为 `./test/k8s`、`./test/service`、`./test/domain`、`./test/i18n`、`./test/ui/kit`、`./test/ui/pages`）。`TestScreenshot` 输出各页面深浅色 PNG 到 `/tmp/kks-*.png`，供人工查看。
- **格式化：** `gofmt -l .`（无输出即通过；改完代码跑 `gofmt -w`）
- **静态检查：** `go vet ./...`
- **打包：** `go run github.com/egoist/mygo/cmd/mygo build -platform darwin/arm64`
  Windows 包在 macOS 上直接交叉编译：`… -platform windows/amd64`，产物在 `build/`（exe 已嵌入图标/清单/版本信息；安装包需本机装 NSIS/makensis）。不改 `mygo.json` 的话 identifier 是模板默认值，外发前要改。

## 目录结构与分层约束

项目按单向依赖分层，业务代码在 `internal/`，所有测试统一放在根目录独立的 `test/` 下：

- `main.go` — 6 行入口，只调 `deck.Run()`。
- `internal/k8s/` — 集群基础设施层。`client.go`（kubeconfig 加载）、`manager.go`（多集群 context 切换）、`resources.go`（List/Watch/Exec/Forward 类 API）、`mock.go`（无真实集群时的演示数据，UI 无感知）。**严禁引入 UI/mygo**。
- `internal/domain/` — 纯 K8s 领域计算层（Pod/节点状态、排序筛选、资源汇总、事件排序、通用资源目录、多路日志解析与归并）。**严禁引入 UI/mygo**。
- `internal/service/` — 业务服务层（资源快照与 Watch 合流、健康巡检与告警、指标采集与磁盘缓存、拓扑图构建、端口转发状态机、kubeconfig 自动发现、操作审计、多容器及多 Pod 日志拉取）。**严禁引入 UI/mygo**。
- `internal/i18n/` — 国际化文案表。
- `internal/ui/kit/` — 纯 UI 设计系统与可复用组件库（主题调色板、动效、内嵌图标/字体、基础控件、表格、卡片、弹窗、事件面板、YAML 查看/编辑器与 Diff 弹窗）。**严禁引入 `internal/k8s` / `domain` / `service` / `deck`**。
- `internal/ui/pages/` — 独立页面视图层（Props 驱动，可脱离主窗口单独测试，含概览、节点列表与详情、命名空间、工作负载列表、事件、Pod 详情卡片、集群、端口转发、欢迎页）。**严禁反向引入 `internal/deck`**。
- `internal/deck/` — Application Shell（窗口生命周期、路由、快捷键、菜单栏托盘、服务装配，以及搜索面板、通用资源目录、拓扑画布、Pod 日志/终端等重交互视图）。
- `test/` — 独立测试目录，按 `internal/` 子包镜像组织（`test/k8s/`、`test/domain/`、`test/service/`、`test/i18n/`、`test/ui/kit/`、`test/ui/pages/`、`test/deck/`），承载单元测试、UI/布局断言与截图测试。
- `mygo.json` — mygo 应用配置；`resources/` — 图标等资源。

## 测试约定

- **统一目录**：所有 `*_test.go` 文件必须放在 `test/` 下与被测包对应的镜像子目录中，**禁止在 `internal/` 或项目根目录放置 `*_test.go`**。新增 `internal/<pkg>` 子包时，同步在 `test/<pkg>` 下建立对应测试目录。
- **包名与可见性**：`test/` 下各目录统一使用外部测试包名 `<pkg>_test`（如 `package deck_test`、`package k8s_test`），通过 `kks/internal/...` 导入被测包。测试优先基于导出 API 编写；若确需访问内部构造或测试钩子，在对应 `internal/` 包内提供最小化的导出构造/方法，不随意暴露无关内部实现。
- **分层约束同步生效**：测试包同样遵守被测层的依赖边界（如 `test/ui/kit/` 严禁引入 `internal/k8s` / `domain` / `service` / `deck`，`test/ui/pages/` 严禁引入 `internal/deck`，非 UI 层测试严禁引入 UI/mygo）。
- **平台测试文件**：平台专属测试保留标准 Go OS 文件名后缀（如 `*_darwin_test.go`、`*_windows_test.go`），修改后需确保 `darwin`、`windows`、`linux` 下编译均通过。

## 技术栈硬约束

- **mygo 当前用 v0.11.1**（2026-12-05 从 v0.7.4 升级，升级后 `go tool mygo migrate-ui .` 无改动、测试全绿）。UI 参考项目 bowel 用的是 v0.9.2，API 同代可照抄。再升级时先跑 `go tool mygo migrate-ui .`（预览）加 `go tool mygo vet .`，并看 `docs/ui/migration.md` 的行为变更清单。
- 纯 Go，无 cgo：任一平台都能在 macOS 上交叉编译打包。
- mygo 源码（只读参考）在 `~/go/pkg/mod/github.com/egoist/mygo@v0.11.1/`。

## UI 约定

- 左侧可折叠侧边栏 + 54pt 标题栏 + 32pt 底部状态栏（⌘1–4 切换核心页，⌘\ 折叠侧边栏，⌘K 聚焦搜索，Esc 从详情页/需关注页返回）。
- 纸墨配色 + 单一强调色（青柠）；卡片使用 11pt 圆角与 `hair2` 轻描边，区块靠 1px 发丝线分隔；状态色只出现在小圆点、标签与告警提示上。
- 全应用主内容区左右边距统一为 `20pt`（`kit.PageListInset`），保证页头、页签、卡片与表格左边缘严丝合缝对齐。
- 改 UI 先复用 `internal/ui/kit` 里的现成组件：`kit.Kicker` / `kit.PageHead` / `kit.Btn` / `kit.IconBtn` / `kit.Tag` / `kit.Seg` / `kit.SlideTabs` / `kit.DropDown` / `kit.Dot` / `kit.Table` / `kit.EventPanel` / `kit.YAMLEditorPanel`，不要新造风格。

## k8s 语义

- 状态筛选、统计以 Kubernetes API 定义为准（`status.phase` 的五个阶段），**不要**从当前数据里动态生成筛选项。
- Succeeded 显示为 **Completed**：灰色（mute），不算「需要关注」、不标红。
- 状态列显示容器等待原因（CrashLoopBackOff、ContainerCreating 等），比 phase 更细；筛选仍按 phase。
- mock 数据别造 k8s 不存在的阶段（CrashLoopBackOff 的 Pod 阶段是 Pending）。

## 布局陷阱（都踩过，测试全绿也照样歪）

- 元素只建一次：`h := ui.Row(c); if cond { h = ui.ButtonBase(c) }` 会在树里留下空元素占 Gap。条件分支各建各的。
- Row 子项默认不拉伸，要撑满父行必须 `AlignItems(ui.Stretch)`。
- 占满剩余空间用 `Grow(1)`，不要 `Fill()`：Fill 是 height:100%，弹性布局里会把同列可收缩的段压扁，切页签整页跳动。
- 一个 `ListState` 只能交给一个渲染器；测试里改状态后用 `tt.Frame()` 复用同一个 tester。
- 对齐/跳动问题用 `tt.Find("文字")` 拿 Rect 写成断言，不要靠看截图猜。

## 其它

- 代码注释、UI 文案一律中文。
- 项目当前不是 git 仓库：除非用户要求，不要 `git init` / commit / 推送。
