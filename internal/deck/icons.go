package deck

import (
	"bytes"
	"embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var figmaIcons embed.FS

//go:embed icons/mascot.png
var mascotPNG []byte

var mascot = func() *ui.Bitmap {
	image, err := ui.DecodeBitmap(mascotPNG)
	if err != nil {
		panic(err)
	}
	return image
}()

type themeIcon struct {
	light, dark *ui.SVG
}

var iconSidebar = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<rect x="3" y="4" width="18" height="16" rx="2.5"/>
<path d="M9 4v16"/>
</svg>`)

var iconDeployment = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<path d="M12 3 21 7.5 12 12 3 7.5 12 3Z"/>
<path d="m3 12 9 4.5 9-4.5"/>
<path d="m3 16.5 9 4.5 9-4.5"/>
</svg>`)

var iconPortForward = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<path d="m17 8 4 4-4 4"/>
<path d="M3 12h18"/>
<path d="m7 16-4-4 4-4"/>
</svg>`)

var iconBack = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
<path d="m15 18-6-6 6-6"/>
</svg>`)

func loadThemeIcon(light, dark string) themeIcon {
	load := func(name string) *ui.SVG {
		data, err := figmaIcons.ReadFile("icons/" + name + ".svg")
		if err != nil {
			panic(err)
		}
		// 仅将深色图标中偏青灰的描边替换为纯中性灰，浅色图标保持原配色。
		data = bytes.ReplaceAll(data, []byte("#98ADB9"), []byte("#8E8E8E"))
		return ui.MustParseSVG(data)
	}
	return themeIcon{load(light), load(dark)}
}

func (i themeIcon) svg(p *pal) *ui.SVG {
	if p.dark {
		return i.dark
	}
	return i.light
}

func (i themeIcon) draw(p *pal, size float32) {
	ui.Image(i.svg(p)).Style(s.Width(size), s.Height(size), s.NoShrink(true))
}

var (
	figSearch          = loadThemeIcon("1bfd9", "60dd6")
	figBell            = loadThemeIcon("d0b6e", "4dec0")
	figMoon            = loadThemeIcon("0c5f7", "ccbaa")
	figSettings        = loadThemeIcon("1664f", "f08b3")
	figChevron         = loadThemeIcon("4ed6d", "9f6eb")
	figOverview        = loadThemeIcon("f7053", "f63c4")
	figContext         = loadThemeIcon("d1880", "919ab")
	figNode            = loadThemeIcon("1e00b", "26665")
	figNamespace       = loadThemeIcon("71363", "e0c93")
	figPod             = loadThemeIcon("c389d", "d3425")
	figNetwork         = loadThemeIcon("d4262", "12fde")
	figStorage         = loadThemeIcon("d7225", "2d58d")
	figConfiguration   = loadThemeIcon("80fc6", "fa590")
	figAccess          = loadThemeIcon("eb796", "57912")
	figEvent           = loadThemeIcon("daa25", "87880")
	figTerminal        = loadThemeIcon("b8557", "f6ca4")
	figSidebarSettings = loadThemeIcon("64b58", "d0d89")
	figClock           = loadThemeIcon("03985", "040fa")
	figFilterChevron   = loadThemeIcon("a9084", "05dbd")
	figKPINode         = loadThemeIcon("645e4", "645e4")
	figKPIPod          = loadThemeIcon("fa70f", "fa70f")
	figKPIDeployment   = loadThemeIcon("52ccb", "52ccb")
	figKPIWarning      = loadThemeIcon("ea4bc", "ea4bc")
	figWarning         = loadThemeIcon("e7a8a", "34f17")
	figCheck           = loadThemeIcon("b8ff4", "147eb")
	figError           = loadThemeIcon("5e0d4", "d0382")
	figStatusTerminal  = loadThemeIcon("8a9b0", "c7bd8")
	figForward         = loadThemeIcon("015e2", "37087")
	figDeployment      = themeIcon{iconDeployment, iconDeployment}
	figPortForward     = themeIcon{iconPortForward, iconPortForward}
)
