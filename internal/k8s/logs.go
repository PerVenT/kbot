package k8s

import (
	"context"

	corev1 "k8s.io/api/core/v1"
)

const tailLimitBytes = 1 << 20 // 1 MiB cap on a tail

// Logs returns the last `tail` lines of one container (at most 1 MiB).
func (s *Service) Logs(ctx context.Context, token, ns, pod, container string, tail int64) (string, error) {
	cs, err := s.cs(token)
	if err != nil {
		return "", err
	}
	limit := int64(tailLimitBytes)
	raw, err := cs.CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
		Container: container, TailLines: &tail, LimitBytes: &limit,
	}).DoRaw(ctx)
	return string(raw), err
}

// LogsFull returns up to maxBytes of the container's log, for the .txt file.
func (s *Service) LogsFull(ctx context.Context, token, ns, pod, container string, maxBytes int64) (string, error) {
	cs, err := s.cs(token)
	if err != nil {
		return "", err
	}
	raw, err := cs.CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
		Container: container, LimitBytes: &maxBytes,
	}).DoRaw(ctx)
	return string(raw), err
}
