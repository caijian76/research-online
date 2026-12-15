package api

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateFailureMessage(t *testing.T) {
	long := strings.Repeat("镜像构建失败abc", 400)
	got := truncateFailureMessage(long, 2000)
	if !utf8.ValidString(got) {
		t.Fatal("truncated message is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(got); n != 2000 {
		t.Fatalf("expected 2000 runes, got %d", n)
	}
	if !strings.HasSuffix(long, got) {
		t.Fatal("expected the tail of the original message")
	}

	if got := truncateFailureMessage("  构建失败  ", 2000); got != "构建失败" {
		t.Fatalf("unexpected trimmed message %q", got)
	}

	invalid := string([]byte{0xff, 'a'})
	got = truncateFailureMessage(invalid, 2000)
	if !utf8.ValidString(got) {
		t.Fatal("invalid UTF-8 was not sanitized")
	}
}
