package k8s

import (
	"context"
	"errors"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

const restartAnn = "kubectl.kubernetes.io/restartedAt"

func TestRestartPatchesAnnotationOnAllKinds(t *testing.T) {
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "dev"}}
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "dev"}}
	ds := &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "dev"}}
	s, cs := newSvc(dep, sts, ds)
	ctx := context.Background()

	for _, tc := range []struct {
		kind Kind
		name string
	}{{Deployments, "web"}, {StatefulSets, "db"}, {DaemonSets, "agent"}} {
		if err := s.Restart(ctx, "t", tc.kind, "dev", tc.name); err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
	}
	d, _ := cs.AppsV1().Deployments("dev").Get(ctx, "web", metav1.GetOptions{})
	if d.Spec.Template.Annotations[restartAnn] == "" {
		t.Fatal("deployment not annotated")
	}
	st, _ := cs.AppsV1().StatefulSets("dev").Get(ctx, "db", metav1.GetOptions{})
	if st.Spec.Template.Annotations[restartAnn] == "" {
		t.Fatal("statefulset not annotated")
	}
	dm, _ := cs.AppsV1().DaemonSets("dev").Get(ctx, "agent", metav1.GetOptions{})
	if dm.Spec.Template.Annotations[restartAnn] == "" {
		t.Fatal("daemonset not annotated")
	}
	if err := s.Restart(ctx, "t", Kind("jobs"), "dev", "x"); err == nil {
		t.Fatal("unknown kind must be rejected")
	}
}

func TestScalePatchesScaleSubresource(t *testing.T) {
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "dev"}, Spec: appsv1.DeploymentSpec{Replicas: i32(1)}}
	s, cs := newSvc(dep)
	var sub string
	var body string
	cs.PrependReactor("patch", "deployments", func(a k8stesting.Action) (bool, runtime.Object, error) {
		p := a.(k8stesting.PatchAction)
		sub, body = p.GetSubresource(), string(p.GetPatch())
		return false, nil, nil // let the tracker apply it
	})
	if err := s.Scale(context.Background(), "t", Deployments, "dev", "web", 5); err != nil {
		t.Fatal(err)
	}
	if sub != "scale" || body != `{"spec":{"replicas":5}}` {
		t.Fatalf("subresource=%q body=%q", sub, body)
	}
	got, _ := cs.AppsV1().Deployments("dev").Get(context.Background(), "web", metav1.GetOptions{})
	if *got.Spec.Replicas != 5 {
		t.Fatalf("replicas = %d", *got.Spec.Replicas)
	}
}

func TestScaleStatefulSetAndRejections(t *testing.T) {
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "dev"}, Spec: appsv1.StatefulSetSpec{Replicas: i32(1)}}
	s, _ := newSvc(sts)
	ctx := context.Background()
	if err := s.Scale(ctx, "t", StatefulSets, "dev", "db", 0); err != nil {
		t.Fatalf("scale to 0 is allowed: %v", err)
	}
	if err := s.Scale(ctx, "t", DaemonSets, "dev", "agent", 2); !errors.Is(err, ErrNotScalable) {
		t.Fatalf("daemonsets cannot scale, got %v", err)
	}
	for _, n := range []int32{-1, 101} {
		if err := s.Scale(ctx, "t", StatefulSets, "dev", "db", n); !errors.Is(err, ErrBadReplicas) {
			t.Fatalf("replicas %d: got %v", n, err)
		}
	}
}

func TestDeletePod(t *testing.T) {
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "dev"}}
	s, cs := newSvc(p)
	if err := s.DeletePod(context.Background(), "t", "dev", "web-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CoreV1().Pods("dev").Get(context.Background(), "web-1", metav1.GetOptions{}); err == nil {
		t.Fatal("pod still exists")
	}
}
