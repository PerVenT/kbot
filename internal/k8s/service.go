package k8s

import (
	"fmt"
	"time"
)

type Kind string

const (
	Deployments  Kind = "deployments"
	StatefulSets Kind = "statefulsets"
	DaemonSets   Kind = "daemonsets"
)

func (k Kind) Valid() bool { return k == Deployments || k == StatefulSets || k == DaemonSets }

func (k Kind) check() error {
	if !k.Valid() {
		return fmt.Errorf("unsupported workload kind %q", string(k))
	}
	return nil
}

type Service struct {
	clients    Clients
	streams    Clients // optional, no overall timeout (see NewStreamClients)
	authz      *Authorizer
	fallbackNS []string
	now        func() time.Time
}

// WithStreamClients sets the clients used for followed logs.
func (s *Service) WithStreamClients(c Clients) *Service {
	s.streams = c
	return s
}

func NewService(c Clients, a *Authorizer, fallbackNS []string) *Service {
	return &Service{clients: c, authz: a, fallbackNS: fallbackNS, now: time.Now}
}

type NodeInfo struct {
	Name    string
	Ready   bool
	Roles   []string
	Version string
	Created time.Time
}

type WorkloadInfo struct {
	Kind     Kind
	Name     string
	Ready    int32
	Desired  int32
	Selector string
	Created  time.Time
}

type PodInfo struct {
	Name     string
	Phase    string
	Ready    string
	Node     string
	Restarts int32
	Created  time.Time
}

type PodDetail struct {
	Name, Namespace, Phase, Node, IP, Ready string
	Restarts                                int32
	Containers                              []string
	Created                                 time.Time
}

type EventInfo struct {
	Type, Reason, Message string
	Last                  time.Time
	Count                 int32
}
