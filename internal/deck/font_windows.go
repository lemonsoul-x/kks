package deck

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

// 仅 Windows 嵌入字体，界面和代码共用中文字体；主内容区实色画布已恢复 ClearType，
// 保留嵌入的 Noto Sans SC 可变字体以支持 400/500/600/700 完整中文字重。
//
//go:embed fonts/InterVariable.ttf
var interVariable []byte

//go:embed fonts/JetBrainsMono.ttf
var jetBrainsMono []byte

//go:embed fonts/NotoSansSC.ttf
var notoSansSC []byte

func init() {
	chinese := registerFont(notoSansSC, "Noto Sans SC", "Microsoft YaHei UI")
	if chinese != "Microsoft YaHei UI" {
		chinese += ", Microsoft YaHei UI, Microsoft YaHei"
	} else {
		chinese += ", Microsoft YaHei"
	}

	interfaceFont = registerFont(interVariable, "Inter Variable", "system-ui") + ", " + chinese
	codeFont = registerFont(jetBrainsMono, "JetBrains Mono", codeFont) + ", " + chinese
}

func registerFont(data []byte, family, fallback string) string {
	if err := ui.RegisterFont(data, family); err != nil {
		log.Printf(i18n.T("注册 %s 失败，沿用系统字体：%v"), family, err)
		family = fallback
	}
	return family
}
