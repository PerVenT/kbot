package k8s

import (
	"context"
	"fmt"
	"sync"
	"time"

	authv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type Action struct {
	Verb, Group, Resource, Subresource, Namespace, Name string
}

func (a Action) String() string {
	res := a.Resource
	if a.Subresource != "" {
		res += "/" + a.Subresource
	}
	s := a.Verb + " " + res
	if a.Namespace != "" {
		s += " in " + a.Namespace
	}
	return s
}

type cacheKey struct {
	tg  int64
	act Action
}

type cacheVal struct {
	allowed bool
	reason  string
	until   time.Time
}

type Authorizer struct {
	clients Clients
	ttl     time.Duration
	now     func() time.Time

	mu    sync.Mutex
	cache map[cacheKey]cacheVal
}

func NewAuthorizer(c Clients) *Authorizer {
	return &Authorizer{clients: c, ttl: 30 * time.Second, now: time.Now, cache: map[cacheKey]cacheVal{}}
}

// Check asks the apiserver right now (SelfSubjectAccessReview). Use it before
// executing a write: never from the cache.
func (a *Authorizer) Check(ctx context.Context, token string, act Action) (bool, string, error) {
	cs, err := a.clients(token)
	if err != nil {
		return false, "", err
	}
	res, err := cs.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, &authv1.SelfSubjectAccessReview{
		Spec: authv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authv1.ResourceAttributes{
			Namespace: act.Namespace, Verb: act.Verb, Group: act.Group,
			Resource: act.Resource, Subresource: act.Subresource, Name: act.Name,
		}},
	}, metav1.CreateOptions{})
	if err != nil {
		return false, "", fmt.Errorf("access review (%s): %w", act, err)
	}
	return res.Status.Allowed, res.Status.Reason, nil
}

// Can is Check with a short per-(user, action) cache, for deciding which
// buttons to show.
func (a *Authorizer) Can(ctx context.Context, tg int64, token string, act Action) (bool, string, error) {
	key := cacheKey{tg, act}
	now := a.now()
	a.mu.Lock()
	if v, ok := a.cache[key]; ok && now.Before(v.until) {
		a.mu.Unlock()
		return v.allowed, v.reason, nil
	}
	a.mu.Unlock()

	allowed, reason, err := a.Check(ctx, token, act)
	if err != nil {
		return false, "", err
	}
	a.mu.Lock()
	if len(a.cache) > 4096 { // drop expired entries so the map cannot grow forever
		for k, v := range a.cache {
			if !now.Before(v.until) {
				delete(a.cache, k)
			}
		}
	}
	a.cache[key] = cacheVal{allowed, reason, now.Add(a.ttl)}
	a.mu.Unlock()
	return allowed, reason, nil
}
