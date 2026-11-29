package k8s

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A followed log is long-lived: the per-request client timeout of NewClients
// must not cut it (http.Client.Timeout also covers reading the body).
func TestStreamClientsAreNotCutByTheRequestTimeout(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		_, _ = w.Write([]byte("one\n"))
		fl.Flush()
		time.Sleep(600 * time.Millisecond)
		_, _ = w.Write([]byte("two\n"))
		fl.Flush()
	}))
	defer srv.Close()
	ca := writeCA(t, srv)

	old := requestTimeout
	requestTimeout = 200 * time.Millisecond
	defer func() { requestTimeout = old }()

	short, err := NewClients(srv.URL, ca)
	if err != nil {
		t.Fatal(err)
	}
	long, err := NewStreamClients(srv.URL, ca)
	if err != nil {
		t.Fatal(err)
	}

	read := func(c Clients) (string, error) {
		s := NewService(c, NewAuthorizer(c), nil)
		rc, err := s.StreamLogs(context.Background(), "t", "dev", "web-1", "app")
		if err != nil {
			return "", err
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		return string(b), err
	}
	if _, err := read(short); err == nil {
		t.Fatal("control: the short-timeout client must cut a slow stream")
	}
	got, err := read(long)
	if err != nil || got != "one\ntwo\n" {
		t.Fatalf("stream client must deliver the whole stream: %q %v", got, err)
	}
}
