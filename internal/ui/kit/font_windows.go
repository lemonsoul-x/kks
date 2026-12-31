package kit

import (
	_ "embed"
)

// Windows 额外嵌入 Inter Variable 与 JetBrains Mono，中文字体复用全平台嵌入的霞鹜 975 圆体。
//
//go:embed fonts/InterVariable.ttf
var interVariable []byte

//go:embed fonts/JetBrainsMono.ttf
var jetBrainsMono []byte

func init() {
	chinese := registerChineseFont("Microsoft YaHei UI, Microsoft YaHei")
	InterfaceFont = registerFont(interVariable, "Inter Variable", "system-ui") + ", " + chinese
	CodeFont = registerFont(jetBrainsMono, "JetBrains Mono", CodeFont) + ", " + chinese
}
