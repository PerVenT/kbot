package k8s

import (
	"context"
	"fmt"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

func (s *Service) cs(token string) (kubernetes.Interface, error) { return s.clients(token) }

func (s *Service) Nodes(ctx context.Context, token string) ([]NodeInfo, error) {
	cs, err := s.cs(token)
	if err != nil {
		return nil, err
	}
	list, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]NodeInfo, 0, len(list.Items))
	for _, n := range list.Items {
		out = append(out, nodeInfo(n))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func nodeInfo(n corev1.Node) NodeInfo {
	ni := NodeInfo{Name: n.Name, Version: n.Status.NodeInfo.KubeletVersion, Created: n.CreationTimestamp.Time}
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			ni.Ready = c.Status == corev1.ConditionTrue
		}
	}
	for l := range n.Labels {
		if r, ok := strings.CutPrefix(l, "node-role.kubernetes.io/"); ok && r != "" {
			ni.Roles = append(ni.Roles, r)
		}
	}
	sort.Strings(ni.Roles)
	return ni
}

// Node returns a compact plain-text summary (the UI escapes it).
func (s *Service) Node(ctx context.Context, token, name string) (string, error) {
	cs, err := s.cs(token)
	if err != nil {
		return "", err
	}
	n, err := cs.CoreV1().Nodes().Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	ni := nodeInfo(*n)
	var b strings.Builder
	fmt.Fprintf(&b, "Name: %s\nReady: %v\nRoles: %s\nKubelet: %s\nOS: %s\nKernel: %s\n",
		ni.Name, ni.Ready, strings.Join(ni.Roles, ","), ni.Version, n.Status.NodeInfo.OSImage, n.Status.NodeInfo.KernelVersion)
	fmt.Fprintf(&b, "CPU: %s\nMemory: %s\n", n.Status.Capacity.Cpu().String(), n.Status.Capacity.Memory().String())
	for _, a := range n.Status.Addresses {
		fmt.Fprintf(&b, "%s: %s\n", a.Type, a.Address)
	}
	return b.String(), nil
}

// Namespaces lists namespaces; a user without `list namespaces` gets the
// configured fallback namespaces where `list pods` is allowed (possibly none).
func (s *Service) Namespaces(ctx context.Context, tg int64, token string) ([]string, error) {
	cs, err := s.cs(token)
	if err != nil {
		return nil, err
	}
	list, err := cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err == nil {
		out := make([]string, 0, len(list.Items))
		for _, n := range list.Items {
			out = append(out, n.Name)
		}
		sort.Strings(out)
		return out, nil
	}
	if !IsForbidden(err) {
		return nil, err
	}
	out := []string{}
	for _, ns := range s.fallbackNS {
		ok, _, aerr := s.authz.Can(ctx, tg, token, Action{Verb: "list", Resource: "pods", Namespace: ns})
		if aerr != nil {
			return nil, aerr
		}
		if ok {
			out = append(out, ns)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s *Service) Workloads(ctx context.Context, token string, kind Kind, ns string) ([]WorkloadInfo, error) {
	if err := kind.check(); err != nil {
		return nil, err
	}
	cs, err := s.cs(token)
	if err != nil {
		return nil, err
	}
	var out []WorkloadInfo
	switch kind {
	case Deployments:
		l, err := cs.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		for _, d := range l.Items {
			out = append(out, deploymentInfo(d))
		}
	case StatefulSets:
		l, err := cs.AppsV1().StatefulSets(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		for _, d := range l.Items {
			out = append(out, statefulSetInfo(d))
		}
	case DaemonSets:
		l, err := cs.AppsV1().DaemonSets(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		for _, d := range l.Items {
			out = append(out, daemonSetInfo(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func selectorString(sel *metav1.LabelSelector) string {
	if sel == nil {
		return ""
	}
	s, err := metav1.LabelSelectorAsSelector(sel)
	if err != nil {
		return ""
	}
	return s.String()
}

func replicasOr(p *int32, def int32) int32 {
	if p == nil {
		return def
	}
	return *p
}

func deploymentInfo(d appsv1.Deployment) WorkloadInfo {
	return WorkloadInfo{Kind: Deployments, Name: d.Name, Ready: d.Status.ReadyReplicas,
		Desired: replicasOr(d.Spec.Replicas, 1), Selector: selectorString(d.Spec.Selector), Created: d.CreationTimestamp.Time}
}

func statefulSetInfo(d appsv1.StatefulSet) WorkloadInfo {
	return WorkloadInfo{Kind: StatefulSets, Name: d.Name, Ready: d.Status.ReadyReplicas,
		Desired: replicasOr(d.Spec.Replicas, 1), Selector: selectorString(d.Spec.Selector), Created: d.CreationTimestamp.Time}
}

func daemonSetInfo(d appsv1.DaemonSet) WorkloadInfo {
	return WorkloadInfo{Kind: DaemonSets, Name: d.Name, Ready: d.Status.NumberReady,
		Desired: d.Status.DesiredNumberScheduled, Selector: selectorString(d.Spec.Selector), Created: d.CreationTimestamp.Time}
}

func (s *Service) Workload(ctx context.Context, token string, kind Kind, ns, name string) (WorkloadInfo, error) {
	if err := kind.check(); err != nil {
		return WorkloadInfo{}, err
	}
	cs, err := s.cs(token)
	if err != nil {
		return WorkloadInfo{}, err
	}
	switch kind {
	case Deployments:
		d, err := cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadInfo{}, err
		}
		return deploymentInfo(*d), nil
	case StatefulSets:
		d, err := cs.AppsV1().StatefulSets(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadInfo{}, err
		}
		return statefulSetInfo(*d), nil
	default:
		d, err := cs.AppsV1().DaemonSets(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadInfo{}, err
		}
		return daemonSetInfo(*d), nil
	}
}

func podSummary(p corev1.Pod) PodInfo {
	ready, total := 0, len(p.Spec.Containers)
	var restarts int32
	phase := string(p.Status.Phase)
	for _, st := range p.Status.ContainerStatuses {
		if st.Ready {
			ready++
		}
		restarts += st.RestartCount
		if st.State.Waiting != nil && st.State.Waiting.Reason != "" {
			phase = st.State.Waiting.Reason
		}
	}
	return PodInfo{Name: p.Name, Phase: phase, Ready: fmt.Sprintf("%d/%d", ready, total),
		Node: p.Spec.NodeName, Restarts: restarts, Created: p.CreationTimestamp.Time}
}

func (s *Service) Pods(ctx context.Context, token, ns string, kind Kind, workload string) ([]PodInfo, error) {
	cs, err := s.cs(token)
	if err != nil {
		return nil, err
	}
	opts := metav1.ListOptions{}
	if workload != "" {
		w, err := s.Workload(ctx, token, kind, ns, workload)
		if err != nil {
			return nil, err
		}
		opts.LabelSelector = w.Selector
	}
	l, err := cs.CoreV1().Pods(ns).List(ctx, opts)
	if err != nil {
		return nil, err
	}
	out := make([]PodInfo, 0, len(l.Items))
	for _, p := range l.Items {
		out = append(out, podSummary(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *Service) Pod(ctx context.Context, token, ns, name string) (PodDetail, error) {
	cs, err := s.cs(token)
	if err != nil {
		return PodDetail{}, err
	}
	p, err := cs.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return PodDetail{}, err
	}
	sum := podSummary(*p)
	d := PodDetail{Name: p.Name, Namespace: p.Namespace, Phase: sum.Phase, Node: p.Spec.NodeName,
		IP: p.Status.PodIP, Ready: sum.Ready, Restarts: sum.Restarts, Created: p.CreationTimestamp.Time}
	for _, c := range p.Spec.InitContainers {
		d.Containers = append(d.Containers, c.Name)
	}
	for _, c := range p.Spec.Containers {
		d.Containers = append(d.Containers, c.Name)
	}
	return d, nil
}

// Describe is our own compact summary; kubectl's describe package is not pulled in.
func (s *Service) Describe(ctx context.Context, token, ns, name string) (string, error) {
	cs, err := s.cs(token)
	if err != nil {
		return "", err
	}
	p, err := cs.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	sum := podSummary(*p)
	var b strings.Builder
	fmt.Fprintf(&b, "Name: %s\nNamespace: %s\nNode: %s\nIP: %s\nPhase: %s\nReady: %s\nRestarts: %d\n",
		p.Name, p.Namespace, p.Spec.NodeName, p.Status.PodIP, p.Status.Phase, sum.Ready, sum.Restarts)
	if len(p.Labels) > 0 {
		keys := make([]string, 0, len(p.Labels))
		for k := range p.Labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("Labels:\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "  %s=%s\n", k, p.Labels[k])
		}
	}
	b.WriteString("Containers:\n")
	states := map[string]corev1.ContainerStatus{}
	for _, st := range p.Status.ContainerStatuses {
		states[st.Name] = st
	}
	for _, c := range p.Spec.Containers {
		st := states[c.Name]
		state := "unknown"
		switch {
		case st.State.Running != nil:
			state = "Running"
		case st.State.Waiting != nil:
			state = "Waiting: " + st.State.Waiting.Reason
		case st.State.Terminated != nil:
			state = fmt.Sprintf("Terminated: %s (exit %d)", st.State.Terminated.Reason, st.State.Terminated.ExitCode)
		}
		fmt.Fprintf(&b, "  %s\n    image: %s\n    state: %s\n    ready: %v restarts: %d\n", c.Name, c.Image, state, st.Ready, st.RestartCount)
	}
	if len(p.Status.Conditions) > 0 {
		b.WriteString("Conditions:\n")
		for _, c := range p.Status.Conditions {
			fmt.Fprintf(&b, "  %s: %s\n", c.Type, c.Status)
		}
	}
	return b.String(), nil
}

// Events returns up to 10 newest events of one object. The field selector
// narrows it on the server; the extra name check keeps the result correct
// against servers/fakes that ignore the selector.
func (s *Service) Events(ctx context.Context, token, ns, name string) ([]EventInfo, error) {
	cs, err := s.cs(token)
	if err != nil {
		return nil, err
	}
	l, err := cs.CoreV1().Events(ns).List(ctx, metav1.ListOptions{FieldSelector: "involvedObject.name=" + name})
	if err != nil {
		return nil, err
	}
	var out []EventInfo
	for _, e := range l.Items {
		if e.InvolvedObject.Name != name {
			continue
		}
		last := e.LastTimestamp.Time
		if last.IsZero() {
			last = e.EventTime.Time
		}
		out = append(out, EventInfo{Type: e.Type, Reason: e.Reason, Message: e.Message, Last: last, Count: e.Count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out, nil
}
