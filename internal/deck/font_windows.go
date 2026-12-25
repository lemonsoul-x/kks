package deck

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"

	"kube-deck/internal/i18n"
)

// 仅 Windows 嵌入字体，界面和代码共用中文字体。
//
//go:embed fonts/InterVariable.ttf
var interVariable []byte

//go:embed fonts/JetBrainsMono.ttf
var jetBrainsMono []byte

//go:embed fonts/NotoSansSC.ttf
var notoSansSC []byte

func init() {
	chinese := registerFont(notoSansSC, "Noto Sans SC", "Microsoft YaHei UI") + ", Microsoft YaHei"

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
