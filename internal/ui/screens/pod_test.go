package screens

import (
	"strings"
	"testing"
	"time"

	"kbot/internal/k8s"
	"kbot/internal/ui"
)

var podParams = ui.Params{"ns": "dev", "name": "web-1", "kind": "deployments", "workload": "web"}

func podCluster() *fakeCluster {
	return &fakeCluster{pod: k8s.PodDetail{Name: "web-1", Namespace: "dev", Phase: "Running", Ready: "1/1", Node: "cp", IP: "10.0.0.5",
		Containers: []string{"app"}, Created: time.Now().Add(-time.Hour)}}
}

func TestPodScreenButtonsFollowPermissions(t *testing.T) {
	env, az, _, _ := newEnv()
	env.Cluster = podCluster()
	v := render(t, env, "pod", podParams)
	for _, s := range []string{"describe", "events", "logs", "pod.delete"} {
		if !hasScreen(v, s) {
			t.Fatalf("missing %s: %v", s, buttons(v))
		}
	}
	az.deny["list events in dev"] = true
	az.deny["get pods/log in dev"] = true
	az.deny["delete pods in dev"] = true
	v = render(t, env, "pod", podParams)
	for _, s := range []string{"events", "logs", "pod.delete"} {
		if hasScreen(v, s) {
			t.Fatalf("%s must be hidden: %v", s, buttons(v))
		}
	}
	if !hasScreen(v, "describe") {
		t.Fatal("describe needs only `get pods`, which the user clearly has")
	}
}

func TestPodBackGoesToItsListWithWorkloadContext(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = podCluster()
	v := render(t, env, "pod", podParams)
	for _, row := range v.Rows {
		for _, b := range row {
			if b.Label == "◀︎ Back" {
				if b.Target.Screen != "pods" || b.Target.Params["name"] != "web" || b.Target.Params["kind"] != "deployments" {
					t.Fatalf("%+v", b.Target)
				}
			}
		}
	}
}

func TestDescribeShortIsInlineAndEscaped(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{describe: "Name: web-1\nNote: <b>&</b>"}
	v := render(t, env, "describe", podParams)
	if v.Document != nil || !strings.Contains(v.Text, "&lt;b&gt;&amp;&lt;/b&gt;") || strings.Contains(v.Text, "<b>&</b>") {
		t.Fatalf("%+v", v)
	}
}

func TestDescribeLongBecomesFile(t *testing.T) {
	env, _, _, _ := newEnv()
	long := strings.Repeat("line &\n", 1000)
	env.Cluster = &fakeCluster{describe: long}
	v := render(t, env, "describe", podParams)
	if v.Document == nil || v.Document.Name != "web-1-describe.txt" || string(v.Document.Data) != long {
		t.Fatalf("document: %+v", v.Document)
	}
	if n := len([]rune(v.Text)); n > 4096 {
		t.Fatalf("text is %d runes, must fit one Telegram message", n)
	}
	if !strings.Contains(v.Text, "full text is in the file") {
		t.Fatalf("missing truncation note: %s", v.Text)
	}
}

func TestEvents(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = &fakeCluster{events: []k8s.EventInfo{
		{Type: "Warning", Reason: "BackOff", Message: "Back-off <restarting>", Last: time.Now().Add(-2 * time.Minute), Count: 3},
	}}
	v := render(t, env, "events", podParams)
	for _, sub := range []string{"Warning", "BackOff", "&lt;restarting&gt;", "x3"} {
		if !strings.Contains(v.Text, sub) {
			t.Errorf("missing %q in %s", sub, v.Text)
		}
	}
	env.Cluster = &fakeCluster{}
	v = render(t, env, "events", podParams)
	if !strings.Contains(v.Text, "Nothing here") {
		t.Fatalf("empty events: %s", v.Text)
	}
}
