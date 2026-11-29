package k8s

import (
	"context"
	"io"

	corev1 "k8s.io/api/core/v1"
)

// StreamLogs follows one container's log (last 20 lines first). The caller
// owns the returned stream; ctx must outlive the Telegram request.
func (s *Service) StreamLogs(ctx context.Context, token, ns, pod, container string) (io.ReadCloser, error) {
	clients := s.clients
	if s.streams != nil {
		clients = s.streams
	}
	cs, err := clients(token)
	if err != nil {
		return nil, err
	}
	tail := int64(20)
	return cs.CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
		Container: container, Follow: true, TailLines: &tail,
	}).Stream(ctx)
}
