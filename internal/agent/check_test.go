package agent

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestSplitCheckArgsAndEnv(t *testing.T) {
	args, err := splitCheckArgs(`go test -run "TestA|Test B" './pkg/foo'`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"go", "test", "-run", "TestA|Test B", "./pkg/foo"}
	if !slices.Equal(args, want) {
		t.Fatalf("got %q, want %q", args, want)
	}
	if _, err := splitCheckArgs(`go test -run "unclosed`); err == nil {
		t.Fatal("expected error for unclosed quote")
	}

	t.Setenv("CGO_ENABLED", "1")
	cmd, err := newCheckCommand(context.Background(), t.TempDir(), `go test -race ./...`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, kv := range cmd.Env {
		if strings.HasPrefix(kv, "CGO_ENABLED=") && kv != "CGO_ENABLED=1" {
			t.Fatalf("check command overwrote caller CGO_ENABLED: %s", kv)
		}
	}
}
