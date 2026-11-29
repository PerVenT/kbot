package k8s

import (
	"fmt"
	"os"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// Clients builds a clientset that acts as one user: every call carries that
// user's ID token, so the apiserver (RBAC) is the real authority.
type Clients func(token string) (kubernetes.Interface, error)

// requestTimeout bounds ordinary API calls. Followed logs use NewStreamClients:
// http.Client.Timeout also covers reading the body, so it would cut a stream.
var requestTimeout = 30 * time.Second

func NewClients(apiURL, caFile string) (Clients, error) {
	return newClients(apiURL, caFile, requestTimeout)
}

// NewStreamClients is NewClients without an overall timeout, for long-lived
// streams; the caller ends them through the context or by closing the body.
func NewStreamClients(apiURL, caFile string) (Clients, error) {
	return newClients(apiURL, caFile, 0)
}

func newClients(apiURL, caFile string, timeout time.Duration) (Clients, error) {
	ca, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("k8s CA: %w", err)
	}
	return func(token string) (kubernetes.Interface, error) {
		return kubernetes.NewForConfig(&rest.Config{
			Host:            apiURL,
			BearerToken:     token,
			TLSClientConfig: rest.TLSClientConfig{CAData: ca},
			QPS:             20,
			Burst:           40,
			Timeout:         timeout,
		})
	}, nil
}
