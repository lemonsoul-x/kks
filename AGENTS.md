# Agent Development Guide

面向 AI 编程助手的本项目指南，对齐 [agents.md](https://agents.md/) 约定。

## 命令

都在项目根目录（`kks/`）下执行：

- **开发（热重载）：** `go run github.com/egoist/mygo/cmd/mygo dev`
  改代码自动重建并重启窗口；日志在 stdout。已有 dev 进程在跑时不要重复启动，先停旧的。
- **构建：** `go build ./...`
- **测试：** `go test ./...`
  跑单个用 `go test ./internal/deck -run 'TestName' -count=1`。`TestScreenshot` 输出各页面深浅色 PNG 到 `/tmp/kks-*.png`，供人工查看。
- **格式化：** `gofmt -l .`（无输出即通过；改完代码跑 `gofmt -w`）
- **静态检查：** `go vet ./...`
- **打包：** `go run github.com/egoist/mygo/cmd/mygo build -platform darwin/arm64`
  Windows 包在 macOS 上直接交叉编译：`… -platform windows/amd64`，产物在 `build/`（exe 已嵌入图标/清单/版本信息；安装包需本机装 NSIS/makensis）。不改 `mygo.json` 的话 identifier 是模板默认值，外发前要改。

## 目录结构

- `main.go` — 6 行入口，只调 `deck.Run()`。
- `internal/deck/` — 应用本体与全部测试。Go 要求 `_test.go` 与被测代码同包同目录，所以测试不单独放 `tests/` 文件夹。
  - `deck.go` — 窗口、路由、全部页面与 UI 小件（约 2000 行，单文件是有意的）
  - `deck_test.go` — 逻辑与交互测试
  - `screenshot_test.go` — 截图输出
- `internal/k8s/` — 集群数据层。`client.go`（kubeconfig 加载）、`manager.go`（多集群 context 切换）、`resources.go`（List 类 API）、`mock.go`（无真实集群时的演示数据，UI 无感知）。
- `mygo.json` — mygo 应用配置；`resources/` — 图标等资源。

## 技术栈硬约束

- **mygo 当前用 v1.0.0-beta.16**，UI 使用保留模式和信号绑定，样式来自 `github.com/egoist/mygo/style`。再升级时先跑 `go tool mygo migrate-ui .`（预览）加 `go tool mygo vet .`，并看 `docs/ui/migration.md` 的行为变更清单。
- 纯 Go，无 cgo：任一平台都能在 macOS 上交叉编译打包。
- mygo 源码（只读参考）在 `~/go/pkg/mod/github.com/egoist/mygo@v1.0.0-beta.16/`。

## UI 约定

- 左侧可折叠侧边栏 + 54pt 标题栏 + 32pt 底部状态栏（⌘1–4 切换核心页，⌘\ 折叠侧边栏，⌘K 聚焦搜索，Esc 从详情页/需关注页返回）。
- 纸墨配色 + 单一强调色（青柠）；卡片使用 11pt 圆角与 `hair2` 轻描边，区块靠 1px 发丝线分隔；状态色只出现在小圆点、标签与告警提示上。
- 全应用主内容区左右边距统一为 `20pt`（`pageListInset`），保证页头、页签、卡片与表格左边缘严丝合缝对齐。
- 改 UI 先复用 `deck.go` 里的现成小件：`kicker` / `pageHead` / `btn` / `iconBtn` / `tag` / `seg` / `slideTabs` / `dropDown` / `dot`，不要新造风格。

## k8s 语义

- 状态筛选、统计以 Kubernetes API 定义为准（`status.phase` 的五个阶段），**不要**从当前数据里动态生成筛选项。
- Succeeded 显示为 **Completed**：灰色（mute），不算「需要关注」、不标红。
- 状态列显示容器等待原因（CrashLoopBackOff、ContainerCreating 等），比 phase 更细；筛选仍按 phase。
- mock 数据别造 k8s 不存在的阶段（CrashLoopBackOff 的 Pod 阶段是 Pending）。

## 布局陷阱（都踩过，测试全绿也照样歪）

- 元素只建一次：`h := ui.Row(); if cond { h = ui.ButtonBase() }` 会在树里留下空元素占 Gap。条件分支各建各的。
- Row 子项默认不拉伸，要撑满父行必须 `Style(style.Align(style.Stretch))`。
- 占满剩余空间用 `style.Grow(1)`，不要 `style.Height(style.Fill)`：后者是 height:100%，弹性布局里会把同列可收缩的段压扁，切页签整页跳动。
- 每个列表独占 `ui.ScrollState`。测试直接修改普通字段后用 `a.invalidate()` 通知主视图，再用 `tt.Frame()` 验证。
- 对齐/跳动问题用 `tt.Find("文字")` 拿 Rect 写成断言，不要靠看截图猜。

## 其它

- 代码注释、UI 文案一律中文。
- 项目当前不是 git 仓库：除非用户要求，不要 `git init` / commit / 推送。
