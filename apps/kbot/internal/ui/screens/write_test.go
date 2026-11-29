package screens

import (
	"context"
	"errors"
	"strings"
	"testing"

	"kbot/internal/k8s"
	"kbot/internal/ui"
)

var wl = ui.Params{"ns": "dev", "kind": "deployments", "name": "web"}

type auditRows struct{ rows []string }

func withAudit(env *ui.Env) *auditRows {
	a := &auditRows{}
	env.Audit = func(action, resource string, err error) {
		res := "ok"
		if err != nil {
			res = "error"
		}
		a.rows = append(a.rows, action+"|"+resource+"|"+res)
	}
	return a
}

func TestRestartConfirmDoesNothing(t *testing.T) {
	env, _, _, _ := newEnv()
	cl := &fakeCluster{}
	env.Cluster = cl
	v := render(t, env, "restart", wl)
	if len(cl.restarted) != 0 {
		t.Fatal("the confirmation screen must not execute anything")
	}
	if !hasScreen(v, "restart.do") || !hasScreen(v, "workload") || !strings.Contains(v.Text, "Restart <b>web</b>") {
		t.Fatalf("%s %v", v.Text, buttons(v))
	}
}

func TestRestartDoRunsFreshCheckThenActsAndAudits(t *testing.T) {
	env, az, _, _ := newEnv()
	cl := &fakeCluster{}
	env.Cluster = cl
	a := withAudit(env)
	v := render(t, env, "restart.do", wl)
	if len(cl.restarted) != 1 || cl.restarted[0] != "deployments/dev/web" {
		t.Fatalf("%v", cl.restarted)
	}
	if len(az.checks) != 1 || az.checks[0].Verb != "patch" || az.checks[0].Group != "apps" || az.checks[0].Resource != "deployments" {
		t.Fatalf("fresh access review expected: %+v", az.checks)
	}
	if len(a.rows) != 1 || a.rows[0] != "restart|deployments/dev/web|ok" {
		t.Fatalf("audit: %v", a.rows)
	}
	if !strings.Contains(v.Text, "Restart of <b>web</b> started") {
		t.Fatalf("%s", v.Text)
	}
}

func TestRestartDoBlockedWhenFreshCheckDeniesEvenIfDisplayAllowed(t *testing.T) {
	env, az, _, _ := newEnv()
	cl := &fakeCluster{}
	env.Cluster = cl
	a := withAudit(env)
	az.checkDeny["patch deployments in dev"] = true // Can() still says yes (stale cache)
	v := render(t, env, "restart.do", wl)
	if len(cl.restarted) != 0 {
		t.Fatal("denied by the fresh check: nothing may be executed")
	}
	if !strings.Contains(v.Text, "Not allowed: patch deployments in dev") {
		t.Fatalf("%s", v.Text)
	}
	if len(a.rows) != 1 || !strings.HasSuffix(a.rows[0], "|error") {
		t.Fatalf("denials are audited too: %v", a.rows)
	}
}

func TestRestartDoAuditsExecutionFailureAndPropagates(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{err: errBoom}
	a := withAudit(env)
	if _, err := newRouter().Render(context.Background(), env, ui.Target{Screen: "restart.do", Params: wl}); !errors.Is(err, errBoom) {
		t.Fatalf("got %v", err)
	}
	if len(a.rows) != 1 || !strings.HasSuffix(a.rows[0], "|error") {
		t.Fatalf("%v", a.rows)
	}
}

func TestScalePickerAndConfirm(t *testing.T) {
	env, _, _, _ := newEnv()
	cl := &fakeCluster{workload: k8s.WorkloadInfo{Kind: k8s.Deployments, Name: "web", Desired: 3}}
	env.Cluster = cl
	v := render(t, env, "scale", wl)
	labels := buttons(v)
	for _, l := range []string{"−1", "+1", "0", "1", "2", "3", "5"} {
		if labels[l] != "scale.confirm" {
			t.Fatalf("button %q missing: %v", l, labels)
		}
	}
	if !strings.Contains(v.Text, "Current replicas: 3") {
		t.Fatalf("%s", v.Text)
	}
	var plus *ui.Target
	for _, row := range v.Rows {
		for _, b := range row {
			if b.Label == "+1" {
				plus = b.Target
			}
		}
	}
	if plus.Params["to"] != "4" || plus.Params["from"] != "3" {
		t.Fatalf("%+v", plus)
	}
	if len(cl.scaled) != 0 {
		t.Fatal("picker must not scale")
	}

	cl.workload.Desired = 0
	v = render(t, env, "scale", wl)
	if _, ok := buttons(v)["−1"]; ok {
		t.Fatal("−1 must be hidden at 0 replicas")
	}
}

func TestScaleConfirmThenDo(t *testing.T) {
	env, az, _, _ := newEnv()
	cl := &fakeCluster{}
	env.Cluster = cl
	a := withAudit(env)
	p := ui.Params{"ns": "dev", "kind": "deployments", "name": "web", "from": "3", "to": "5"}
	v := render(t, env, "scale.confirm", p)
	if !hasScreen(v, "scale.do") || !strings.Contains(v.Text, "3 → 5") || len(cl.scaled) != 0 {
		t.Fatalf("%s %v %v", v.Text, buttons(v), cl.scaled)
	}
	render(t, env, "scale.do", p)
	if len(cl.scaled) != 1 || cl.scaled[0] != "deployments/dev/web=5" {
		t.Fatalf("%v", cl.scaled)
	}
	if az.checks[0].Subresource != "scale" || az.checks[0].Verb != "patch" {
		t.Fatalf("scale needs patch on the scale subresource: %+v", az.checks[0])
	}
	if len(a.rows) != 1 || a.rows[0] != "scale:5|deployments/dev/web|ok" {
		t.Fatalf("%v", a.rows)
	}
}

func TestScaleDoRejectsBadInput(t *testing.T) {
	env, _, _, _ := newEnv()
	cl := &fakeCluster{}
	env.Cluster = cl
	r := newRouter()
	for _, bad := range []ui.Params{
		{"ns": "dev", "kind": "deployments", "name": "web", "to": "-1"},
		{"ns": "dev", "kind": "deployments", "name": "web", "to": "101"},
		{"ns": "dev", "kind": "deployments", "name": "web", "to": "x"},
		{"ns": "dev", "kind": "daemonsets", "name": "agent", "to": "2"},
		{"ns": "dev", "kind": "jobs", "name": "j", "to": "2"},
	} {
		if _, err := r.Render(context.Background(), env, ui.Target{Screen: "scale.do", Params: bad}); err == nil {
			t.Errorf("%v must be rejected", bad)
		}
	}
	if len(cl.scaled) != 0 {
		t.Fatalf("nothing may be scaled on bad input: %v", cl.scaled)
	}
}

func TestPodDeleteConfirmThenDo(t *testing.T) {
	env, az, _, _ := newEnv()
	cl := &fakeCluster{}
	env.Cluster = cl
	a := withAudit(env)
	p := ui.Params{"ns": "dev", "name": "web-1", "kind": "deployments", "workload": "web"}
	v := render(t, env, "pod.delete", p)
	if len(cl.deleted) != 0 || !hasScreen(v, "pod.delete.do") || !hasScreen(v, "pod") {
		t.Fatalf("%v %v", cl.deleted, buttons(v))
	}
	v = render(t, env, "pod.delete.do", p)
	if len(cl.deleted) != 1 || cl.deleted[0] != "dev/web-1" {
		t.Fatalf("%v", cl.deleted)
	}
	if az.checks[0].Verb != "delete" || az.checks[0].Resource != "pods" || az.checks[0].Name != "web-1" {
		t.Fatalf("%+v", az.checks[0])
	}
	if len(a.rows) != 1 || a.rows[0] != "pod.delete|pods/dev/web-1|ok" {
		t.Fatalf("%v", a.rows)
	}
	if !hasScreen(v, "pods") {
		t.Fatalf("after deleting, go back to the pod list: %v", buttons(v))
	}
}
