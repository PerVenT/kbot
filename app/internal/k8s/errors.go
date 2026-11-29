package k8s

import (
	"errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func IsForbidden(err error) bool    { return apierrors.IsForbidden(err) }
func IsUnauthorized(err error) bool { return apierrors.IsUnauthorized(err) }

// StatusMessage is the human text the apiserver put in Status.message,
// or err.Error() for non-API errors.
func StatusMessage(err error) string {
	var s apierrors.APIStatus
	if errors.As(err, &s) {
		if m := s.Status().Message; m != "" {
			return m
		}
	}
	return err.Error()
}
