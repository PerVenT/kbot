package k8s

import (
	"strings"
	"testing"
)

func TestTailBytesKeepsTheNewestWholeLines(t *testing.T) {
	log := "old-1\nold-2\nnew-1\nnew-2\n"
	if got := tailBytes(log, 1000); got != log {
		t.Fatalf("short log is untouched, got %q", got)
	}
	got := tailBytes(log, 14) // "new-1\nnew-2\n" is 12 bytes; 14 reaches into the end of old-2
	if got != "new-1\nnew-2\n" {
		t.Fatalf("must start on a line boundary with the newest lines, got %q", got)
	}
	if got := tailBytes(strings.Repeat("x", 50), 10); len(got) > 10 || got == "" {
		t.Fatalf("a single huge line is cut to the cap, got %d bytes", len(got))
	}
}
