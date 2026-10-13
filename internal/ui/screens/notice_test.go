package screens

import (
	"strings"
	"testing"

	"kbot/internal/ui"
)

func TestNoticeShowsTextWithHomeButton(t *testing.T) {
	env, _, _, _ := newEnv()
	v := render(t, env, "notice", ui.Params{"text": "<b>Oops</b>"})
	if v.Text != "<b>Oops</b>" || !hasScreen(v, "home") {
		t.Fatalf("%+v %v", v, buttons(v))
	}
	if strings.Contains(v.Text, "&lt;") {
		t.Fatal("notice text is already HTML: it must not be escaped again")
	}
}
