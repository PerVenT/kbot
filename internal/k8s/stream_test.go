package k8s

import (
	"context"
	"io"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestStreamLogsReturnsReadableStream(t *testing.T) {
	s, _ := newSvc(&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "dev"}})
	rc, err := s.StreamLogs(context.Background(), "t", "dev", "web-1", "app")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	if string(b) != "fake logs" {
		t.Fatalf("%q", b)
	}
}
