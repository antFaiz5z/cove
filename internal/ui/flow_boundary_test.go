package coveui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"cove/internal/agent"
	"cove/internal/config"

	"github.com/egoist/mygo/ui"
)

func TestWorkerCompletionMarkerPunctuationBackticksAndWindow(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reply     string
		outcome   agent.TurnOutcome
		lastErr   string
		wantState string // "integrate" (pass), "paused" (pause), "failed" (fail)
		wantDone  bool
		wantHold  string
		wantText  string
	}{
		// Pass cases: trailing punctuation, backticks, blank lines, and last-3-lines window.
		{"ascii period", "Synthetic report\nCOVE_TASK_DONE.", "", "", "integrate", true, "", "Synthetic report"},
		{"ascii bang", "Synthetic report\nCOVE_TASK_DONE!", "", "", "integrate", true, "", "Synthetic report"},
		{"cjk period", "Synthetic report\nCOVE_TASK_DONE。", "", "", "integrate", true, "", "Synthetic report"},
		{"cjk bang", "Synthetic report\nCOVE_TASK_DONE！", "", "", "integrate", true, "", "Synthetic report"},
		{"backticks and bang", "Synthetic report\n`COVE_TASK_DONE`!", "", "", "integrate", true, "", "Synthetic report"},
		{"bold backticks and cjk period", "Synthetic report\n**`COVE_TASK_DONE`**。", "", "", "integrate", true, "", "Synthetic report"},
		{"italic underscore and period", "Synthetic report\n_COVE_TASK_DONE_.", "", "", "integrate", true, "", "Synthetic report"},
		{"trailing blank lines", "Synthetic report\nCOVE_TASK_DONE\n\n\n", "", "", "integrate", true, "", "Synthetic report"},
		{"standalone 2nd from end", "Synthetic report\nCOVE_TASK_DONE\nAll done.", "", "", "integrate", true, "", "Synthetic report\nAll done."},
		{"standalone 3rd from end with backticks", "Synthetic report\n`COVE_TASK_DONE`!\nLine 1\nLine 2\n\n", "", "", "integrate", true, "", "Synthetic report\nLine 1\nLine 2"},
		{"single blank line before closing stays in window", "Synthetic report\nCOVE_TASK_DONE\n\nThanks!\n\n", "", "", "integrate", true, "", "Synthetic report\n\nThanks!"},

		// Pause cases: missing report, unsupported punctuation, out of 3-line window, conflicts, interrupted.
		{"marker only no report", "COVE_TASK_DONE", "", "", "paused", false, "paused", ""},
		{"backtick marker only with blank lines", "\n\n`COVE_TASK_DONE`!\n\n", "", "", "paused", false, "paused", ""},
		{"marker only before closing", "\n\nCOVE_TASK_DONE\nThanks!", "", "", "paused", false, "paused", ""},
		{"unsupported question punctuation", "Synthetic report\nCOVE_TASK_DONE?", "", "", "paused", false, "paused", ""},
		{"unsupported comma punctuation", "Synthetic report\nCOVE_TASK_DONE,", "", "", "paused", false, "paused", ""},
		{"4th line from end out of window", "Synthetic report\nCOVE_TASK_DONE\nline1\nline2\nline3", "", "", "paused", false, "paused", ""},
		{"two blank lines push marker out of window", "Synthetic report\nCOVE_TASK_DONE\n\n\nThanks!", "", "", "paused", false, "paused", ""},
		{"conflict with blocked verdict", "Synthetic report\nCOVE_BLOCKED\nCOVE_TASK_DONE", "", "", "paused", false, "paused", ""},
		{"conflict with failed verdict", "Synthetic report\nCOVE_FAILED\nCOVE_TASK_DONE", "", "", "paused", false, "paused", ""},
		{"conflict with revise verdict", "Synthetic report\nCOVE_REVISE alpha\nCOVE_TASK_DONE", "", "", "paused", false, "paused", ""},
		{"conflict with warning in last 3 lines", "Synthetic report\nCOVE_TASK_DONE\n⚠ Service warning", "", "", "paused", false, "paused", ""},
		{"interrupted outcome with valid marker", "Synthetic report\nCOVE_TASK_DONE", agent.TurnInterrupted, "connection reset", "paused", false, "paused", ""},
		{"cancelled outcome with valid marker", "Synthetic report\nCOVE_TASK_DONE", agent.TurnCancelled, "", "paused", false, "paused", ""},

		// Fail case: explicit turn execution failure distinguishes failed from paused/pass.
		{"failed outcome", "Synthetic report\nCOVE_TASK_DONE", agent.TurnFailed, "exit status 1", "failed", false, "failed", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newHeadlessApp(false, "en")
			defer a.Close()
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Synthetic worker completion", [4]config.AgentRole{role, role, role, role})
			f.State, f.Phase = "build", "build"
			th := a.Threads[0]
			f.Tasks = []config.FlowTask{{ID: "alpha", Title: "Alpha", Role: role, Step: config.FlowStep{ThreadID: th.ID, Running: true}}}
			msg := &Message{ID: "m-1", Text: tc.reply}
			th.runningMessage = msg
			if tc.lastErr != "" {
				a.applyAgentEvent(th, msg, agent.Event{Kind: agent.EventError, Err: tc.lastErr, Outcome: tc.outcome}, nil, false)
			}
			a.applyAgentEvent(th, msg, agent.Event{Kind: agent.EventDone, Outcome: tc.outcome}, nil, false)

			step := f.Tasks[0].Step
			if f.State != tc.wantState || step.Done != tc.wantDone || step.Hold != tc.wantHold {
				t.Fatalf("got state=%q done=%v hold=%q err=%q; want state=%q done=%v hold=%q",
					f.State, step.Done, step.Hold, f.Error, tc.wantState, tc.wantDone, tc.wantHold)
			}
			if tc.wantDone && msg.Text != tc.wantText {
				t.Fatalf("stripped report=%q, want %q", msg.Text, tc.wantText)
			}
		})
	}

	// Non-worker phases (plan/fix/assist) use strict last-line receipt: backticks & trailing blank lines pass,
	// whereas trailing punctuation, polite closing lines, or marker-only replies pause.
	for _, tc := range []struct {
		name      string
		reply     string
		wantDone  bool
		wantState string
	}{
		{"fix backticks and blank lines pass", "Applied fix\n`COVE_TASK_DONE`\n\n", true, "checkpoint"},
		{"fix trailing period pauses", "Applied fix\nCOVE_TASK_DONE.", false, "paused"},
		{"fix closing line after marker pauses", "Applied fix\nCOVE_TASK_DONE\nThanks!", false, "paused"},
		{"fix marker only pauses", "\n\nCOVE_TASK_DONE\n\n", false, "paused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newHeadlessApp(false, "en")
			defer a.Close()
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Synthetic fix receipt", [4]config.AgentRole{role, role, role, role})
			f.State, f.Phase = "fix", "fix"
			th := a.Threads[0]
			f.Steps[flowFix] = config.FlowStep{ThreadID: th.ID, Running: true}
			msg := &Message{ID: "m-fix", Text: tc.reply}
			th.runningMessage = msg
			a.applyAgentEvent(th, msg, agent.Event{Kind: agent.EventDone}, nil, false)
			if f.Steps[flowFix].Done != tc.wantDone || f.State != tc.wantState {
				t.Fatalf("got done=%v state=%q err=%q; want done=%v state=%q",
					f.Steps[flowFix].Done, f.State, f.Error, tc.wantDone, tc.wantState)
			}
		})
	}
}

func TestWorkerFinishTaskHandshakeAndInvalidPayloadStates(t *testing.T) {
	validTool := `{"summary":"Implemented synthetic slice","changed_files":[" a.go ","b.go","a.go"],"verification_notes":"Unit tests passed"}`
	thirteenDups := `{"summary":"Too many","changed_files":["a","a","a","a","a","a","a","a","a","a","a","a","a"],"verification_notes":"ok"}`
	missingNotes := `{"summary":"Incomplete","changed_files":["a.go"]}`
	overlongSummary := fmt.Sprintf(`{"summary":%q,"changed_files":[],"verification_notes":"ok"}`, strings.Repeat("长", 1201))

	for _, tc := range []struct {
		name       string
		toolRaw    string
		reply      string
		outcome    agent.TurnOutcome
		lastErr    string
		wantState  string
		wantDone   bool
		wantHold   string
		wantResult bool
		wantFiles  []string
		wantText   string
	}{
		{
			name:    "positive handshake tool plus matching backtick marker",
			toolRaw: validTool, reply: "Implemented slice\n`COVE_TASK_DONE`!\n\n",
			wantState: "integrate", wantDone: true, wantResult: true,
			wantFiles: []string{"a.go", "b.go"}, wantText: "Implemented slice",
		},
		{
			name:    "positive handshake tool plus marker only falls back to summary",
			toolRaw: validTool, reply: "COVE_TASK_DONE",
			wantState: "integrate", wantDone: true, wantResult: true,
			wantFiles: []string{"a.go", "b.go"}, wantText: "Implemented synthetic slice",
		},
		{
			name:    "tool succeeds even when stale marker is outside 3-line window",
			toolRaw: validTool, reply: "Notes\nCOVE_TASK_DONE\n1\n2\n3",
			wantState: "integrate", wantDone: true, wantResult: true,
			wantFiles: []string{"a.go", "b.go"}, wantText: "Notes\nCOVE_TASK_DONE\n1\n2\n3",
		},
		{
			name:    "tool conflicts with COVE_FAILED pauses",
			toolRaw: validTool, reply: "Details\nCOVE_FAILED",
			wantState: "paused", wantDone: false, wantHold: "paused", wantResult: false,
		},
		{
			name:    "tool conflicts with warning in last 3 lines pauses",
			toolRaw: validTool, reply: "Details\n⚠ Broken tool",
			wantState: "paused", wantDone: false, wantHold: "paused", wantResult: false,
		},
		{
			name:    "invalid tool 13 duplicate changed_files pauses without text fallback",
			toolRaw: thirteenDups, reply: "Finished without marker",
			wantState: "paused", wantDone: false, wantHold: "paused", wantResult: false,
		},
		{
			name:    "invalid tool missing verification_notes pauses without text fallback",
			toolRaw: missingNotes, reply: "Finished without marker",
			wantState: "paused", wantDone: false, wantHold: "paused", wantResult: false,
		},
		{
			name:    "invalid tool overlong summary pauses without text fallback",
			toolRaw: overlongSummary, reply: "Finished without marker",
			wantState: "paused", wantDone: false, wantHold: "paused", wantResult: false,
		},
		{
			name:    "valid tool with TurnFailed fails rather than passes or pauses",
			toolRaw: validTool, reply: "Implemented\nCOVE_TASK_DONE", outcome: agent.TurnFailed, lastErr: "exit status 2",
			wantState: "failed", wantDone: false, wantHold: "failed", wantResult: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newHeadlessApp(false, "en")
			defer a.Close()
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Synthetic finish_task handshake", [4]config.AgentRole{role, role, role, role})
			f.State, f.Phase = "build", "build"
			th := a.Threads[0]
			f.Tasks = []config.FlowTask{{ID: "alpha", Title: "Alpha", Role: role, Step: config.FlowStep{ThreadID: th.ID, Running: true}}}
			msg := &Message{ID: "m-tool", Text: tc.reply}
			th.runningMessage = msg
			if tc.toolRaw != "" {
				a.applyFlowTool(th, msg, agent.Event{Kind: agent.EventFlowTool, ToolID: "finish_task", Text: tc.toolRaw})
			}
			if tc.lastErr != "" {
				a.applyAgentEvent(th, msg, agent.Event{Kind: agent.EventError, Err: tc.lastErr, Outcome: tc.outcome}, nil, false)
			}
			a.applyAgentEvent(th, msg, agent.Event{Kind: agent.EventDone, Outcome: tc.outcome}, nil, false)

			step := f.Tasks[0].Step
			if f.State != tc.wantState || step.Done != tc.wantDone || step.Hold != tc.wantHold || (step.Result != nil) != tc.wantResult {
				t.Fatalf("got state=%q done=%v hold=%q result=%+v; want state=%q done=%v hold=%q hasResult=%v",
					f.State, step.Done, step.Hold, step.Result, tc.wantState, tc.wantDone, tc.wantHold, tc.wantResult)
			}
			if tc.wantResult {
				if !slices.Equal(step.Result.ChangedFiles, tc.wantFiles) {
					t.Fatalf("changed_files=%v, want %v", step.Result.ChangedFiles, tc.wantFiles)
				}
				if msg.Text != tc.wantText {
					t.Fatalf("msg.Text=%q, want %q", msg.Text, tc.wantText)
				}
			}
		})
	}
}

func TestQualityHandshakeVerdictPunctuationAndTaskIDs(t *testing.T) {
	const (
		toolPass        = `{"verdict":"passed","summary":"All synthetic checks passed"}`
		toolPassSummary = `{"verdict":"passed","summary":"All synthetic checks passed\nCOVE_PASS"}`
		toolBlocked     = `{"verdict":"blocked","summary":"Synthetic environment unavailable"}`
		toolFailed      = `{"verdict":"failed","summary":"Synthetic runner crashed"}`
		toolRevAlpha    = `{"verdict":"needs_revision","summary":"Fix alpha","task_ids":["alpha"]}`
		toolRevBoth     = `{"verdict":"needs_revision","summary":"Fix both","task_ids":["alpha","beta"]}`
		toolRevUnknown  = `{"verdict":"needs_revision","summary":"Unknown owner","task_ids":["ghost"]}`
		toolRevSkipped  = `{"verdict":"needs_revision","summary":"Skipped owner","task_ids":["beta"]}`
		toolRevMixUnk   = `{"verdict":"needs_revision","summary":"Valid and unknown","task_ids":["alpha","ghost"]}`
		toolRevMixSkip  = `{"verdict":"needs_revision","summary":"Valid and skipped","task_ids":["alpha","beta"]}`
	)

	for _, tc := range []struct {
		name      string
		skipBeta  bool
		tools     []string
		reply     string
		wantState string // "accept" (pass), "paused" (pause), "failed" (fail), "revise" (needs_revision)
		wantOwner string
		wantDone  bool
	}{
		// Positive handshakes: tool verdict matches text verdict.
		{"handshake pass with COVE_PASS", false, []string{toolPass}, "Verified.\nCOVE_PASS", "accept", "", true},
		{"handshake pass with backticks punctuation and blank lines", false, []string{toolPass}, "Verified.\n`COVE_PASS`!\n\n", "accept", "", true},
		{"handshake pass with matching marker inside summary", false, []string{toolPassSummary}, "", "accept", "", true},
		{"handshake repeated identical pass calls", false, []string{toolPass, toolPass}, "COVE_PASS", "accept", "", true},
		{"handshake needs_revision with COVE_REVISE", false, []string{toolRevAlpha}, "Details\nCOVE_REVISE alpha", "revise", "alpha", false},
		{"handshake needs_revision with backtick COVE_TEST_FAILED", false, []string{toolRevAlpha}, "Details\n`COVE_TEST_FAILED` `alpha`!\n\n", "revise", "alpha", false},
		{"handshake needs_revision multi-owner same order", false, []string{toolRevBoth}, "Details\nCOVE_REVISE alpha beta", "revise", "", false},
		{"handshake blocked with COVE_BLOCKED", false, []string{toolBlocked}, "Details\nCOVE_BLOCKED.", "paused", "", false},
		{"handshake failed with COVE_FAILED", false, []string{toolFailed}, "Details\nCOVE_FAILED!", "failed", "", false},

		// Text-only punctuation/backtick verdicts across pass / pause / fail states.
		{"text only backtick pass", false, nil, "Checked\n`COVE_PASS`。\n\n", "accept", "", true},
		{"text only backtick blocked pauses", false, nil, "Blocked\n`COVE_BLOCKED`!\n\n", "paused", "", false},
		{"text only bold failed fails", false, nil, "Error\n**COVE_FAILED**.\n\n", "failed", "", false},
		{"text only non-final COVE_PASS fails", false, nil, "COVE_PASS\nPolite note", "failed", "", false},

		// Conflicting or malformed tool + text signals -> failed.
		{"mismatch needs_revision different task_ids", false, []string{toolRevAlpha}, "COVE_REVISE beta", "failed", "", false},
		{"mismatch needs_revision reordered task_ids", false, []string{toolRevBoth}, "COVE_REVISE beta alpha", "failed", "", false},
		{"mismatch blocked tool vs failed text", false, []string{toolBlocked}, "COVE_FAILED", "failed", "", false},
		{"malformed tool sticky invalid even before valid pass", false, []string{`{"verdict":"passed"}`, toolPass}, "COVE_PASS", "failed", "", false},

		// task_ids pointing to unknown or skipped tasks (tool and text).
		{"single unknown task_id degrades to unassigned revise", false, []string{toolRevUnknown}, "", "revise", "", false},
		{"single skipped task_id degrades to unassigned revise", true, []string{toolRevSkipped}, "", "revise", "", false},
		{"multi task_ids with unknown fails", false, []string{toolRevMixUnk}, "", "failed", "", false},
		{"multi task_ids with skipped fails", true, []string{toolRevMixSkip}, "", "failed", "", false},
		{"text single unknown degrades to unassigned revise", false, nil, "Issue\nCOVE_REVISE ghost", "revise", "", false},
		{"text multi with skipped fails", true, nil, "Issue\nCOVE_REVISE alpha beta", "failed", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newHeadlessApp(false, "en")
			defer a.Close()
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Synthetic quality handshake", [4]config.AgentRole{role, role, role, role})
			f.State, f.Phase = "review", "review"
			f.Tasks = []config.FlowTask{
				{ID: "alpha", Title: "Alpha", Role: role, Integrated: true, Step: config.FlowStep{Done: true}},
				{ID: "beta", Title: "Beta", Role: role, Integrated: true, Step: config.FlowStep{Done: !tc.skipBeta, Skipped: tc.skipBeta}},
			}
			th := a.Threads[0]
			f.Steps[flowReview] = config.FlowStep{ThreadID: th.ID, Running: true}
			msg := &Message{ID: "m-qual", Text: tc.reply}
			th.runningMessage = msg
			for _, raw := range tc.tools {
				a.applyFlowTool(th, msg, agent.Event{Kind: agent.EventFlowTool, ToolID: "submit_result", Text: raw})
			}
			a.flowTurnEnded(th, msg)
			if f.State != tc.wantState || f.RepairOwner != tc.wantOwner || f.Steps[flowReview].Done != tc.wantDone || f.Repairs != 0 {
				t.Fatalf("got state=%q owner=%q done=%v repairs=%d err=%q; want state=%q owner=%q done=%v",
					f.State, f.RepairOwner, f.Steps[flowReview].Done, f.Repairs, f.Error, tc.wantState, tc.wantOwner, tc.wantDone)
			}
		})
	}

	// Direct startFlow("fix") with an unknown or skipped RepairOwner refuses dispatch and returns to revise.
	for _, owner := range []string{"ghost", "beta"} {
		t.Run("startFlow fix rejects "+owner, func(t *testing.T) {
			a, _ := newHeadlessApp(false, "en")
			defer a.Close()
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Synthetic fix guard", [4]config.AgentRole{role, role, role, role})
			f.Tasks = []config.FlowTask{
				{ID: "alpha", Title: "Alpha", Role: role, Integrated: true, Step: config.FlowStep{Done: true}},
				{ID: "beta", Title: "Beta", Role: role, Integrated: true, Step: config.FlowStep{Skipped: true}},
			}
			f.RepairOwner = owner
			f.State = "revise"
			a.startFlow(f, "fix")
			if f.State != "revise" || f.RepairOwner != "" {
				t.Fatalf("expected unassigned revise, got state=%q owner=%q", f.State, f.RepairOwner)
			}
		})
	}
}

func TestFlowPlanTaskLimitAndCycleBoundaries(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderCodex] = true
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Synthetic plan limits", [4]config.AgentRole{role, role, role, role})

	makeJSONPlan := func(items []map[string]any) string {
		raw, _ := json.Marshal(map[string]any{"tasks": items})
		return string(raw)
	}
	makeChain := func(n int) []map[string]any {
		items := make([]map[string]any, n)
		for i := range items {
			var deps []string
			if i > 0 {
				deps = []string{fmt.Sprintf("t%d", i)}
			}
			items[i] = map[string]any{"id": fmt.Sprintf("t%d", i+1), "title": fmt.Sprintf("Task %d", i+1), "role": "front", "depends_on": deps}
		}
		return items
	}

	// 12-task DAG passes; 13-task and 0-task plans fail.
	if tasks, err := a.parseTasks(f, makeJSONPlan(makeChain(12))); err != nil || len(tasks) != 12 {
		t.Fatalf("expected 12-task chain to pass: len=%d err=%v", len(tasks), err)
	}
	if _, err := a.parseTasks(f, makeJSONPlan(makeChain(13))); err == nil {
		t.Fatal("expected 13-task plan to fail")
	}
	if _, err := a.parseTasks(f, `{"tasks":[]}`); err == nil {
		t.Fatal("expected empty task plan to fail")
	}

	// Task ID length boundary (40 valid vs 41 invalid) and malformed IDs.
	id40 := "a" + strings.Repeat("b", 39)
	id41 := "a" + strings.Repeat("b", 40)
	if !validPlan([]config.FlowTask{{ID: id40, Title: "Valid 40-char ID"}}) {
		t.Fatal("40-char task ID should be valid")
	}
	for _, bad := range [][]config.FlowTask{
		{{ID: id41, Title: "Too long ID"}},
		{{ID: "-bad", Title: "Leading dash"}},
		{{ID: "a", Title: "   "}},
		{{ID: "a", Title: "Dup 1"}, {ID: "a", Title: "Dup 2"}},
		{{ID: "a", Title: "Self cycle", DependsOn: []string{"a"}}},
		{{ID: "a", Title: "Two cycle A", DependsOn: []string{"b"}}, {ID: "b", Title: "Two cycle B", DependsOn: []string{"a"}}},
		{
			{ID: "a", Title: "Three cycle A", DependsOn: []string{"c"}},
			{ID: "b", Title: "Three cycle B", DependsOn: []string{"a"}},
			{ID: "c", Title: "Three cycle C", DependsOn: []string{"b"}},
		},
		{
			{ID: "root", Title: "Valid root"},
			{ID: "ok", Title: "Depends on root", DependsOn: []string{"root"}},
			{ID: "cyc1", Title: "Cycle 1", DependsOn: []string{"root", "cyc2"}},
			{ID: "cyc2", Title: "Cycle 2", DependsOn: []string{"cyc1"}},
		},
	} {
		if validPlan(bad) {
			t.Errorf("validPlan accepted invalid graph: %+v", bad)
		}
	}

	// depends_on with >12 entries (even duplicates) rejected by parseTasks.
	thirteenDeps := make([]string, 13)
	for i := range thirteenDeps {
		thirteenDeps[i] = "t1"
	}
	if _, err := a.parseTasks(f, makeJSONPlan([]map[string]any{
		{"id": "t1", "title": "Root", "role": "front", "depends_on": []string{}},
		{"id": "t2", "title": "Over deps", "role": "front", "depends_on": thirteenDeps},
	})); err == nil {
		t.Fatal("expected >12 depends_on entries to be rejected")
	}

	// Split turn end-state distinguishes pass (confirm) vs fail (failed on cycle/over-cap).
	for _, tc := range []struct {
		name      string
		payload   string
		wantState string
		wantTasks int
	}{
		{"split 12 tasks passes to confirm", makeJSONPlan(makeChain(12)), "confirm", 12},
		{"split 13 tasks fails", makeJSONPlan(makeChain(13)), "failed", 0},
		{"split cycle fails", makeJSONPlan([]map[string]any{
			{"id": "a", "title": "A", "role": "front", "depends_on": []string{"b"}},
			{"id": "b", "title": "B", "role": "front", "depends_on": []string{"a"}},
		}), "failed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rf := a.newFlow(a.Repos[0], "Split boundary", [4]config.AgentRole{role, role, role, role})
			rf.State, rf.Phase = "split", "split"
			th := a.Threads[0]
			rf.Steps[flowPlan] = config.FlowStep{ThreadID: th.ID, Running: true}
			rf.ToolPlan = tc.payload
			msg := &Message{ID: "m-split", Text: "Submitted"}
			th.runningMessage = msg
			a.flowTurnEnded(th, msg)
			if rf.State != tc.wantState || len(rf.Tasks) != tc.wantTasks {
				t.Fatalf("got state=%q tasks=%d err=%q; want state=%q tasks=%d",
					rf.State, len(rf.Tasks), rf.Error, tc.wantState, tc.wantTasks)
			}
		})
	}

	// revisedTasks enforces 12-task total cap and rejects cross-existing cycles; finishAssistance pauses on invalid ToolPlan.
	fRev := a.newFlow(a.Repos[0], "Revision boundary", [4]config.AgentRole{role, role, role, role})
	fRev.State, fRev.Phase = "build", "build"
	for i := 1; i <= 10; i++ {
		fRev.Tasks = append(fRev.Tasks, config.FlowTask{ID: fmt.Sprintf("t%d", i), Title: fmt.Sprintf("Task %d", i), Role: role})
	}
	fRev.Tasks[1].DependsOn = []string{"t1"}
	fRev.ToolPlan = makeJSONPlan([]map[string]any{
		{"id": "t11", "title": "Task 11", "role": "front", "depends_on": []string{"t10"}},
		{"id": "t12", "title": "Task 12", "role": "front", "depends_on": []string{"t11"}},
	})
	if revised, err := a.revisedTasks(fRev); err != nil || len(revised) != 12 {
		t.Fatalf("expected 10+2 revision to pass: len=%d err=%v", len(revised), err)
	}
	fRev.ToolPlan = makeJSONPlan([]map[string]any{
		{"id": "t11", "title": "Task 11", "role": "front", "depends_on": []string{}},
		{"id": "t12", "title": "Task 12", "role": "front", "depends_on": []string{}},
		{"id": "t13", "title": "Task 13", "role": "front", "depends_on": []string{}},
	})
	if _, err := a.revisedTasks(fRev); err == nil {
		t.Fatal("expected 10+3 revision to fail")
	}
	// Cycle introduced by revising unlocked t1 to depend on t2 (which already depends on t1).
	fRev.ToolPlan = makeJSONPlan([]map[string]any{
		{"id": "t1", "title": "Task 1", "role": "front", "depends_on": []string{"t2"}},
	})
	if _, err := a.revisedTasks(fRev); err == nil {
		t.Fatal("expected revision introducing cycle to fail")
	}
	a.finishAssistance(fRev, &Message{ID: "m-assist", Text: "Try revising"})
	if fRev.State != "paused" || fRev.ToolPlan != "" || fRev.Error == "" {
		t.Fatalf("invalid ToolPlan in finishAssistance should pause with error: state=%q plan=%q err=%q",
			fRev.State, fRev.ToolPlan, fRev.Error)
	}

	// Plan editor addTask caps at 12 and savePlan rejects cycles.
	fEdit := a.newFlow(a.Repos[0], "Editor limits", [4]config.AgentRole{role, role, role, role})
	fEdit.State = "confirm"
	a.flow.plan = nil
	for range 15 {
		a.addPlanTask(fEdit)
	}
	if len(a.flow.plan) != 12 {
		t.Fatalf("addTask exceeded 12 cap: got %d", len(a.flow.plan))
	}
	a.flow.plan = []planRow{
		{id: "a", title: ui.NewSignal("A"), role: role, deps: []string{"b"}},
		{id: "b", title: ui.NewSignal("B"), role: role, deps: []string{"a"}},
	}
	if a.savePlan(fEdit) {
		t.Fatal("savePlan accepted cyclic graph")
	}
}

func TestFlowScopePathsEmptyAndCrossDirectory(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderCodex] = true
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Synthetic scope paths", [4]config.AgentRole{role, role, role, role})

	// 1. Omitted and explicit empty scope_paths omit the scope_paths JSON block and marshal cleanly.
	tasks, err := a.parseTasks(f, `{"tasks":[{"id":"omitted","title":"Omitted scope","role":"front","depends_on":[]},{"id":"empty","title":"Empty scope","role":"front","depends_on":[],"scope_paths":[]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	f.Tasks = tasks
	for idx := range tasks {
		prompt := a.flowPrompt(f, firstTask+idx)
		if strings.Contains(prompt, `"scope_paths"`) {
			t.Errorf("empty/omitted ScopePaths should not emit scope_paths block: %s", prompt)
		}
		raw, err := json.Marshal(tasks[idx])
		if err != nil || strings.Contains(string(raw), `"scope_paths"`) {
			t.Errorf("empty/omitted ScopePaths should be omitted on marshal: %s err=%v", string(raw), err)
		}
	}

	// 2. Cross-directory ScopePaths survive extreme dependency budget truncation intact.
	crossPaths := []string{"internal/agent/flow_tools.go", "internal/ui/flow_queue.go", "docs/spec.md"}
	tasks, err = a.parseTasks(f, fmt.Sprintf(`{"tasks":[{"id":"dep","title":"Upstream","role":"front","depends_on":[]},{"id":"cross","title":"Cross dir","role":"back","depends_on":["dep"],"scope_paths":%s}]}`, mustJSON(t, crossPaths)))
	if err != nil {
		t.Fatal(err)
	}
	a.Threads = append(a.Threads, &Thread{
		ID:       "th-scope-dep",
		Provider: ProviderCodex,
		Messages: []*Message{{ID: "m-dep", Text: strings.Repeat("Z", flowPromptBudget+5000)}},
	})
	tasks[0].Step = config.FlowStep{ThreadID: "th-scope-dep", Done: true}
	f.Tasks = tasks
	prompt := a.flowPrompt(f, firstTask+1)
	if !utf8.ValidString(prompt) || utf8.RuneCountInString(prompt) > flowPromptBudget {
		t.Fatalf("cross-dir prompt exceeded budget: %d > %d", utf8.RuneCountInString(prompt), flowPromptBudget)
	}
	wantScope := a.t("flow.scope") + "\n" + stepTitle(a, f, firstTask+1) + "\n" + mustJSON(t, map[string][]string{"scope_paths": crossPaths})
	if !strings.HasSuffix(prompt, wantScope) {
		t.Fatalf("cross-dir scope_paths not preserved untruncated at end of prompt")
	}

	// 3. revisedTasks distinguishes omitted scope_paths (preserves previous) vs explicit [] (clears).
	f.ToolPlan = `{"tasks":[{"id":"cross","title":"Cross dir updated","role":"back","depends_on":["dep"]}]}`
	revised, err := a.revisedTasks(f)
	if err != nil || !slices.Equal(revised[1].ScopePaths, crossPaths) {
		t.Fatalf("omitted scope_paths in revision should preserve previous paths: got=%v err=%v", revised, err)
	}
	f.ToolPlan = `{"tasks":[{"id":"cross","title":"Cross dir cleared","role":"back","depends_on":["dep"],"scope_paths":[]}]}`
	revised, err = a.revisedTasks(f)
	if err != nil || len(revised[1].ScopePaths) != 0 {
		t.Fatalf("explicit empty scope_paths in revision should clear previous paths: got=%v err=%v", revised, err)
	}

	// 4. savePlan preserves ScopePaths across title/dependency edits.
	f.State = "confirm"
	a.preparePlan(f)
	a.flow.plan[1].title.Set("Edited cross dir")
	if !a.savePlan(f) || !slices.Equal(f.Tasks[1].ScopePaths, crossPaths) {
		t.Fatalf("savePlan lost ScopePaths: %v", f.Tasks[1].ScopePaths)
	}

	// 5. Current pass-through behavior for parent-traversal / absolute / special-character paths:
	// encoded strictly as JSON string data inside flow.scope without breaking prompt structure.
	tricky := []string{"../sibling-dir", "/abs/path", "dir/with\"quote\nline"}
	trickyTasks, err := a.parseTasks(f, fmt.Sprintf(`{"tasks":[{"id":"tricky","title":"Tricky","role":"front","depends_on":[],"scope_paths":%s}]}`, mustJSON(t, tricky)))
	if err != nil {
		t.Fatal(err)
	}
	f.Tasks = trickyTasks
	trickyPrompt := a.flowPrompt(f, firstTask)
	wantEncoded := mustJSON(t, map[string][]string{"scope_paths": tricky})
	if !strings.Contains(trickyPrompt, wantEncoded) {
		t.Fatalf("expected JSON-escaped scope_paths %s in prompt", wantEncoded)
	}
}

func TestFlowRepairBudgetSharedAcrossGatesAndDegradation(t *testing.T) {
	setup := func(t *testing.T) (*App, *ui.Tester, *config.Flow, flowRunner) {
		t.Helper()
		root := t.TempDir()
		runSyntheticGit(t, root, "init", "-b", "main")
		runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
		a, tt := newHeadlessApp(false, "en")
		t.Cleanup(a.Close)
		a.WorktreeRoot = t.TempDir()
		repo := Repo{ID: "repo-budget", Name: "fixture", Path: root, BaseBranch: "main"}
		a.Repos = []Repo{repo}
		runner := make(flowRunner, 8)
		a.Runner = runner
		lead := config.AgentRole{Provider: "codex"}
		f := a.newFlow(repo, "Shared repair budget", [4]config.AgentRole{lead, lead, lead, lead})
		f.Tasks = []config.FlowTask{
			{ID: "alpha", Title: "Alpha", Role: config.AgentRole{Provider: "codex", Model: "m-alpha"}, Integrated: true, Step: config.FlowStep{Done: true}},
			{ID: "beta", Title: "Beta", Role: config.AgentRole{Provider: "codex", Model: "m-beta"}, Integrated: true, Step: config.FlowStep{Done: true}},
		}
		return a, tt, f, runner
	}

	nextTurn := func(t *testing.T, tt *ui.Tester, f *config.Flow, runner flowRunner) flowTurn {
		t.Helper()
		frameUntil(t, tt, "repair budget turn", func() bool { return len(runner) > 0 || f.Error != "" })
		if len(runner) == 0 {
			t.Fatalf("expected runner turn, got state=%q err=%q", f.State, f.Error)
		}
		return <-runner
	}

	finish := func(tt *ui.Tester, turn flowTurn, toolID, toolJSON, text string) {
		if toolID != "" {
			turn.emit(agent.Event{Kind: agent.EventFlowTool, ToolID: toolID, Text: toolJSON})
		}
		if text != "" {
			turn.emit(agent.Event{Kind: agent.EventText, Text: text})
		}
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}

	t.Run("shared across test and review then degrades on both gates", func(t *testing.T) {
		a, tt, f, runner := setup(t)

		// Budget 1/2 consumed by test gate (positive handshake with submit_result + COVE_TEST_FAILED).
		a.startFlow(f, "test")
		finish(tt, nextTurn(t, tt, f, runner), "submit_result", `{"verdict":"needs_revision","summary":"Alpha failed test","task_ids":["alpha"]}`, "Alpha failed test\nCOVE_TEST_FAILED alpha")
		fix1 := nextTurn(t, tt, f, runner)
		if f.Phase != "fix" || f.Repairs != 1 || f.RepairOwner != "alpha" || fix1.req.Model != "m-alpha" {
			t.Fatalf("first auto-repair mismatch: phase=%q repairs=%d owner=%q model=%q", f.Phase, f.Repairs, f.RepairOwner, fix1.req.Model)
		}
		fix1Thread := fix1.req.ThreadID
		finish(tt, fix1, "", "", "Fixed alpha\nCOVE_TASK_DONE")
		if f.State != "checkpoint" || len(runner) != 0 {
			t.Fatalf("expected checkpoint after fix1, got state=%q queued=%d", f.State, len(runner))
		}

		// Re-test passes (positive handshake), then budget 2/2 consumed by review gate for different owner (beta).
		a.startFlow(f, "test")
		finish(tt, nextTurn(t, tt, f, runner), "submit_result", `{"verdict":"passed","summary":"Tests green"}`, "Tests green\nCOVE_PASS")
		finish(tt, nextTurn(t, tt, f, runner), "submit_result", `{"verdict":"needs_revision","summary":"Beta review finding","task_ids":["beta"]}`, "Beta review finding\nCOVE_REVISE beta")
		fix2 := nextTurn(t, tt, f, runner)
		if f.Phase != "fix" || f.Repairs != 2 || f.RepairOwner != "beta" || fix2.req.Model != "m-beta" || fix2.req.ThreadID == fix1Thread {
			t.Fatalf("second auto-repair mismatch: phase=%q repairs=%d owner=%q model=%q reusedThread=%v",
				f.Phase, f.Repairs, f.RepairOwner, fix2.req.Model, fix2.req.ThreadID == fix1Thread)
		}
		finish(tt, fix2, "", "", "Fixed beta\nCOVE_TASK_DONE")
		if f.State != "checkpoint" || len(runner) != 0 {
			t.Fatalf("expected checkpoint after fix2, got state=%q", f.State)
		}

		// Budget exhausted (Repairs == 2): test failure degrades to manual revise with no auto-fix.
		a.startFlow(f, "test")
		finish(tt, nextTurn(t, tt, f, runner), "submit_result", `{"verdict":"needs_revision","summary":"Alpha still failing","task_ids":["alpha"]}`, "")
		if f.State != "revise" || f.RepairOwner != "alpha" || f.Repairs != 2 || len(runner) != 0 {
			t.Fatalf("exhausted test gate should degrade to manual revise: state=%q owner=%q repairs=%d queued=%d",
				f.State, f.RepairOwner, f.Repairs, len(runner))
		}

		// Manual fix still works, and Repairs never resets so subsequent review findings also degrade.
		a.startFlow(f, "fix")
		finish(tt, nextTurn(t, tt, f, runner), "", "", "Manual fix\nCOVE_TASK_DONE")
		if f.State != "checkpoint" || f.Repairs != 2 {
			t.Fatalf("manual fix should keep Repairs=2 and land at checkpoint: state=%q repairs=%d", f.State, f.Repairs)
		}

		a.startFlow(f, "test")
		finish(tt, nextTurn(t, tt, f, runner), "", "", "COVE_PASS")
		finish(tt, nextTurn(t, tt, f, runner), "submit_result", `{"verdict":"needs_revision","summary":"Beta still needs polish","task_ids":["beta"]}`, "")
		if f.State != "revise" || f.RepairOwner != "beta" || f.Repairs != 2 || len(runner) != 0 {
			t.Fatalf("exhausted review gate should degrade to manual revise: state=%q owner=%q repairs=%d queued=%d",
				f.State, f.RepairOwner, f.Repairs, len(runner))
		}
	})

	t.Run("test consumes both repairs so review degrades immediately", func(t *testing.T) {
		a, tt, f, runner := setup(t)
		for round := 1; round <= 2; round++ {
			a.startFlow(f, "test")
			finish(tt, nextTurn(t, tt, f, runner), "", "", "Failed\nCOVE_TEST_FAILED alpha")
			finish(tt, nextTurn(t, tt, f, runner), "", "", "Patched\nCOVE_TASK_DONE")
			if f.Repairs != round || f.State != "checkpoint" {
				t.Fatalf("round %d: repairs=%d state=%q", round, f.Repairs, f.State)
			}
		}
		a.startFlow(f, "test")
		finish(tt, nextTurn(t, tt, f, runner), "", "", "COVE_PASS")
		finish(tt, nextTurn(t, tt, f, runner), "", "", "Review issue\nCOVE_REVISE alpha")
		if f.State != "revise" || f.RepairOwner != "alpha" || f.Repairs != 2 || len(runner) != 0 {
			t.Fatalf("review gate should not auto-fix after test exhausted budget: state=%q owner=%q repairs=%d queued=%d",
				f.State, f.RepairOwner, f.Repairs, len(runner))
		}
	})

	t.Run("degradation under auto_integrate, inferred owner, and token budget pause", func(t *testing.T) {
		// AutoIntegrate skips automatic fix dispatch even when Repairs < 2.
		a, tt, f, runner := setup(t)
		f.Autonomy = config.AutonomyAutoIntegrate
		a.startFlow(f, "test")
		finish(tt, nextTurn(t, tt, f, runner), "", "", "Failure\nCOVE_TEST_FAILED alpha")
		if f.State != "revise" || f.RepairOwner != "alpha" || f.Repairs != 0 || len(runner) != 0 {
			t.Fatalf("auto_integrate should degrade to revise without auto-fix: state=%q owner=%q repairs=%d queued=%d",
				f.State, f.RepairOwner, f.Repairs, len(runner))
		}

		// Inferred owner (empty task_ids with 1 non-skipped worker) never triggers auto-fix.
		a2, tt2, f2, runner2 := setup(t)
		f2.Tasks[1].Step.Skipped = true
		a2.startFlow(f2, "test")
		finish(tt2, nextTurn(t, tt2, f2, runner2), "submit_result", `{"verdict":"needs_revision","summary":"Sole owner finding","task_ids":[]}`, "")
		if f2.State != "revise" || f2.RepairOwner != "alpha" || f2.Repairs != 0 || len(runner2) != 0 {
			t.Fatalf("inferred owner should only suggest UI owner without auto-fix: state=%q owner=%q repairs=%d queued=%d",
				f2.State, f2.RepairOwner, f2.Repairs, len(runner2))
		}

		// Token budget hit during auto-fix dispatch transitions to paused (distinct from revise and failed).
		a3, tt3, f3, runner3 := setup(t)
		a3.startFlow(f3, "test")
		testTurn := nextTurn(t, tt3, f3, runner3)
		f3.TokenBudget = 50
		if th := a3.threadByID(testTurn.req.ThreadID); th != nil {
			th.Messages = append(th.Messages, &Message{ID: "m-usage", Usage: &MessageUsage{TotalTokens: 100}})
		}
		finish(tt3, testTurn, "", "", "Budget test\nCOVE_TEST_FAILED alpha")
		if f3.State != "paused" || f3.Phase != "fix" || f3.Error != a3.t("flow.budgetHit") || len(runner3) != 0 {
			t.Fatalf("token budget hit should pause fix phase: state=%q phase=%q err=%q queued=%d",
				f3.State, f3.Phase, f3.Error, len(runner3))
		}
	})
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
