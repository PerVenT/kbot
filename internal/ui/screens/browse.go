package screens

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kbot/internal/k8s"
	"kbot/internal/ui"
)

const pageSize = 10

// now is replaceable in tests.
var now = time.Now

func init() {
	add("nodes", nodesScreen)
	add("node", nodeScreen)
	add("namespaces", namespacesScreen)
	add("ns", nsScreen)
	add("workloads", workloadsScreen)
	add("workload", workloadScreen)
	add("pods", podsScreen)
}

func kindOf(p ui.Params) (k8s.Kind, error) {
	k := k8s.Kind(p.Get("kind"))
	if !k.Valid() {
		return "", fmt.Errorf("unknown workload kind %q", p.Get("kind"))
	}
	return k, nil
}

func kindLabel(env *ui.Env, k k8s.Kind) string { return env.T("kind." + string(k)) }

func nodesScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	list, err := env.Cluster.Nodes(ctx, env.Token)
	if err != nil {
		return ui.View{}, err
	}
	page, cur, pages := ui.Paginate(list, p.Int("page", 0), pageSize)
	var rows [][]ui.Button
	for _, n := range page {
		icon := "✅"
		if !n.Ready {
			icon = "⚠️"
		}
		rows = append(rows, []ui.Button{btn(icon+" "+n.Name, "node", "name", n.Name)})
	}
	if pr := ui.PagerRow(env, "nodes", p, cur, pages); pr != nil {
		rows = append(rows, pr)
	}
	rows = append(rows, ui.HomeRow(env))
	text := env.T("nodes.title")
	if len(list) == 0 {
		text += "\n" + env.T("empty")
	}
	return ui.View{Text: text, Rows: rows}, nil
}

func nodeScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	info, err := env.Cluster.Node(ctx, env.Token, p.Get("name"))
	if err != nil {
		return ui.View{}, err
	}
	return ui.View{
		Text: "<b>" + ui.Esc(p.Get("name")) + "</b>\n<pre>" + ui.Esc(info) + "</pre>",
		Rows: [][]ui.Button{ui.BackRow(env, ui.Target{Screen: "nodes"})},
	}, nil
}

func namespacesScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	list, err := env.Cluster.Namespaces(ctx, env.TG, env.Token)
	if err != nil {
		return ui.View{}, err
	}
	if len(list) == 0 {
		return ui.View{Text: env.T("namespaces.empty"), Rows: [][]ui.Button{ui.HomeRow(env)}}, nil
	}
	page, cur, pages := ui.Paginate(list, p.Int("page", 0), pageSize)
	var rows [][]ui.Button
	for _, ns := range page {
		rows = append(rows, []ui.Button{btn(ns, "ns", "ns", ns)})
	}
	if pr := ui.PagerRow(env, "namespaces", p, cur, pages); pr != nil {
		rows = append(rows, pr)
	}
	rows = append(rows, ui.HomeRow(env))
	return ui.View{Text: env.T("namespaces.title"), Rows: rows}, nil
}

func nsScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	ns := p.Get("ns")
	var rows [][]ui.Button
	for _, k := range []k8s.Kind{k8s.Deployments, k8s.StatefulSets, k8s.DaemonSets} {
		if env.Authz.Can(ctx, k8s.Action{Verb: "list", Group: "apps", Resource: string(k), Namespace: ns}) {
			rows = append(rows, []ui.Button{btn(kindLabel(env, k), "workloads", "ns", ns, "kind", string(k))})
		}
	}
	if env.Authz.Can(ctx, k8s.Action{Verb: "list", Resource: "pods", Namespace: ns}) {
		rows = append(rows, []ui.Button{btn(env.T("ns.pods"), "pods", "ns", ns)})
	}
	rows = append(rows, ui.BackRow(env, ui.Target{Screen: "namespaces"}))
	return ui.View{Text: env.T("ns.title", ui.Esc(ns)), Rows: rows}, nil
}

func workloadsScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	kind, err := kindOf(p)
	if err != nil {
		return ui.View{}, err
	}
	ns := p.Get("ns")
	list, err := env.Cluster.Workloads(ctx, env.Token, kind, ns)
	if err != nil {
		return ui.View{}, err
	}
	page, cur, pages := ui.Paginate(list, p.Int("page", 0), pageSize)
	var rows [][]ui.Button
	for _, w := range page {
		rows = append(rows, []ui.Button{btn(fmt.Sprintf("%s  %d/%d", w.Name, w.Ready, w.Desired),
			"workload", "ns", ns, "kind", string(kind), "name", w.Name)})
	}
	if pr := ui.PagerRow(env, "workloads", p, cur, pages); pr != nil {
		rows = append(rows, pr)
	}
	rows = append(rows, ui.BackRow(env, ui.Target{Screen: "ns", Params: ui.Params{"ns": ns}}))
	text := env.T("workloads.title", kindLabel(env, kind), ui.Esc(ns))
	if len(list) == 0 {
		text += "\n" + env.T("empty")
	}
	return ui.View{Text: text, Rows: rows}, nil
}

func workloadScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	kind, err := kindOf(p)
	if err != nil {
		return ui.View{}, err
	}
	ns, name := p.Get("ns"), p.Get("name")
	w, err := env.Cluster.Workload(ctx, env.Token, kind, ns, name)
	if err != nil {
		return ui.View{}, err
	}
	rows := [][]ui.Button{{btn(env.T("workload.pods"), "pods", "ns", ns, "kind", string(kind), "name", name)}}
	if env.Authz.Can(ctx, k8s.Action{Verb: "patch", Group: "apps", Resource: string(kind), Namespace: ns, Name: name}) {
		rows = append(rows, []ui.Button{btn(env.T("workload.restart"), "restart", "ns", ns, "kind", string(kind), "name", name)})
	}
	if kind != k8s.DaemonSets &&
		env.Authz.Can(ctx, k8s.Action{Verb: "patch", Group: "apps", Resource: string(kind), Subresource: "scale", Namespace: ns, Name: name}) {
		rows = append(rows, []ui.Button{btn(env.T("workload.scale"), "scale", "ns", ns, "kind", string(kind), "name", name)})
	}
	rows = append(rows, ui.BackRow(env, ui.Target{Screen: "workloads", Params: ui.Params{"ns": ns, "kind": string(kind)}}))
	return ui.View{
		Text: env.T("workload.info", ui.Esc(w.Name), kindLabel(env, kind), w.Ready, w.Desired, ui.Age(w.Created, now())),
		Rows: rows,
	}, nil
}

func phaseIcon(phase string) string {
	switch phase {
	case "Running":
		return "🟢"
	case "Succeeded", "Completed":
		return "⚪"
	case "Pending", "ContainerCreating", "PodInitializing":
		return "🟡"
	default:
		return "🔴"
	}
}

func podsScreen(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	ns, workload := p.Get("ns"), p.Get("name")
	var kind k8s.Kind
	if workload != "" {
		var err error
		if kind, err = kindOf(p); err != nil {
			return ui.View{}, err
		}
	}
	list, err := env.Cluster.Pods(ctx, env.Token, ns, kind, workload)
	if err != nil {
		return ui.View{}, err
	}
	page, cur, pages := ui.Paginate(list, p.Int("page", 0), pageSize)
	var rows [][]ui.Button
	for _, pod := range page {
		rows = append(rows, []ui.Button{btn(fmt.Sprintf("%s %s  %s", phaseIcon(pod.Phase), pod.Name, pod.Ready),
			"pod", "ns", ns, "name", pod.Name, "kind", string(kind), "workload", workload)})
	}
	if pr := ui.PagerRow(env, "pods", p, cur, pages); pr != nil {
		rows = append(rows, pr)
	}
	back := ui.Target{Screen: "ns", Params: ui.Params{"ns": ns}}
	if workload != "" {
		back = ui.Target{Screen: "workload", Params: ui.Params{"ns": ns, "kind": string(kind), "name": workload}}
	}
	rows = append(rows, ui.BackRow(env, back))
	text := env.T("pods.title", ui.Esc(ns))
	if workload != "" {
		text += " · " + ui.Esc(strings.TrimSpace(workload))
	}
	if len(list) == 0 {
		text += "\n" + env.T("empty")
	}
	return ui.View{Text: text, Rows: rows}, nil
}
