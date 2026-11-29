package k8s

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestLogsAndLogsFull(t *testing.T) {
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "dev"}}
	s, _ := newSvc(p)
	got, err := s.Logs(context.Background(), "t", "dev", "web-1", "app", 100)
	if err != nil || got != "fake logs" {
		t.Fatalf("%q %v", got, err)
	}
	got, err = s.LogsFull(context.Background(), "t", "dev", "web-1", "app", 1<<20)
	if err != nil || got != "fake logs" {
		t.Fatalf("%q %v", got, err)
	}
}
