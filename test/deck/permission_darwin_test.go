package deck_test

import (
	"strings"
	"testing"

	"kks/internal/deck"
)

func TestMacPermissionHint(t *testing.T) {
	for _, tt := range []struct {
		status, alerts, style int
		want                  string
	}{
		{0, 0, 0, ""}, {1, 2, 1, "允许"}, {2, 1, 1, "横幅"}, {2, 2, 0, "横幅"}, {2, 2, 1, ""},
	} {
		hint := deck.MacPermissionHint("kks Dev", tt.status, tt.alerts, tt.style)
		if tt.want == "" && hint != "" || tt.want != "" && (!strings.Contains(hint, tt.want) || !strings.Contains(hint, "kks Dev")) {
			t.Errorf("%+v: %s", tt, hint)
		}
	}
}
