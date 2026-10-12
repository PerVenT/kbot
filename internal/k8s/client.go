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

func NewClients(apiURL, caFile string) (Clients, error) {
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
			Timeout:         30 * time.Second,
		})
	}, nil
}
