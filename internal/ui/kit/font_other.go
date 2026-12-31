//go:build !windows

package kit

func init() {
	if chinese := registerChineseFont(""); chinese != "" {
		InterfaceFont = "system-ui, " + chinese
		CodeFont = CodeFont + ", " + chinese
	}
}
