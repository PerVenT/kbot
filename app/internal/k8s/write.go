package k8s

import (
	"context"
	"errors"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var (
	ErrNotScalable = errors.New("k8s: this kind cannot be scaled")
	ErrBadReplicas = errors.New("k8s: replicas must be between 0 and 100")
)

// Restart does what `kubectl rollout restart` does: stamps the pod template.
func (s *Service) Restart(ctx context.Context, token string, kind Kind, ns, name string) error {
	if err := kind.check(); err != nil {
		return err
	}
	cs, err := s.cs(token)
	if err != nil {
		return err
	}
	patch := []byte(fmt.Sprintf(
		`{"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":%q}}}}}`,
		s.now().UTC().Format(time.RFC3339)))
	switch kind {
	case Deployments:
		_, err = cs.AppsV1().Deployments(ns).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	case StatefulSets:
		_, err = cs.AppsV1().StatefulSets(ns).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	case DaemonSets:
		_, err = cs.AppsV1().DaemonSets(ns).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	}
	return err
}

// Scale patches the `scale` subresource (RBAC: patch deployments/scale).
func (s *Service) Scale(ctx context.Context, token string, kind Kind, ns, name string, replicas int32) error {
	if kind != Deployments && kind != StatefulSets {
		return ErrNotScalable
	}
	if replicas < 0 || replicas > 100 {
		return ErrBadReplicas
	}
	cs, err := s.cs(token)
	if err != nil {
		return err
	}
	patch := []byte(fmt.Sprintf(`{"spec":{"replicas":%d}}`, replicas))
	if kind == Deployments {
		_, err = cs.AppsV1().Deployments(ns).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}, "scale")
	} else {
		_, err = cs.AppsV1().StatefulSets(ns).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}, "scale")
	}
	return err
}

func (s *Service) DeletePod(ctx context.Context, token, ns, name string) error {
	cs, err := s.cs(token)
	if err != nil {
		return err
	}
	return cs.CoreV1().Pods(ns).Delete(ctx, name, metav1.DeleteOptions{})
}
