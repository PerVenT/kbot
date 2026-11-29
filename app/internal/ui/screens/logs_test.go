package screens

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"kbot/internal/k8s"
	"kbot/internal/ui"
)

type fakeLogs struct {
	started [][3]string
	stopped int
	err     error
}

func (f *fakeLogs) StartLive(_ context.Context, ns, pod, c string) error {
	f.started = append(f.started, [3]string{ns, pod, c})
	return f.err
}
func (f *fakeLogs) StopLive() { f.stopped++ }

var logParams = ui.Params{"ns": "dev", "name": "web-1", "kind": "deployments", "workload": "web", "container": "app"}

func logsCluster(text string, containers ...string) *fakeCluster {
	return &fakeCluster{logs: text, logsFull: text,
		pod: k8s.PodDetail{Name: "web-1", Namespace: "dev", Containers: containers}}
}

func TestLogsSingleContainerGoesStraightToTail(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = logsCluster("hello", "app")
	v := render(t, env, "logs", ui.Params{"ns": "dev", "name": "web-1"})
	if !strings.Contains(v.Text, "<pre>hello</pre>") {
		t.Fatalf("%s", v.Text)
	}
}

func TestLogsMultipleContainersAskWhich(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = logsCluster("x", "init", "app", "side")
	v := render(t, env, "logs", ui.Params{"ns": "dev", "name": "web-1"})
	b := buttons(v)
	if b["init"] != "logs.view" || b["app"] != "logs.view" || b["side"] != "logs.view" {
		t.Fatalf("%v", b)
	}
}

func TestLogsDeniedWithoutPermission(t *testing.T) {
	env, az, _, _ := newEnv()
	env.Cluster = logsCluster("secret", "app")
	az.deny["get pods/log in dev"] = true
	v := render(t, env, "logs", ui.Params{"ns": "dev", "name": "web-1"})
	if strings.Contains(v.Text, "secret") || !strings.Contains(v.Text, "not allowed") {
		t.Fatalf("%s", v.Text)
	}
}

// Review Focus 2: log lines are untrusted input.
func TestLogViewEscapesAndStaysUnderTelegramLimit(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = logsCluster("ok <script>alert(1)</script> & </pre><b>x</b>", "app")
	v := render(t, env, "logs.view", logParams)
	if strings.Contains(v.Text, "<script>") || strings.Contains(v.Text, "</pre><b>") || !strings.Contains(v.Text, "&lt;script&gt;") {
		t.Fatalf("not escaped:\n%s", v.Text)
	}

	env.Cluster = logsCluster(strings.Repeat("& <x> \n", 3000), "app")
	v = render(t, env, "logs.view", logParams)
	if n := len([]rune(v.Text)); n > 4096 {
		t.Fatalf("message is %d runes, over Telegram's 4096", n)
	}
	if !strings.Contains(v.Text, "end of the log") {
		t.Fatal("truncation note missing")
	}
	broken := regexp.MustCompile(`&(?:amp;|lt;|gt;|#34;|#39;)`)
	stripped := broken.ReplaceAllString(v.Text, "")
	if strings.Contains(stripped, "&") {
		t.Fatal("an HTML entity was cut in half")
	}
}

func TestLogViewTailChoiceAndButtons(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Cluster = logsCluster("l", "app")
	v := render(t, env, "logs.view", logParams)
	if !strings.Contains(v.Text, "last 100 lines") {
		t.Fatalf("default tail from env: %s", v.Text)
	}
	v = render(t, env, "logs.view", ui.Params{"ns": "dev", "name": "web-1", "container": "app", "tail": "500"})
	if !strings.Contains(v.Text, "last 500 lines") {
		t.Fatalf("%s", v.Text)
	}
	v = render(t, env, "logs.view", ui.Params{"ns": "dev", "name": "web-1", "container": "app", "tail": "7"})
	if !strings.Contains(v.Text, "last 100 lines") {
		t.Fatalf("invalid tail falls back to the default: %s", v.Text)
	}
	if !hasScreen(v, "logs.file") || !hasScreen(v, "logs.live") {
		t.Fatalf("%v", buttons(v))
	}
}

func TestLogsFileRechecksPermissionAndSendsDocument(t *testing.T) {
	env, az, _, _ := newEnv()
	cl := logsCluster("full log body", "app")
	env.Cluster = cl
	v := render(t, env, "logs.file", logParams)
	if v.Document == nil || v.Document.Name != "web-1-app.log.txt" || string(v.Document.Data) != "full log body" {
		t.Fatalf("%+v", v.Document)
	}
	if len(az.checks) == 0 || az.checks[0].Subresource != "log" {
		t.Fatal("must run a fresh access review before reading the full log")
	}

	// permission revoked after the button was shown: the fresh check must win
	az.checkDeny["get pods/log in dev"] = true
	cl.logsFullCalls = 0
	v = render(t, env, "logs.file", logParams)
	if v.Document != nil || cl.logsFullCalls != 0 {
		t.Fatalf("revoked permission must block the read (calls=%d)", cl.logsFullCalls)
	}
}

func TestLogsLiveStartStopAndBusy(t *testing.T) {
	env, az, _, _ := newEnv()
	env.Cluster = logsCluster("x", "app")
	fl := &fakeLogs{}
	env.Logs = fl
	v := render(t, env, "logs.live", logParams)
	if len(fl.started) != 1 || fl.started[0] != [3]string{"dev", "web-1", "app"} || !hasScreen(v, "logs.stop") {
		t.Fatalf("%+v %v", fl.started, buttons(v))
	}
	render(t, env, "logs.stop", logParams)
	if fl.stopped != 1 {
		t.Fatal("stop not forwarded")
	}

	fl.err = ui.ErrLiveBusy
	v = render(t, env, "logs.live", logParams)
	if !strings.Contains(v.Text, "Too many live streams") {
		t.Fatalf("%s", v.Text)
	}
	fl.err = errors.New("boom")
	if _, err := newRouter().Render(context.Background(), env, ui.Target{Screen: "logs.live", Params: logParams}); err == nil {
		t.Fatal("other errors must propagate")
	}

	fl.err = nil
	fl.started = nil
	az.checkDeny["get pods/log in dev"] = true
	render(t, env, "logs.live", logParams)
	if len(fl.started) != 0 {
		t.Fatal("live must not start when the fresh check denies")
	}
}
