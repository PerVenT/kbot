package screens

import (
	"context"

	"kbot/internal/ui"
)

func init() { add("notice", notice) }

// notice shows a message the caller built and escaped itself (errors, denials).
func notice(_ context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	return ui.View{Text: p.Get("text"), Rows: [][]ui.Button{ui.HomeRow(env)}}, nil
}
