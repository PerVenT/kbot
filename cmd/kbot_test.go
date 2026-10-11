package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadEnvOrFile(t *testing.T) {
	t.Run("env takes precedence", func(t *testing.T) {
		t.Setenv("KBOT_TEST_SECRET", "from-env")
		t.Setenv("KBOT_TEST_SECRET_FILE", "")
		if got := readEnvOrFile("KBOT_TEST_SECRET"); got != "from-env" {
			t.Fatalf("got %q, want %q", got, "from-env")
		}
	})

	t.Run("falls back to file", func(t *testing.T) {
		t.Setenv("KBOT_TEST_SECRET", "")
		p := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(p, []byte("from-file\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("KBOT_TEST_SECRET_FILE", p)
		if got := readEnvOrFile("KBOT_TEST_SECRET"); got != "from-file" {
			t.Fatalf("got %q, want %q", got, "from-file")
		}
	})

	t.Run("empty when neither set", func(t *testing.T) {
		t.Setenv("KBOT_TEST_SECRET", "")
		t.Setenv("KBOT_TEST_SECRET_FILE", "")
		if got := readEnvOrFile("KBOT_TEST_SECRET"); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("empty when file missing", func(t *testing.T) {
		t.Setenv("KBOT_TEST_SECRET", "")
		t.Setenv("KBOT_TEST_SECRET_FILE", filepath.Join(t.TempDir(), "nope"))
		if got := readEnvOrFile("KBOT_TEST_SECRET"); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
}
