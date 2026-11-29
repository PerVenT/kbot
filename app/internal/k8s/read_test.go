package k8s

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	authv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func i32(v int32) *int32 { return &v }

func newSvc(objs ...runtime.Object) (*Service, *fake.Clientset) {
	cs := fake.NewSimpleClientset(objs...)
	c := func(string) (kubernetes.Interface, error) { return cs, nil }
	return NewService(c, NewAuthorizer(c), nil), cs
}

func TestNodes(t *testing.T) {
	n := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "cp", Labels: map[string]string{"node-role.kubernetes.io/control-plane": ""}},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
			NodeInfo:   corev1.NodeSystemInfo{KubeletVersion: "v1.31.0", OSImage: "Debian", KernelVersion: "6.1"},
		},
	}
	w := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "a-worker"}}
	s, _ := newSvc(n, w)
	got, err := s.Nodes(context.Background(), "t")
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0].Name != "a-worker" || got[0].Ready {
		t.Fatalf("sorted by name, not-ready worker first: %+v", got)
	}
	if got[1].Name != "cp" || !got[1].Ready || got[1].Roles[0] != "control-plane" || got[1].Version != "v1.31.0" {
		t.Fatalf("%+v", got[1])
	}
	text, err := s.Node(context.Background(), "t", "cp")
	if err != nil || !strings.Contains(text, "v1.31.0") || !strings.Contains(text, "Debian") {
		t.Fatalf("%q %v", text, err)
	}
}

func TestNamespacesListsAll(t *testing.T) {
	s, _ := newSvc(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "b"}}, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "a"}})
	got, err := s.Namespaces(context.Background(), 1, "t")
	if err != nil || len(got) != 2 || got[0] != "a" {
		t.Fatalf("%v %v", got, err)
	}
}

// Review Focus 4: a user without `list namespaces` sees only the fallback
// namespaces where `list pods` is allowed; with none, an empty list, not an error.
func TestNamespacesFallbackWhenForbidden(t *testing.T) {
	cs := fake.NewSimpleClientset()
	cs.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, "", nil)
	})
	var calls atomic.Int32
	cs.PrependReactor("create", "selfsubjectaccessreviews", func(a k8stesting.Action) (bool, runtime.Object, error) {
		calls.Add(1)
		ssar := a.(k8stesting.CreateAction).GetObject().(*authv1.SelfSubjectAccessReview)
		ssar.Status.Allowed = ssar.Spec.ResourceAttributes.Namespace == "dev"
		return true, ssar, nil
	})
	c := func(string) (kubernetes.Interface, error) { return cs, nil }
	s := NewService(c, NewAuthorizer(c), []string{"dev", "prod"})
	got, err := s.Namespaces(context.Background(), 1, "t")
	if err != nil || len(got) != 1 || got[0] != "dev" {
		t.Fatalf("want [dev], got %v %v", got, err)
	}

	empty := NewService(c, NewAuthorizer(c), nil)
	got, err = empty.Namespaces(context.Background(), 2, "t")
	if err != nil || len(got) != 0 {
		t.Fatalf("no fallback must give an empty list, got %v %v", got, err)
	}
}

func TestWorkloadsAndSelector(t *testing.T) {
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "dev"},
		Spec:       appsv1.DeploymentSpec{Replicas: i32(3), Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}},
		Status:     appsv1.DeploymentStatus{ReadyReplicas: 2},
	}
	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "dev"},
		Spec:       appsv1.DaemonSetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "agent"}}},
		Status:     appsv1.DaemonSetStatus{DesiredNumberScheduled: 4, NumberReady: 4},
	}
	s, _ := newSvc(dep, ds)
	ws, err := s.Workloads(context.Background(), "t", Deployments, "dev")
	if err != nil || len(ws) != 1 || ws[0].Ready != 2 || ws[0].Desired != 3 {
		t.Fatalf("%v %+v", err, ws)
	}
	w, err := s.Workload(context.Background(), "t", Deployments, "dev", "web")
	if err != nil || w.Selector != "app=web" {
		t.Fatalf("%v %+v", err, w)
	}
	dw, err := s.Workload(context.Background(), "t", DaemonSets, "dev", "agent")
	if err != nil || dw.Desired != 4 || dw.Ready != 4 {
		t.Fatalf("%v %+v", err, dw)
	}
	if _, err := s.Workloads(context.Background(), "t", Kind("jobs"), "dev"); err == nil {
		t.Fatal("unknown kind must be rejected")
	}
}

func pod(name, ns string, labels map[string]string, restarts int32, waiting string) *corev1.Pod {
	st := corev1.ContainerStatus{Name: "app", Ready: waiting == "", RestartCount: restarts}
	if waiting != "" {
		st.State.Waiting = &corev1.ContainerStateWaiting{Reason: waiting}
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: labels, CreationTimestamp: metav1.NewTime(time.Unix(1000, 0))},
		Spec: corev1.PodSpec{
			NodeName:       "cp",
			InitContainers: []corev1.Container{{Name: "init"}},
			Containers:     []corev1.Container{{Name: "app", Image: "img:1"}, {Name: "side", Image: "img:2"}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, PodIP: "10.0.0.5", ContainerStatuses: []corev1.ContainerStatus{st}},
	}
}

func TestPodsFilterByWorkloadSelectorAndShowWaitingReason(t *testing.T) {
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "dev"},
		Spec:       appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}},
	}
	s, _ := newSvc(dep,
		pod("web-1", "dev", map[string]string{"app": "web"}, 3, "CrashLoopBackOff"),
		pod("db-1", "dev", map[string]string{"app": "db"}, 0, ""),
		pod("web-2", "other", map[string]string{"app": "web"}, 0, ""))
	all, err := s.Pods(context.Background(), "t", "dev", "", "")
	if err != nil || len(all) != 2 {
		t.Fatalf("%v %+v", err, all)
	}
	mine, err := s.Pods(context.Background(), "t", "dev", Deployments, "web")
	if err != nil || len(mine) != 1 || mine[0].Name != "web-1" {
		t.Fatalf("%v %+v", err, mine)
	}
	if mine[0].Phase != "CrashLoopBackOff" || mine[0].Restarts != 3 || mine[0].Ready != "0/2" {
		t.Fatalf("waiting reason must replace phase: %+v", mine[0])
	}
}

func TestPodDetailAndDescribe(t *testing.T) {
	s, _ := newSvc(pod("web-1", "dev", nil, 1, ""))
	d, err := s.Pod(context.Background(), "t", "dev", "web-1")
	if err != nil || d.Node != "cp" || d.IP != "10.0.0.5" {
		t.Fatalf("%v %+v", err, d)
	}
	want := []string{"init", "app", "side"}
	if len(d.Containers) != 3 || d.Containers[0] != want[0] || d.Containers[1] != want[1] || d.Containers[2] != want[2] {
		t.Fatalf("containers (init first): %v", d.Containers)
	}
	text, err := s.Describe(context.Background(), "t", "dev", "web-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"web-1", "dev", "cp", "10.0.0.5", "img:1", "Running"} {
		if !strings.Contains(text, sub) {
			t.Errorf("describe lacks %q:\n%s", sub, text)
		}
	}
}

func TestEventsFilteredSortedAndCapped(t *testing.T) {
	var objs []runtime.Object
	for i := 0; i < 12; i++ {
		objs = append(objs, &corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "e" + string(rune('a'+i)), Namespace: "dev"},
			InvolvedObject: corev1.ObjectReference{Name: "web-1", Kind: "Pod"},
			Type:           "Normal", Reason: "R", Message: "m",
			LastTimestamp: metav1.NewTime(time.Unix(int64(1000+i), 0)),
		})
	}
	objs = append(objs, &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "other", Namespace: "dev"},
		InvolvedObject: corev1.ObjectReference{Name: "db-1"}, Reason: "X",
	})
	s, _ := newSvc(objs...)
	ev, err := s.Events(context.Background(), "t", "dev", "web-1")
	if err != nil || len(ev) != 10 {
		t.Fatalf("%v len=%d", err, len(ev))
	}
	if !ev[0].Last.After(ev[9].Last) {
		t.Fatal("newest event first")
	}
	for _, e := range ev {
		if e.Reason == "X" {
			t.Fatal("event of another object leaked")
		}
	}
}
