package screens

import (
	"context"
	"errors"

	"kbot/internal/k8s"
	"kbot/internal/textfit"
	"kbot/internal/ui"
)

func init() {
	add("logs", logsPick)
	add("logs.view", logsView)
	add("logs.file", logsFile)
	add("logs.live", logsLive)
	add("logs.stop", logsStop)
}

func logAction(p ui.Params) k8s.Action {
	return k8s.Action{Verb: "get", Resource: "pods", Subresource: "log", Namespace: p.Get("ns"), Name: p.Get("name")}
}

func logTarget(screen string, p ui.Params, extra ...string) *ui.Target {
	params := ui.Params{
		"ns": p.Get("ns"), "name": p.Get("name"), "kind": p.Get("kind"),
		"workload": p.Get("workload"), "container": p.Get("container"),
	}
	for i := 0; i+1 < len(extra); i += 2 {
		params[extra[i]] = extra[i+1]
	}
	return &ui.Target{Screen: screen, Params: params}
}

func logsDenied(env *ui.Env, p ui.Params) ui.View {
	return ui.View{Text: env.T("logs.denied"), Rows: [][]ui.Button{ui.BackRow(env, *podTarget("pod", p))}}
}

func logsPick(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	if !env.Authz.Can(ctx, logAction(p)) {
		return logsDenied(env, p), nil
	}
	d, err := env.Cluster.Pod(ctx, env.Token, p.Get("ns"), p.Get("name"))
	if err != nil {
		return ui.View{}, err
	}
	if len(d.Containers) == 1 {
		q := ui.Params{}
		for k, v := range p {
			q[k] = v
		}
		q["container"] = d.Containers[0]
		return logsView(ctx, env, q)
	}
	var rows [][]ui.Button
	for _, c := range d.Containers {
		rows = append(rows, []ui.Button{{Label: c, Target: logTarget("logs.view", p, "container", c)}})
	}
	rows = append(rows, ui.BackRow(env, *podTarget("pod", p)))
	return ui.View{Text: env.T("logs.choose", ui.Esc(p.Get("name"))), Rows: rows}, nil
}

func tailChoice(env *ui.Env, p ui.Params) int64 {
	switch n := int64(p.Int("tail", 0)); n {
	case 50, 100, 500:
		return n
	}
	return env.LogTailDefault
}

func logsView(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	if !env.Authz.Can(ctx, logAction(p)) {
		return logsDenied(env, p), nil
	}
	tail := tailChoice(env, p)
	raw, err := env.Cluster.Logs(ctx, env.Token, p.Get("ns"), p.Get("name"), p.Get("container"), tail)
	if err != nil {
		return ui.View{}, err
	}
	text := env.T("logs.title", ui.Esc(p.Get("name")), ui.Esc(p.Get("container")), tail)
	if raw == "" {
		text += "\n" + env.T("empty")
	} else {
		body, cut := textfit.Tail(raw, inlineMax)
		text += "\n<pre>" + body + "</pre>"
		if cut {
			text += env.T("logs.cut")
		}
	}
	rows := ui.Pair(
		ui.Button{Label: "50", Target: logTarget("logs.view", p, "tail", "50")},
		ui.Button{Label: "100", Target: logTarget("logs.view", p, "tail", "100")},
		ui.Button{Label: "500", Target: logTarget("logs.view", p, "tail", "500")},
		ui.Button{Label: env.T("logs.file"), Target: logTarget("logs.file", p)},
		ui.Button{Label: env.T("logs.live"), Target: logTarget("logs.live", p)},
	)
	return ui.View{Text: text, Rows: append(rows, ui.BackRow(env, *podTarget("pod", p)))}, nil
}

// checkFresh is the "before executing" access review: never from the cache.
func checkFresh(ctx context.Context, env *ui.Env, act k8s.Action) (bool, error) {
	ok, _, err := env.Authz.Check(ctx, act)
	return ok, err
}

func logsFile(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	ok, err := checkFresh(ctx, env, logAction(p))
	if err != nil {
		return ui.View{}, err
	}
	if !ok {
		return logsDenied(env, p), nil
	}
	raw, err := env.Cluster.LogsFull(ctx, env.Token, p.Get("ns"), p.Get("name"), p.Get("container"), env.LogFileMax)
	if err != nil {
		return ui.View{}, err
	}
	back := [][]ui.Button{ui.BackRow(env, *logTarget("logs.view", p))}
	if raw == "" {
		return ui.View{Text: env.T("empty"), Rows: back}, nil
	}
	return ui.View{
		Text:     env.T("logs.file.sent", ui.Esc(p.Get("container")), env.LogFileMax),
		Rows:     back,
		Document: &ui.File{Name: p.Get("name") + "-" + p.Get("container") + ".log.txt", Data: []byte(raw)},
	}, nil
}

func logsLive(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	ok, err := checkFresh(ctx, env, logAction(p))
	if err != nil {
		return ui.View{}, err
	}
	if !ok {
		return logsDenied(env, p), nil
	}
	back := ui.BackRow(env, *logTarget("logs.view", p))
	if err := env.Logs.StartLive(ctx, p.Get("ns"), p.Get("name"), p.Get("container")); err != nil {
		if errors.Is(err, ui.ErrLiveBusy) {
			return ui.View{Text: env.T("logs.live.busy"), Rows: [][]ui.Button{back}}, nil
		}
		return ui.View{}, err
	}
	return ui.View{
		Text: env.T("logs.live.on", ui.Esc(p.Get("name"))),
		Rows: [][]ui.Button{{{Label: env.T("logs.stop"), Target: logTarget("logs.stop", p)}}, back},
	}, nil
}

func logsStop(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	env.Logs.StopLive()
	return logsView(ctx, env, p)
}
