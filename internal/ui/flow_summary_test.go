package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestFlowUsageSnapshots(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	th := &Thread{ID: "sample-lead", Provider: ProviderCodex, SessionID: "session-a", Messages: []*Message{
		{ID: "plan", Usage: &MessageUsage{TotalTokens: 90, CachedTokens: 50, ContextUsed: 40}},
		{ID: "split", Usage: &MessageUsage{TotalTokens: 120, InputTokens: 100, OutputTokens: 20, CachedTokens: 70, ContextUsed: 30}},
	}}
	worker := &Thread{ID: "sample-worker", Provider: ProviderAntigravity, Messages: []*Message{
		{ID: "work", Usage: &MessageUsage{TotalTokens: 50, CachedTokens: 20, CostUSD: .03}},
		{ID: "fix", Usage: &MessageUsage{TotalTokens: 30, CachedTokens: 10, CostUSD: .01}},
	}}
	a.Threads = append(a.Threads, th, worker)
	f := &config.Flow{TokenBudget: 210, PastThreads: []string{th.ID, worker.ID}}
	f.Steps[flowPlan].ThreadID = th.ID
	got := flowUsage(a, f)
	if got.TotalTokens != 200 || got.CachedTokens != 100 || got.InputTokens != 100 || got.OutputTokens != 20 || got.CostUSD != .04 || a.budgetReached(f) {
		t.Fatalf("mixed session and turn usage %+v", got)
	}
	for _, n := range []int{15, 25} {
		m := &Message{ID: "resume"}
		th.Messages = append(th.Messages, m)
		th.SessionID = "session-b"
		a.applyAgentEvent(th, m, agent.Event{Kind: agent.EventUsage, Usage: &agent.UsageStats{SessionTotal: true, TotalTokens: n}}, nil, false)
	}
	th.Messages = append(th.Messages, &Message{ID: "exec", Usage: &MessageUsage{TotalTokens: 5}})
	th.SessionID = "session-a"
	if got := flowUsage(a, f); got.TotalTokens != 230 || !a.budgetReached(f) {
		t.Fatalf("lost resumed session or per-turn fallback %+v", got)
	}
}

func TestFlowBriefAssignment(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := &config.Flow{}
	tasks, err := a.parseTasks(f, `{"tasks":[{"id":"ui","role":"front","title":"Search box","details":"Handle empty input and add keyboard tests."}]}`)
	if err != nil {
		t.Fatal(err)
	}
	f.Tasks = tasks
	if !strings.Contains(a.flowPrompt(f, firstTask), "Handle empty input") || !strings.Contains(taskSummary(f), "keyboard tests") {
		t.Fatal("lost acceptance criteria")
	}
}

func TestFlowSummaryActivity(t *testing.T) {
	for _, locale := range []string{"en", "zh-Hans"} {
		t.Run(locale, func(t *testing.T) {
			a, tt := newHeadlessApp(locale == "zh-Hans", locale)
			defer a.Close()
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Sample search", [4]config.AgentRole{role, role, role, role})
			f.State, f.Phase = "build", "build"
			msg := &Message{ID: "progress", PlanSteps: []PlanStep{{Title: "Inspect fixture", Status: "in_progress"}}, Usage: &MessageUsage{TotalTokens: 240, CachedTokens: 120, CostUSD: .02}}
			th := &Thread{ID: "sample-ui", Provider: ProviderCodex, Status: StatusRunning, Messages: []*Message{msg}, Elapsed: "0m 12s"}
			a.Threads = append(a.Threads, th)
			f.Tasks = []config.FlowTask{{ID: "ui", Role: role, Title: "Search box — Handle empty input and add keyboard tests.", Step: config.FlowStep{ThreadID: th.ID, Running: true}}, {ID: "api", Role: config.AgentRole{Provider: "antigravity"}, Title: "Implement Match(text, q string) bool to locate a sample record, ignoring case and whitespace."}}
			a.showFlow(f)
			tt.Frame()
			tt.Frame()
			if !tt.HasExactText("ui · Search box") || !tt.HasText("Inspect fixture") || !tt.HasText("120") {
				t.Error("missing short title, current work or cached usage", tt.Texts())
			}
			msg.PlanSteps[0].Title = "Run fixture tests"
			msg.Usage = &MessageUsage{TotalTokens: 360, CachedTokens: 180, CostUSD: .03}
			a.markChat()
			tt.Frame()
			if !tt.HasText("Run fixture tests") || !tt.HasText("180") || tt.HasText("Inspect fixture") {
				t.Error("activity did not refresh", tt.Texts())
			}
			msg.Tools = &ToolCallGroup{Items: []*ToolCallItem{{Kind: "command", Running: true, Target: "go test ./...", Label: "go test ./..."}}}
			th.Elapsed = "0m 19s"
			a.markChat()
			tt.Frame()
			if !tt.HasText("go test") || !tt.HasText("0m 19s") || tt.HasText("Run fixture tests") {
				t.Error("active command should take priority", tt.Texts())
			}
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "summary-"+locale+".png"), tt.Image())
			}
		})
	}
}
