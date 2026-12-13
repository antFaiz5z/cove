package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The fake print process stays open until the parent closes stdin after result.
func TestClaudePrintWire(t *testing.T) {
	if os.Getenv("COVE_TEST_CLAUDE_PRINT") != "1" {
		return
	}
	var frame struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Source struct {
					Type      string `json:"type"`
					MediaType string `json:"media_type"`
					Data      []byte `json:"data"`
				} `json:"source"`
			} `json:"content"`
		} `json:"message"`
	}
	input := json.NewDecoder(os.Stdin)
	imageExpected := os.Getenv("COVE_TEST_CLAUDE_IMAGE") == "1"
	contentCount := 1
	if imageExpected {
		contentCount = 2
	}
	if input.Decode(&frame) != nil || frame.Type != "user" || len(frame.Message.Content) != contentCount ||
		frame.Message.Content[0].Type != "text" || frame.Message.Content[0].Text != "Synthetic prompt" {
		os.Exit(91)
	}
	if imageExpected {
		image := frame.Message.Content[1]
		if image.Type != "image" || image.Source.Type != "base64" || image.Source.MediaType != "image/png" ||
			string(image.Source.Data) != "\x89PNG\r\n\x1a\nsynthetic" {
			os.Exit(94)
		}
	}
	if os.Getenv("COVE_TEST_COORDINATOR") == "1" {
		for _, tool := range []string{"ExitPlanMode", "Write", "Bash", "Agent", "mcp__sample__update"} {
			_, _ = os.Stdout.WriteString(`{"type":"control_request","request_id":"` + tool + `","request":{"subtype":"can_use_tool","tool_name":"` + tool + `","input":{}}}` + "\n")
			var reply struct {
				Response struct {
					ID       string `json:"request_id"`
					Response struct{ Behavior string }
				}
			}
			if input.Decode(&reply) != nil || reply.Response.ID != tool || reply.Response.Response.Behavior != "deny" {
				os.Exit(95)
			}
		}
	}
	_, _ = os.Stdout.WriteString("{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"Synthetic reply\"}\n")
	var extra json.RawMessage
	if input.Decode(&extra) == nil {
		os.Exit(92)
	}
	os.Exit(0)
}

func TestClaudePrintClosesInputAfterResult(t *testing.T) {
	t.Run("text", func(t *testing.T) { testClaudePrint(t, false) })
	t.Run("image", func(t *testing.T) { testClaudePrint(t, true) })
}

func TestClaudeCoordinator(t *testing.T) {
	t.Setenv("COVE_TEST_COORDINATOR", "1")
	testClaudePrint(t, false)
}

func TestClaudeCoordinatorTools(t *testing.T) {
	req := RunRequest{Provider: ProviderClaude, SessionID: "sample-session", Mode: ModeClaudePlan}
	req.Coordinator = true
	spec, err := BuildInteractiveCommand(req, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{buildClaudeStreamArgs(req), buildClaudeArgs(req), spec.Command} {
		i := slices.Index(args, "--tools")
		if i < 0 || i+1 >= len(args) || args[i+1] != "Read,Glob,Grep" || !slices.Contains(args, "--strict-mcp-config") || !slices.Contains(args, "dontAsk") {
			t.Errorf("unsafe coordinator tools: %q", args)
		}
	}
	ordinary := buildClaudeStreamArgs(RunRequest{Provider: ProviderClaude, Mode: ModeClaudePlan})
	if !slices.Contains(ordinary, "plan") || slices.Contains(ordinary, "--tools") {
		t.Fatalf("ordinary plan changed: %q", ordinary)
	}
}

func testClaudePrint(t *testing.T, includeImage bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	t.Setenv("COVE_TEST_CLAUDE_PRINT", "1")
	events := make(chan Event, 16)
	req := RunRequest{
		Provider: ProviderClaude, Prompt: "Synthetic prompt", WorktreePath: t.TempDir(),
	}
	req.Coordinator = os.Getenv("COVE_TEST_COORDINATOR") == "1"
	if includeImage {
		t.Setenv("COVE_TEST_CLAUDE_IMAGE", "1")
		path := filepath.Join(req.WorktreePath, "synthetic.png")
		if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\nsynthetic"), 0o600); err != nil {
			t.Fatal(err)
		}
		req.Images = []string{path}
	}
	handle, err := startClaudeStreamWithArgs(ctx, os.Args[0], []string{"-test.run=^TestClaudePrintWire$"}, req, func(ev Event) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Cancel()
	select {
	case <-handle.Done():
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(events)
	var text string
	for ev := range events {
		switch ev.Kind {
		case EventApproval:
			t.Fatal("coordinator leaked a forbidden tool into user approvals")
		case EventError:
			t.Fatal(ev.Err)
		case EventText:
			text += ev.Text
		}
	}
	if text != "Synthetic reply" {
		t.Fatalf("reply = %q", text)
	}
}
