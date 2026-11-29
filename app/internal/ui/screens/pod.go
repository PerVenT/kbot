package screens

import (
	"context"
	"fmt"
	"strings"

	"kbot/internal/k8s"
	"kbot/internal/textfit"
	"kbot/internal/ui"
)

// inlineMax is how many (escaped) characters of a text go into the message
// itself; longer text is cut and offered as a file. It stays well below
// Telegram's 4096 limit to leave room for tags and the surrounding text.
const inlineMax = 3500

func init() {
	add("pod", podScreen)
	add("describe", describeScreen)
	add("events", eventsScreen)
}

// podBack is where "Back" goes from any screen about one pod.
func podBack(p ui.Params) ui.Target {
	params := ui.Params{"ns": p.Get("ns")}
	if p.Get("workload") != "" {
		params["kind"], params["name"] = p.Get("kind"), p.Get("workload")
	}
	return ui.Target{Screen: "pods", Params: params}
}

func podTarget(screen string, p ui.Params) *ui.Target {
	return &ui.Target{Screen: screen, Params: ui.Params{
		"ns": p.Get("ns"), "name": p.Get("name"), "kind": p.Get("kind"), "workload": p.Get("workload"),
	}}
}

func podScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	ns, name := p.Get("ns"), p.Get("name")
	d, err := env.Cluster.Pod(ctx, env.Token, ns, name)
	if err != nil {
		return ui.View{}, err
	}
	items := []ui.Button{{Label: env.T("pod.describe"), Target: podTarget("describe", p)}}
	if env.Authz.Can(ctx, k8s.Action{Verb: "list", Resource: "events", Namespace: ns}) {
		items = append(items, ui.Button{Label: env.T("pod.events"), Target: podTarget("events", p)})
	}
	if env.Authz.Can(ctx, k8s.Action{Verb: "get", Resource: "pods", Subresource: "log", Namespace: ns, Name: name}) {
		items = append(items, ui.Button{Label: env.T("pod.logs"), Target: podTarget("logs", p)})
	}
	if env.Authz.Can(ctx, k8s.Action{Verb: "delete", Resource: "pods", Namespace: ns, Name: name}) {
		items = append(items, ui.Button{Label: env.T("pod.delete"), Target: podTarget("pod.delete", p)})
	}
	rows := append(ui.Pair(items...), ui.BackRow(env, podBack(p)))
	return ui.View{
		Text: env.T("pod.info", ui.Esc(d.Name), ui.Esc(d.Phase), d.Ready, d.Restarts, ui.Esc(d.Node), ui.Esc(d.IP), ui.Age(d.Created, now())),
		Rows: rows,
	}, nil
}

func describeScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	name := p.Get("name")
	text, err := env.Cluster.Describe(ctx, env.Token, p.Get("ns"), name)
	if err != nil {
		return ui.View{}, err
	}
	head, cut := textfit.Head(text, inlineMax)
	v := ui.View{
		Text: "<pre>" + head + "</pre>",
		Rows: [][]ui.Button{ui.BackRow(env, *podTarget("pod", p))},
	}
	if cut {
		v.Text += env.T("describe.cut")
		v.Document = &ui.File{Name: name + "-describe.txt", Data: []byte(text)}
	}
	return v, nil
}

func eventsScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	name := p.Get("name")
	list, err := env.Cluster.Events(ctx, env.Token, p.Get("ns"), name)
	if err != nil {
		return ui.View{}, err
	}
	var b strings.Builder
	for _, e := range list {
		line := fmt.Sprintf("%s %s: %s (%s", e.Type, e.Reason, e.Message, ui.Age(e.Last, now()))
		if e.Count > 1 {
			line += fmt.Sprintf(" x%d", e.Count)
		}
		b.WriteString(line + ")\n")
	}
	text := env.T("events.title", ui.Esc(name))
	if len(list) == 0 {
		text += "\n" + env.T("empty")
	} else {
		body, _ := textfit.Head(b.String(), inlineMax)
		text += "\n<pre>" + body + "</pre>"
	}
	return ui.View{Text: text, Rows: [][]ui.Button{ui.BackRow(env, *podTarget("pod", p))}}, nil
}
