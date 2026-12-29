package kit

import (
	"bytes"
	"embed"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var figmaIcons embed.FS

// Mascot 是支持深浅双主题的纯平几何切面集群徽标（64x64 矢量）。
var Mascot = ThemeIcon{
	light: MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
<path fill="#008E65" d="M 30.70 28.45 A 2.60 2.60 0 0 0 33.30 28.45 L 48.88 19.45 A 2.60 2.60 0 0 0 48.88 14.95 L 33.30 5.95 A 2.60 2.60 0 0 0 30.70 5.95 L 15.12 14.95 A 2.60 2.60 0 0 0 15.12 19.45 Z"/>
<path fill="#182B35" d="M 28.28 32.65 A 2.60 2.60 0 0 1 29.58 34.90 L 29.58 52.90 A 2.60 2.60 0 0 1 25.68 55.15 L 10.09 46.15 A 2.60 2.60 0 0 1 8.79 43.90 L 8.79 25.90 A 2.60 2.60 0 0 1 12.69 23.65 Z"/>
<path fill="#7B94A2" d="M 34.42 34.90 A 2.60 2.60 0 0 1 35.72 32.65 L 51.31 23.65 A 2.60 2.60 0 0 1 55.21 25.90 L 55.21 43.90 A 2.60 2.60 0 0 1 53.91 46.15 L 38.32 55.15 A 2.60 2.60 0 0 1 34.42 52.90 Z"/>
</svg>`),
	dark: MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
<path fill="#2ED9A3" d="M 30.70 28.45 A 2.60 2.60 0 0 0 33.30 28.45 L 48.88 19.45 A 2.60 2.60 0 0 0 48.88 14.95 L 33.30 5.95 A 2.60 2.60 0 0 0 30.70 5.95 L 15.12 14.95 A 2.60 2.60 0 0 0 15.12 19.45 Z"/>
<path fill="#EDEDED" d="M 28.28 32.65 A 2.60 2.60 0 0 1 29.58 34.90 L 29.58 52.90 A 2.60 2.60 0 0 1 25.68 55.15 L 10.09 46.15 A 2.60 2.60 0 0 1 8.79 43.90 L 8.79 25.90 A 2.60 2.60 0 0 1 12.69 23.65 Z"/>
<path fill="#7E93A1" d="M 34.42 34.90 A 2.60 2.60 0 0 1 35.72 32.65 L 51.31 23.65 A 2.60 2.60 0 0 1 55.21 25.90 L 55.21 43.90 A 2.60 2.60 0 0 1 53.91 46.15 L 38.32 55.15 A 2.60 2.60 0 0 1 34.42 52.90 Z"/>
</svg>`),
}

// MustIcon 解析内联 SVG，失败则 panic（图标属于程序常量）。
func MustIcon(s string) *ui.SVG {
	return ui.MustParseSVG([]byte(s))
}

// ThemeIcon 封装浅色/深色两套 SVG 图标，按当前色板自动切换。
type ThemeIcon struct {
	light, dark *ui.SVG
}

// SVG 返回当前色板对应的矢量图标。
func (i ThemeIcon) SVG(p *Palette) *ui.SVG {
	if p.Dark {
		return i.dark
	}
	return i.light
}

// Draw 以指定尺寸绘制当前主题下的图标。
func (i ThemeIcon) Draw(c *ui.Context, p *Palette, size float32) ui.Element {
	return ui.Image(c, i.SVG(p)).Size(size, size).Shrink(0)
}

func loadThemeIcon(light, dark string) ThemeIcon {
	load := func(name string) *ui.SVG {
		data, err := figmaIcons.ReadFile("icons/" + name + ".svg")
		if err != nil {
			panic(err)
		}
		// 仅将深色图标中偏青灰的描边替换为纯中性灰，浅色图标保持原配色。
		data = bytes.ReplaceAll(data, []byte("#98ADB9"), []byte("#8E8E8E"))
		return ui.MustParseSVG(data)
	}
	return ThemeIcon{load(light), load(dark)}
}

var (
	// IconSun 在深色主题下作为切换浅色的图标展示。
	IconSun = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/></svg>`)

	IconPlus = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4.5v15M4.5 12h15"/></svg>`)

	IconRefresh = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 4v6h-6M3 20v-6h6M4 9a8.5 8.5 0 0 1 14-3l3 4M20 15a8.5 8.5 0 0 1-14 3l-3-4"/></svg>`)

	IconSidebar = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<rect x="3" y="4" width="18" height="16" rx="2.5"/>
<path d="M9 4v16"/>
</svg>`)

	IconDeployment = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<path d="M12 3 21 7.5 12 12 3 7.5 12 3Z"/>
<path d="m3 12 9 4.5 9-4.5"/>
<path d="m3 16.5 9 4.5 9-4.5"/>
</svg>`)

	IconPortForward = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<path d="m17 8 4 4-4 4"/>
<path d="M3 12h18"/>
<path d="m7 16-4-4 4-4"/>
</svg>`)

	IconBack = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
<path d="m15 18-6-6 6-6"/>
</svg>`)

	IconMap = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="12" r="3"/><circle cx="18" cy="5" r="3"/><circle cx="18" cy="19" r="3"/><path d="M9 12h3V5h3M12 12v7h3"/></svg>`)

	IconCatalog = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="4.5" rx="1.5"/><path d="M5 8.5v9.5a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5"/><path d="M9.5 13h5"/></svg>`)

	IconHelm = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="6"/><circle cx="12" cy="12" r="2"/><path d="M12 3v3M12 18v3M3 12h3M18 12h3M5.64 5.64l2.12 2.12M16.24 16.24l2.12 2.12M18.36 5.64l-2.12 2.12M7.76 16.24l-2.12 2.12"/></svg>`)

	IconChevronRight = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m7.5 5 5 5-5 5"/></svg>`)

	iconUpdateLight = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="#687E8B" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M10 3v9"/><path d="m6.5 8.5 3.5 3.5 3.5-3.5"/><path d="M3.5 13.5v1.5a1.5 1.5 0 0 0 1.5 1.5h10a1.5 1.5 0 0 0 1.5-1.5v-1.5"/></svg>`)
	iconUpdateDark  = MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="#8E8E8E" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M10 3v9"/><path d="m6.5 8.5 3.5 3.5 3.5-3.5"/><path d="M3.5 13.5v1.5a1.5 1.5 0 0 0 1.5 1.5h10a1.5 1.5 0 0 0 1.5-1.5v-1.5"/></svg>`)
)

// 全局内置双主题图标集合。
var (
	FigSearch          = loadThemeIcon("1bfd9", "60dd6")
	FigBell            = loadThemeIcon("d0b6e", "4dec0")
	FigMoon            = loadThemeIcon("0c5f7", "ccbaa")
	FigSettings        = loadThemeIcon("1664f", "f08b3")
	FigChevron         = loadThemeIcon("4ed6d", "9f6eb")
	FigOverview        = loadThemeIcon("f7053", "f63c4")
	FigContext         = loadThemeIcon("d1880", "919ab")
	FigNode            = loadThemeIcon("1e00b", "26665")
	FigNamespace       = loadThemeIcon("71363", "e0c93")
	FigPod             = loadThemeIcon("c389d", "d3425")
	FigNetwork         = loadThemeIcon("d4262", "12fde")
	FigStorage         = loadThemeIcon("d7225", "2d58d")
	FigConfiguration   = loadThemeIcon("80fc6", "fa590")
	FigAccess          = loadThemeIcon("eb796", "57912")
	FigEvent           = loadThemeIcon("daa25", "87880")
	FigTerminal        = loadThemeIcon("b8557", "f6ca4")
	FigSidebarSettings = loadThemeIcon("64b58", "d0d89")
	FigClock           = loadThemeIcon("03985", "040fa")
	FigFilterChevron   = loadThemeIcon("a9084", "05dbd")
	FigKPINode         = loadThemeIcon("645e4", "645e4")
	FigKPIPod          = loadThemeIcon("fa70f", "fa70f")
	FigKPIDeployment   = loadThemeIcon("52ccb", "52ccb")
	FigKPIWarning      = loadThemeIcon("ea4bc", "ea4bc")
	FigWarning         = loadThemeIcon("e7a8a", "34f17")
	FigCheck           = loadThemeIcon("b8ff4", "147eb")
	FigError           = loadThemeIcon("5e0d4", "d0382")
	FigStatusTerminal  = loadThemeIcon("8a9b0", "c7bd8")
	FigForward         = loadThemeIcon("015e2", "37087")
	FigDeployment      = ThemeIcon{IconDeployment, IconDeployment}
	FigPortForward     = ThemeIcon{IconPortForward, IconPortForward}
	FigMap             = ThemeIcon{IconMap, IconMap}
	FigCatalog         = ThemeIcon{IconCatalog, IconCatalog}
	FigHelm            = ThemeIcon{IconHelm, IconHelm}
	FigUpdate          = ThemeIcon{iconUpdateLight, iconUpdateDark}
)
