package screens

import (
	"context"

	"kbot/internal/k8s"
)

// fakeCluster is configured per test through its exported-style fields.
type fakeCluster struct {
	nodes         []k8s.NodeInfo
	nodeText      string
	namespaces    []string
	workloads     []k8s.WorkloadInfo
	workload      k8s.WorkloadInfo
	pods          []k8s.PodInfo
	pod           k8s.PodDetail
	describe      string
	events        []k8s.EventInfo
	logs          string
	logsFull      string
	logsFullCalls int
	err           error

	restarted []string
	scaled    []string
	deleted   []string
}

func (f *fakeCluster) Nodes(context.Context, string) ([]k8s.NodeInfo, error) { return f.nodes, f.err }
func (f *fakeCluster) Node(context.Context, string, string) (string, error)  { return f.nodeText, f.err }
func (f *fakeCluster) Namespaces(context.Context, int64, string) ([]string, error) {
	return f.namespaces, f.err
}
func (f *fakeCluster) Workloads(context.Context, string, k8s.Kind, string) ([]k8s.WorkloadInfo, error) {
	return f.workloads, f.err
}
func (f *fakeCluster) Workload(context.Context, string, k8s.Kind, string, string) (k8s.WorkloadInfo, error) {
	return f.workload, f.err
}
func (f *fakeCluster) Pods(context.Context, string, string, k8s.Kind, string) ([]k8s.PodInfo, error) {
	return f.pods, f.err
}
func (f *fakeCluster) Pod(context.Context, string, string, string) (k8s.PodDetail, error) {
	return f.pod, f.err
}
func (f *fakeCluster) Describe(context.Context, string, string, string) (string, error) {
	return f.describe, f.err
}
func (f *fakeCluster) Events(context.Context, string, string, string) ([]k8s.EventInfo, error) {
	return f.events, f.err
}
func (f *fakeCluster) Logs(context.Context, string, string, string, string, int64) (string, error) {
	return f.logs, f.err
}
func (f *fakeCluster) LogsFull(context.Context, string, string, string, string, int64) (string, error) {
	f.logsFullCalls++
	return f.logsFull, f.err
}
func (f *fakeCluster) Restart(_ context.Context, _ string, kind k8s.Kind, ns, name string) error {
	f.restarted = append(f.restarted, string(kind)+"/"+ns+"/"+name)
	return f.err
}
func (f *fakeCluster) Scale(_ context.Context, _ string, kind k8s.Kind, ns, name string, n int32) error {
	f.scaled = append(f.scaled, string(kind)+"/"+ns+"/"+name+"="+string(rune('0'+n)))
	return f.err
}
func (f *fakeCluster) DeletePod(_ context.Context, _ string, ns, name string) error {
	f.deleted = append(f.deleted, ns+"/"+name)
	return f.err
}
