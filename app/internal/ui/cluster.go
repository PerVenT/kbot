package ui

import (
	"context"

	"kbot/internal/k8s"
)

// Cluster is what screens need from Kubernetes; *k8s.Service implements it.
// Screens stay testable with a fake.
type Cluster interface {
	Nodes(ctx context.Context, token string) ([]k8s.NodeInfo, error)
	Node(ctx context.Context, token, name string) (string, error)
	Namespaces(ctx context.Context, tg int64, token string) ([]string, error)
	Workloads(ctx context.Context, token string, kind k8s.Kind, ns string) ([]k8s.WorkloadInfo, error)
	Workload(ctx context.Context, token string, kind k8s.Kind, ns, name string) (k8s.WorkloadInfo, error)
	Pods(ctx context.Context, token, ns string, kind k8s.Kind, workload string) ([]k8s.PodInfo, error)
	Pod(ctx context.Context, token, ns, name string) (k8s.PodDetail, error)
	Describe(ctx context.Context, token, ns, name string) (string, error)
	Events(ctx context.Context, token, ns, name string) ([]k8s.EventInfo, error)
	Logs(ctx context.Context, token, ns, pod, container string, tail int64) (string, error)
	LogsFull(ctx context.Context, token, ns, pod, container string, maxBytes int64) (string, error)
	Restart(ctx context.Context, token string, kind k8s.Kind, ns, name string) error
	Scale(ctx context.Context, token string, kind k8s.Kind, ns, name string, replicas int32) error
	DeletePod(ctx context.Context, token, ns, name string) error
}
