package screens

import (
	"fmt"
	"strings"
	"testing"

	"kbot/internal/k8s"
	"kbot/internal/ui"
)

func manyNodes(n int) []k8s.NodeInfo {
	out := make([]k8s.NodeInfo, n)
	for i := range out {
		out[i] = k8s.NodeInfo{Name: fmt.Sprintf("node-%02d", i), Ready: i%2 == 0}
	}
	return out
}

func TestNodesPaged(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{nodes: manyNodes(25)}
	v := render(t, env, "nodes", nil)
	nodeButtons := 0
	for _, s := range buttons(v) {
		if s == "node" {
			nodeButtons++
		}
	}
	if nodeButtons != 10 {
		t.Fatalf("page 1 must hold 10 nodes, got %d", nodeButtons)
	}
	if _, ok := buttons(v)["1/3"]; !ok {
		t.Fatalf("pager missing: %v", buttons(v))
	}
	v = render(t, env, "nodes", ui.Params{"page": "2"})
	nodeButtons = 0
	for _, s := range buttons(v) {
		if s == "node" {
			nodeButtons++
		}
	}
	if nodeButtons != 5 {
		t.Fatalf("last page must hold 5 nodes, got %d", nodeButtons)
	}
}

func TestNodeDetailIsEscaped(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{nodeText: "Name: <img src=x>\nOS: a & b"}
	v := render(t, env, "node", ui.Params{"name": "n1"})
	if strings.Contains(v.Text, "<img") || !strings.Contains(v.Text, "&lt;img") || !strings.Contains(v.Text, "a &amp; b") {
		t.Fatalf("not escaped:\n%s", v.Text)
	}
}

func TestClusterErrorsBubbleUp(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{err: errBoom}
	if _, err := newRouter().Render(t.Context(), env, ui.Target{Screen: "nodes"}); err != errBoom {
		t.Fatalf("screens must return cluster errors unchanged, got %v", err)
	}
}

// Review Focus 4: nothing to show must be an explanation, not a failure.
func TestNamespacesEmptyExplains(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{namespaces: nil}
	v := render(t, env, "namespaces", nil)
	if !strings.Contains(v.Text, "No namespaces available") {
		t.Fatalf("%s", v.Text)
	}
	env.Cluster = &fakeCluster{namespaces: []string{"default", "dev"}}
	v = render(t, env, "namespaces", nil)
	if buttons(v)["default"] != "ns" || buttons(v)["dev"] != "ns" {
		t.Fatalf("%v", buttons(v))
	}
}

func TestNsHidesKindsWithoutList(t *testing.T) {
	env, az, _, _ := newEnv()
	v := render(t, env, "ns", ui.Params{"ns": "dev"})
	n := 0
	for _, s := range buttons(v) {
		if s == "workloads" {
			n++
		}
	}
	if n != 3 || !hasScreen(v, "pods") {
		t.Fatalf("want 3 workload kinds + pods: %v", buttons(v))
	}
	az.deny["list statefulsets in dev"] = true
	az.deny["list pods in dev"] = true
	v = render(t, env, "ns", ui.Params{"ns": "dev"})
	if _, ok := buttons(v)["StatefulSets"]; ok {
		t.Fatal("StatefulSets must be hidden without `list statefulsets`")
	}
	if hasScreen(v, "pods") {
		t.Fatal("Pods must be hidden without `list pods`")
	}
}

func TestWorkloadsListAndRejectUnknownKind(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{workloads: []k8s.WorkloadInfo{{Kind: k8s.Deployments, Name: "web", Ready: 2, Desired: 3}}}
	v := render(t, env, "workloads", ui.Params{"ns": "dev", "kind": "deployments"})
	if buttons(v)["web  2/3"] != "workload" {
		t.Fatalf("%v", buttons(v))
	}
	if _, err := newRouter().Render(t.Context(), env, ui.Target{Screen: "workloads", Params: ui.Params{"ns": "dev", "kind": "jobs"}}); err == nil {
		t.Fatal("unknown kind must be an error")
	}
}

func TestWorkloadActionsFollowPermissions(t *testing.T) {
	env, az, _, _ := newEnv()
	env.Cluster = &fakeCluster{workload: k8s.WorkloadInfo{Kind: k8s.Deployments, Name: "web", Ready: 1, Desired: 1}}
	p := ui.Params{"ns": "dev", "kind": "deployments", "name": "web"}
	v := render(t, env, "workload", p)
	if !hasScreen(v, "restart") || !hasScreen(v, "scale") || !hasScreen(v, "pods") {
		t.Fatalf("%v", buttons(v))
	}
	az.deny["patch deployments in dev"] = true
	v = render(t, env, "workload", p)
	if hasScreen(v, "restart") || !hasScreen(v, "scale") {
		t.Fatalf("restart hidden, scale still allowed: %v", buttons(v))
	}
	az.deny["patch deployments/scale in dev"] = true
	v = render(t, env, "workload", p)
	if hasScreen(v, "scale") {
		t.Fatalf("scale must be hidden: %v", buttons(v))
	}
}

func TestDaemonSetHasNoScale(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{workload: k8s.WorkloadInfo{Kind: k8s.DaemonSets, Name: "agent", Ready: 1, Desired: 1}}
	v := render(t, env, "workload", ui.Params{"ns": "dev", "kind": "daemonsets", "name": "agent"})
	if hasScreen(v, "scale") || !hasScreen(v, "restart") {
		t.Fatalf("daemonsets restart but never scale: %v", buttons(v))
	}
}

func TestPodsListAndBackTarget(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{pods: []k8s.PodInfo{{Name: "web-1", Phase: "Running", Ready: "1/1"}, {Name: "web-2", Phase: "CrashLoopBackOff", Ready: "0/1"}}}
	v := render(t, env, "pods", ui.Params{"ns": "dev", "kind": "deployments", "name": "web"})
	if buttons(v)["🟢 web-1  1/1"] != "pod" || buttons(v)["🔴 web-2  0/1"] != "pod" {
		t.Fatalf("%v", buttons(v))
	}
	var back *ui.Target
	for _, row := range v.Rows {
		for _, b := range row {
			if b.Label == "◀︎ Back" {
				back = b.Target
			}
		}
	}
	if back == nil || back.Screen != "workload" || back.Params["name"] != "web" {
		t.Fatalf("back from a workload's pods returns to the workload: %+v", back)
	}
	v = render(t, env, "pods", ui.Params{"ns": "dev"})
	for _, row := range v.Rows {
		for _, b := range row {
			if b.Label == "◀︎ Back" && b.Target.Screen != "ns" {
				t.Fatalf("back from namespace pods returns to ns: %+v", b.Target)
			}
		}
	}
}
