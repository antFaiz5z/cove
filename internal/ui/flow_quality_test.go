package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestFlowQualityHandoff(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "fixture", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 8)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex", Prompt: "Check invariants. Return COVE_REVISE on errors."}
	f := a.newFlow(repo, "Sample change", [4]config.AgentRole{role, role, role, role})
	f.Tasks = []config.FlowTask{{ID: "alpha", Title: "Example", Role: config.AgentRole{Provider: "codex", Model: "sample"}, Integrated: true, Step: config.FlowStep{Done: true}}}
	next := func() flowTurn {
		t.Helper()
		frameUntil(t, tt, "next quality turn", func() bool { return len(runner) > 0 || f.Error != "" })
		if len(runner) == 0 {
			t.Fatal(f.State, f.Error)
		}
		return <-runner
	}
	finish := func(turn flowTurn, text string) {
		if text != "" {
			turn.emit(agent.Event{Kind: agent.EventText, Text: text})
		}
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	a.startFlow(f, "test")
	check := next()
	if check.req.FlowTools != "quality" || strings.Contains(check.req.Prompt, "COVE_REVISE") || !strings.Contains(check.req.Prompt, "Check invariants") || !strings.Contains(check.req.Prompt, "submit_result") {
		t.Errorf("conflicting test contract %q %s", check.req.FlowTools, check.req.Prompt)
	}
	head := f.Reviewed
	finish(check, "Missing sample\nCOVE_REVISE alpha")
	fix := next()
	if f.Phase != "fix" || f.Repairs != 1 || fix.req.Model != "sample" || !strings.Contains(fix.req.Prompt, "Missing sample") {
		t.Fatal("lost task assignment", f.State)
	}
	finish(fix, "Updated sample\nCOVE_TASK_DONE")
	if f.State != "checkpoint" || len(runner) != 0 {
		t.Fatal("unexpected automatic commit", f.State)
	}
	a.startFlow(f, "test")
	test := next()
	test.emit(agent.Event{Kind: agent.EventFlowTool, ToolID: "submit_result", Text: `{"verdict":"passed","summary":"Sample passed"}`})
	tt.Frame()
	if f.State != "test" {
		t.Fatal("advanced before successful exit")
	}
	finish(test, "")
	review := next()
	if review.req.FlowTools != "quality" || !strings.Contains(review.req.Prompt, "Sample passed") {
		t.Fatal("missing structured test report")
	}
	finish(review, "Missing edge case")
	correction := next()
	if correction.req.ThreadID != review.req.ThreadID || !correction.req.Coordinator || !strings.Contains(correction.req.Prompt, "Missing edge case") || strings.Contains(correction.req.Prompt, a.t("flow.instruction.review")) {
		t.Fatal("expected read-only clarification", correction.req)
	}
	finish(correction, "COVE_REVISE alpha")
	second := next()
	if !strings.Contains(second.req.Prompt, "Missing edge case") || f.Repairs != 2 || f.RepairOwner != "alpha" {
		t.Fatal("lost review report")
	}
	finish(second, "Corrected\nCOVE_TASK_DONE")
	if f.State != "checkpoint" || runSyntheticGit(t, root, "rev-parse", "HEAD") != head {
		t.Fatal("unexpected commit")
	}
	a.startFlow(f, "test")
	finish(next(), "COVE_PASS")
	review = next()
	review.emit(agent.Event{Kind: agent.EventFlowTool, ToolID: "submit_result", Text: `{"verdict":"needs_revision","summary":"One more issue","task_ids":["alpha"]}`})
	finish(review, "")
	if f.State != "revise" || f.RepairOwner != "alpha" || len(runner) > 0 || a.flowReport(f, flowReview) != "One more issue" {
		t.Fatal("repair limit not enforced", f.State, f.Error)
	}
	a.startFlow(f, "test")
	test = next()
	finish(test, "Unknown result")
	finish(next(), "Still unclear")
	if f.State != "failed" || len(runner) > 0 {
		t.Fatal("unbounded clarification", f.State)
	}
	f.Repairs = 0
	a.startFlow(f, "test")
	test = next()
	if err := os.WriteFile(filepath.Join(test.req.WorktreePath, "unsaved"), []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	finish(test, "COVE_TEST_FAILED alpha")
	frameUntil(t, tt, "dirty checkout", func() bool { return f.State != "queued" })
	if f.State == "fix" || len(runner) > 0 || f.Reviewed != head {
		t.Fatal("dirty worktree dispatched", f.State)
	}
}

func TestFlowQualityGuardrails(t *testing.T) {
	const pass = `{"verdict":"passed","summary":"All checks passed"}`
	const finding = `{"verdict":"needs_revision","summary":"Check the sample","task_ids":["front"]}`
	for _, tc := range []struct {
		name    string
		tools   []string
		reply   string
		outcome agent.TurnOutcome
		want    string
	}{
		{"tool only", []string{pass}, "", "", "accept"},
		{"interrupted", []string{pass}, "", agent.TurnInterrupted, "paused"},
		{"two results", []string{finding, pass, pass}, "", "", "failed"},
		{"mixed signals", []string{pass}, "COVE_REVISE front", "", "failed"},
		{"contradiction in summary", []string{`{"verdict":"passed","summary":"COVE_REVISE front"}`}, "", "", "failed"},
		{"blocked", []string{`{"verdict":"blocked","summary":"Unavailable"}`}, "", "", "paused"},
		{"error", []string{`{"verdict":"failed","summary":"Tool failed"}`}, "", "", "failed"},
		{"multiple owners", []string{`{"verdict":"needs_revision","summary":"Both affected","task_ids":["front","back"]}`}, "", "", "revise"},
		{"unassigned", nil, "COVE_TEST_FAILED", "", "revise"},
		{"skipped", nil, "COVE_TEST_FAILED back", "", "revise"},
		{"stale", nil, "", "", "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newHeadlessApp(false, "en")
			defer a.Close()
			f := a.newFlow(a.Repos[0], "Example", [4]config.AgentRole{})
			f.State, f.Phase, f.Reviewed = "review", "review", "sample-head"
			f.Steps[flowBack].Skipped = tc.name == "skipped"
			th := a.Threads[0]
			f.Steps[flowReview] = config.FlowStep{ThreadID: th.ID, Running: true}
			m := &Message{ID: "sample", Text: tc.reply, outcome: tc.outcome}
			th.runningMessage = m
			a.applyFlowTool(th, &Message{}, agent.Event{Kind: agent.EventFlowTool, ToolID: "submit_result", Text: pass})
			for _, raw := range tc.tools {
				a.applyFlowTool(th, m, agent.Event{Kind: agent.EventFlowTool, ToolID: "submit_result", Text: raw})
			}
			a.flowTurnEnded(th, m)
			if f.State != tc.want || f.Repairs != 0 || f.Steps[flowReview].Done != (tc.want == "accept") {
				t.Fatal(f.State, f.Error)
			}
		})
	}
}
