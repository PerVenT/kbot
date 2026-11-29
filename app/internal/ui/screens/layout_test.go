package screens

import (
	"regexp"
	"testing"

	"kbot/internal/k8s"
	"kbot/internal/oidc"
	"kbot/internal/ui"
)

var pagerLabel = regexp.MustCompile(`^\d+/\d+$`)

// Telegram sizes a button by how many share its row; the layout rule is at
// most two per row (a pager, which needs prev/page/next, is the one exception).
func TestEveryScreenUsesAtMostTwoButtonsPerRow(t *testing.T) {
	env, _, lg, _ := newEnv()
	lg.da = &oidc.DeviceAuth{UserCode: "X", VerificationURI: "https://idp/v"}
	cl := &fakeCluster{
		nodes:      manyNodes(25),
		namespaces: []string{"default", "dev"},
		workloads:  []k8s.WorkloadInfo{{Name: "web", Ready: 1, Desired: 1}},
		workload:   k8s.WorkloadInfo{Kind: k8s.Deployments, Name: "web", Desired: 3},
		pods:       []k8s.PodInfo{{Name: "web-1", Phase: "Running", Ready: "1/1"}},
		pod:        k8s.PodDetail{Name: "web-1", Containers: []string{"app"}},
		logs:       "line", logsFull: "line",
	}
	env.Cluster = cl
	env.Logs = &fakeLogs{}
	wl := ui.Params{"ns": "dev", "kind": "deployments", "name": "web", "from": "3", "to": "5"}
	pod := ui.Params{"ns": "dev", "name": "web-1", "kind": "deployments", "workload": "web", "container": "app"}
	cases := map[string]ui.Params{
		"login": nil, "login.begin": nil, "home": nil, "settings": nil, "lang": nil, "logout.confirm": nil,
		"nodes": nil, "namespaces": nil, "ns": {"ns": "dev"}, "workloads": {"ns": "dev", "kind": "deployments"},
		"workload": wl, "pods": {"ns": "dev"}, "pod": pod, "describe": pod, "events": pod,
		"logs": pod, "logs.view": pod, "logs.live": pod,
		"restart": wl, "scale": wl, "scale.confirm": wl, "pod.delete": pod,
	}
	for id, p := range cases {
		v := render(t, env, id, p)
		for _, row := range v.Rows {
			if len(row) <= 2 {
				continue
			}
			pager := false
			for _, b := range row {
				if pagerLabel.MatchString(b.Label) {
					pager = true
				}
			}
			if !pager {
				t.Errorf("%s: a row has %d buttons (max 2 outside pagers): %+v", id, len(row), row)
			}
		}
	}
}
