package screens

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"kbot/internal/k8s"
	"kbot/internal/ui"
)

func init() {
	add("restart", restartConfirm)
	add("restart.do", restartDo)
	add("scale", scalePicker)
	add("scale.confirm", scaleConfirm)
	add("scale.do", scaleDo)
	add("pod.delete", podDeleteConfirm)
	add("pod.delete.do", podDeleteDo)
}

var errDenied = errors.New("access review denied")

func wlTarget(screen string, p ui.Params, extra ...string) *ui.Target {
	params := ui.Params{"ns": p.Get("ns"), "kind": p.Get("kind"), "name": p.Get("name")}
	for i := 0; i+1 < len(extra); i += 2 {
		params[extra[i]] = extra[i+1]
	}
	return &ui.Target{Screen: screen, Params: params}
}

func wlResource(p ui.Params) string {
	return p.Get("kind") + "/" + p.Get("ns") + "/" + p.Get("name")
}

// guard runs the fresh access review that must precede every write. On a
// denial it audits the attempt and returns the view to show instead.
func guard(ctx context.Context, env *ui.Env, act k8s.Action, auditAction, resource string, back ui.Target) (*ui.View, error) {
	ok, reason, err := env.Authz.Check(ctx, act)
	if err != nil {
		return nil, err
	}
	if ok {
		return nil, nil
	}
	env.Audit(auditAction, resource, errDenied)
	msg := act.String()
	if reason != "" {
		msg += " (" + reason + ")"
	}
	return &ui.View{Text: env.T("err.denied", ui.Esc(msg)), Rows: [][]ui.Button{ui.BackRow(env, back)}}, nil
}

func restartAction(p ui.Params) k8s.Action {
	return k8s.Action{Verb: "patch", Group: "apps", Resource: p.Get("kind"), Namespace: p.Get("ns"), Name: p.Get("name")}
}

func restartConfirm(_ context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	kind, err := kindOf(p)
	if err != nil {
		return ui.View{}, err
	}
	return ui.ConfirmView(env,
		env.T("restart.confirm", ui.Esc(p.Get("name")), kindLabel(env, kind), ui.Esc(p.Get("ns"))),
		*wlTarget("restart.do", p), *wlTarget("workload", p)), nil
}

func restartDo(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	kind, err := kindOf(p)
	if err != nil {
		return ui.View{}, err
	}
	back := *wlTarget("workload", p)
	if denied, err := guard(ctx, env, restartAction(p), "restart", wlResource(p), back); err != nil || denied != nil {
		if denied != nil {
			return *denied, nil
		}
		return ui.View{}, err
	}
	err = env.Cluster.Restart(ctx, env.Token, kind, p.Get("ns"), p.Get("name"))
	env.Audit("restart", wlResource(p), err)
	if err != nil {
		return ui.View{}, err
	}
	return ui.View{Text: env.T("restart.done", ui.Esc(p.Get("name"))), Rows: [][]ui.Button{ui.BackRow(env, back)}}, nil
}

func scalePicker(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	kind, err := kindOf(p)
	if err != nil {
		return ui.View{}, err
	}
	if kind == k8s.DaemonSets {
		return ui.View{}, k8s.ErrNotScalable
	}
	w, err := env.Cluster.Workload(ctx, env.Token, kind, p.Get("ns"), p.Get("name"))
	if err != nil {
		return ui.View{}, err
	}
	cur := int(w.Desired)
	to := func(label string, n int) ui.Button {
		return ui.Button{Label: label, Target: wlTarget("scale.confirm", p, "from", strconv.Itoa(cur), "to", strconv.Itoa(n))}
	}
	var step []ui.Button
	if cur > 0 {
		step = append(step, to("−1", cur-1))
	}
	if cur < 100 {
		step = append(step, to("+1", cur+1))
	}
	var presets []ui.Button
	for _, n := range []int{0, 1, 2, 3, 5} {
		presets = append(presets, to(strconv.Itoa(n), n))
	}
	rows := append(ui.Pair(step...), ui.Pair(presets...)...)
	return ui.View{
		Text: env.T("scale.title", ui.Esc(p.Get("name")), cur),
		Rows: append(rows, ui.BackRow(env, *wlTarget("workload", p))),
	}, nil
}

func scaleTo(p ui.Params) (int32, error) {
	n, err := strconv.Atoi(p.Get("to"))
	if err != nil || n < 0 || n > 100 {
		return 0, k8s.ErrBadReplicas
	}
	return int32(n), nil
}

func scaleConfirm(_ context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	if _, err := kindOf(p); err != nil {
		return ui.View{}, err
	}
	to, err := scaleTo(p)
	if err != nil {
		return ui.View{}, err
	}
	from := p.Int("from", 0)
	return ui.ConfirmView(env,
		env.T("scale.confirm", ui.Esc(p.Get("name")), from, to),
		*wlTarget("scale.do", p, "to", strconv.Itoa(int(to))), *wlTarget("scale", p)), nil
}

func scaleDo(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	kind, err := kindOf(p)
	if err != nil {
		return ui.View{}, err
	}
	if kind == k8s.DaemonSets {
		return ui.View{}, k8s.ErrNotScalable
	}
	to, err := scaleTo(p)
	if err != nil {
		return ui.View{}, err
	}
	back := *wlTarget("workload", p)
	act := k8s.Action{Verb: "patch", Group: "apps", Resource: p.Get("kind"), Subresource: "scale", Namespace: p.Get("ns"), Name: p.Get("name")}
	action := fmt.Sprintf("scale:%d", to)
	if denied, err := guard(ctx, env, act, action, wlResource(p), back); err != nil || denied != nil {
		if denied != nil {
			return *denied, nil
		}
		return ui.View{}, err
	}
	err = env.Cluster.Scale(ctx, env.Token, kind, p.Get("ns"), p.Get("name"), to)
	env.Audit(action, wlResource(p), err)
	if err != nil {
		return ui.View{}, err
	}
	return ui.View{Text: env.T("scale.done", ui.Esc(p.Get("name")), to), Rows: [][]ui.Button{ui.BackRow(env, back)}}, nil
}

func podDeleteConfirm(_ context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	return ui.ConfirmView(env,
		env.T("pod.delete.confirm", ui.Esc(p.Get("name")), ui.Esc(p.Get("ns"))),
		*podTarget("pod.delete.do", p), *podTarget("pod", p)), nil
}

func podDeleteDo(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	ns, name := p.Get("ns"), p.Get("name")
	resource := "pods/" + ns + "/" + name
	back := podBack(p)
	act := k8s.Action{Verb: "delete", Resource: "pods", Namespace: ns, Name: name}
	if denied, err := guard(ctx, env, act, "pod.delete", resource, *podTarget("pod", p)); err != nil || denied != nil {
		if denied != nil {
			return *denied, nil
		}
		return ui.View{}, err
	}
	err := env.Cluster.DeletePod(ctx, env.Token, ns, name)
	env.Audit("pod.delete", resource, err)
	if err != nil {
		return ui.View{}, err
	}
	return ui.View{Text: env.T("pod.delete.done", ui.Esc(name)), Rows: [][]ui.Button{ui.BackRow(env, back)}}, nil
}
