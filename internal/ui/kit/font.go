package kit

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

const chineseFontFamily = "LXGW 975 Yuan SC"

// 嵌入霞鹜 975 圆体（400/500/700 字重），全平台统一中文字体；按 400→500→700 顺序注册。
//
//go:embed fonts/LXGW975YuanSC-400W.ttf
var lxgw975Yuan400 []byte

//go:embed fonts/LXGW975YuanSC-500W.ttf
var lxgw975Yuan500 []byte

//go:embed fonts/LXGW975YuanSC-700W.ttf
var lxgw975Yuan700 []byte

func registerChineseFont(fallback string) string {
	registered := false
	for _, data := range [][]byte{lxgw975Yuan400, lxgw975Yuan500, lxgw975Yuan700} {
		if err := ui.RegisterFont(data, chineseFontFamily); err != nil {
			log.Printf(i18n.T("注册 %s 失败，沿用系统字体：%v"), chineseFontFamily, err)
			continue
		}
		registered = true
	}
	if !registered {
		return fallback
	}
	if fallback == "" {
		return chineseFontFamily
	}
	return chineseFontFamily + ", " + fallback
}

func registerFont(data []byte, family, fallback string) string {
	if err := ui.RegisterFont(data, family); err != nil {
		log.Printf(i18n.T("注册 %s 失败，沿用系统字体：%v"), family, err)
		family = fallback
	}
	return family
}
