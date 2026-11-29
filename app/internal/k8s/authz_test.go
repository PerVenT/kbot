package k8s

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	authv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// fakeClients returns a clientset whose SSAR answers allow(attrs) and counts calls.
func fakeClients(allow func(authv1.ResourceAttributes) bool, calls *atomic.Int32) Clients {
	cs := fake.NewSimpleClientset()
	cs.PrependReactor("create", "selfsubjectaccessreviews", func(a k8stesting.Action) (bool, runtime.Object, error) {
		calls.Add(1)
		ssar := a.(k8stesting.CreateAction).GetObject().(*authv1.SelfSubjectAccessReview)
		ssar.Status.Allowed = allow(*ssar.Spec.ResourceAttributes)
		if !ssar.Status.Allowed {
			ssar.Status.Reason = "no rbac"
		}
		return true, ssar, nil
	})
	return func(string) (kubernetes.Interface, error) { return cs, nil }
}

var listPods = Action{Verb: "list", Resource: "pods", Namespace: "dev"}

func TestCheckAllowedAndDenied(t *testing.T) {
	var n atomic.Int32
	a := NewAuthorizer(fakeClients(func(r authv1.ResourceAttributes) bool { return r.Verb == "list" && r.Resource == "pods" }, &n))
	ok, _, err := a.Check(context.Background(), "tok", listPods)
	if err != nil || !ok {
		t.Fatalf("want allowed, got %v %v", ok, err)
	}
	ok, reason, err := a.Check(context.Background(), "tok", Action{Verb: "delete", Resource: "pods", Namespace: "dev"})
	if err != nil || ok || reason != "no rbac" {
		t.Fatalf("want denied with reason, got %v %q %v", ok, reason, err)
	}
}

func TestCheckPassesAttributes(t *testing.T) {
	var got authv1.ResourceAttributes
	a := NewAuthorizer(fakeClients(func(r authv1.ResourceAttributes) bool { got = r; return true }, new(atomic.Int32)))
	_, _, _ = a.Check(context.Background(), "t", Action{Verb: "patch", Group: "apps", Resource: "deployments", Subresource: "scale", Namespace: "dev", Name: "web"})
	if got.Verb != "patch" || got.Group != "apps" || got.Resource != "deployments" || got.Subresource != "scale" || got.Namespace != "dev" || got.Name != "web" {
		t.Fatalf("%+v", got)
	}
}

func TestCanCachesPerUserAndActionThenExpires(t *testing.T) {
	var n atomic.Int32
	a := NewAuthorizer(fakeClients(func(authv1.ResourceAttributes) bool { return true }, &n))
	now := time.Unix(1000, 0)
	a.now = func() time.Time { return now }
	ctx := context.Background()

	_, _, _ = a.Can(ctx, 1, "t", listPods)
	_, _, _ = a.Can(ctx, 1, "t", listPods)
	if n.Load() != 1 {
		t.Fatalf("second call must hit the cache, calls=%d", n.Load())
	}
	_, _, _ = a.Can(ctx, 2, "t", listPods) // another user: separate entry
	_, _, _ = a.Can(ctx, 1, "t", Action{Verb: "list", Resource: "pods", Namespace: "prod"})
	if n.Load() != 3 {
		t.Fatalf("user/namespace must be part of the key, calls=%d", n.Load())
	}
	now = now.Add(31 * time.Second)
	_, _, _ = a.Can(ctx, 1, "t", listPods)
	if n.Load() != 4 {
		t.Fatalf("entry must expire after 30s, calls=%d", n.Load())
	}
}

func TestCheckNeverUsesCache(t *testing.T) {
	var n atomic.Int32
	a := NewAuthorizer(fakeClients(func(authv1.ResourceAttributes) bool { return true }, &n))
	ctx := context.Background()
	_, _, _ = a.Can(ctx, 1, "t", listPods)
	_, _, _ = a.Check(ctx, "t", listPods)
	_, _, _ = a.Check(ctx, "t", listPods)
	if n.Load() != 3 {
		t.Fatalf("Check must always call the API, calls=%d", n.Load())
	}
}

func TestCheckPropagatesErrors(t *testing.T) {
	boom := errors.New("apiserver down")
	a := NewAuthorizer(func(string) (kubernetes.Interface, error) { return nil, boom })
	if _, _, err := a.Check(context.Background(), "t", listPods); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestActionString(t *testing.T) {
	got := Action{Verb: "patch", Resource: "deployments", Subresource: "scale", Namespace: "dev"}.String()
	if got != "patch deployments/scale in dev" {
		t.Fatalf("%q", got)
	}
	if got := (Action{Verb: "list", Resource: "nodes"}).String(); got != "list nodes" {
		t.Fatalf("%q", got)
	}
}
