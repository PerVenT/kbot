package k8s

import (
	"context"
	"strings"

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

// fullLogTailLines bounds what is fetched for the .txt file. LimitBytes alone
// would return the OLDEST bytes (from container start), but the file should
// hold the newest lines, so ask for the tail and cut locally.
const fullLogTailLines = 20000

// LogsFull returns the newest part of the container's log, at most maxBytes,
// starting on a line boundary, for the .txt file.
func (s *Service) LogsFull(ctx context.Context, token, ns, pod, container string, maxBytes int64) (string, error) {
	cs, err := s.cs(token)
	if err != nil {
		return "", err
	}
	tail := int64(fullLogTailLines)
	raw, err := cs.CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
		Container: container, TailLines: &tail,
	}).DoRaw(ctx)
	if err != nil {
		return "", err
	}
	return tailBytes(string(raw), maxBytes), nil
}

// tailBytes keeps the last max bytes of s, dropping a partial first line.
func tailBytes(s string, max int64) string {
	if int64(len(s)) <= max {
		return s
	}
	cut := s[int64(len(s))-max:]
	if i := strings.IndexByte(cut, '\n'); i >= 0 && i+1 < len(cut) {
		return cut[i+1:]
	}
	return cut
}
