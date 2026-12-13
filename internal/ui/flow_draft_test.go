package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestFlowDeliveryDraft(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "config", "user.name", "Example")
	runSyntheticGit(t, root, "config", "user.email", "dev@example.test")
	for name, value := range map[string]string{"AGENTS.md": "Use example scopes", "PULL_REQUEST_TEMPLATE.md": "## Sample checklist"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runSyntheticGit(t, root, "add", "AGENTS.md", "PULL_REQUEST_TEMPLATE.md")
	runSyntheticGit(t, root, "commit", "-m", "seed")
	a, tt := newHeadlessApp(false, "zh-Hans")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "sample", Name: "example", Path: root, BaseBranch: "main", RemoteHost: "github.com", RemoteSlug: "example/sample"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 12)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex", Model: "sample-model", Prompt: "Use short subjects"}
	f := a.newFlow(repo, "Sample search", [4]config.AgentRole{role, role, role, role})
	f.TeamInstructions = "Use sample terminology"
	f.Tasks = []config.FlowTask{{ID: "api", Title: "Query", Role: role}, {ID: "ui", Title: "Display", Role: role}}
	a.startFlow(f, "build")
	next := func() flowTurn {
		t.Helper()
		frameUntil(t, tt, "sample turn", func() bool { return len(runner) > 0 || f.Error != "" })
		if len(runner) == 0 {
			t.Fatal(f.State, f.Error)
		}
		return <-runner
	}
	finish := func(turn flowTurn, text string) {
		turn.emit(agent.Event{Kind: agent.EventText, Text: text})
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	shot := func(name string) {
		if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
			tt.Advance(300 * time.Millisecond)
			savePNG(t, filepath.Join(dir, name+".png"), tt.Image())
		}
	}
	write := func(path, name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(path, name), []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		turn := next()
		write(turn.req.WorktreePath, "sample-"+turn.req.ThreadID, "sample patch")
		write(turn.req.WorktreePath, ".env", "OMIT_SYNTHETIC_VALUE")
		finish(turn, "Implemented\nCOVE_TASK_DONE")
	}
	a.showFlow(f)
	tt.Frame()
	lead := a.flowCheckout(f, flowPlan)
	draft := func() flowTurn {
		t.Helper()
		click(a.t("flow.draftWithLead"))
		turn := next()
		if !turn.req.Coordinator || turn.req.Mode != agent.CoordinatorMode(turn.req.Provider) || turn.req.Model != role.Model || turn.req.WorktreePath != lead.Path || turn.req.FlowTools != "" || !strings.Contains(turn.req.Prompt, f.TeamInstructions) || !strings.Contains(turn.req.Prompt, role.Prompt) || strings.Contains(turn.req.Prompt, "OMIT_SYNTHETIC_VALUE") {
			t.Fatal("incorrect draft context or permissions")
		}
		return turn
	}
	turn := draft()
	if !strings.Contains(turn.req.Prompt, "Use example scopes") {
		t.Error("missing project guidelines")
	}
	if !strings.Contains(turn.req.Prompt, "sample patch") {
		t.Fatal("worker edits missing")
	}
	a.integrateFlow(f)
	if f.State != "integrate" {
		t.Fatal("drafting allowed commit")
	}
	finish(turn, `{"commits":{"ui":"feat: show samples","api":"feat: query samples"}}`)
	shot("commits")
	if len(runner) != 0 || f.State != "integrate" || runSyntheticGit(t, lead.Path, "rev-parse", "HEAD") != f.BaseSHA {
		t.Fatal("drafting changed repository")
	}
	click(a.t("flow.commitMessage") + " · api")
	tt.Type(" revised")
	click(a.t("flow.continue"))
	click(a.t("flow.confirmAction") + " · " + a.t("flow.continue"))
	test := next()
	for i, subject := range []string{"query samples", "show samples"} {
		actual := runSyntheticGit(t, a.flowCheckout(f, firstTask+i).Path, "log", "-1", "--format=%s")
		if !strings.Contains(actual, subject) || i == 0 && !strings.Contains(actual, "revised") {
			t.Fatalf("wrong commit %q", actual)
		}
	}
	finish(test, "Sample failure\nCOVE_TEST_FAILED api")
	fix := next()
	write(fix.req.WorktreePath, "repair.txt", "sample repair")
	finish(fix, "Repair complete\nCOVE_TASK_DONE")
	repair := draft()
	if !strings.Contains(repair.req.Prompt, "sample repair") {
		t.Fatal("missing repair patch")
	}
	finish(repair, `{"commits":{"fix":"fix: handle blank samples"}}`)
	a.integrateFlow(f)
	finish(next(), "Sample tests passed\nCOVE_PASS")
	finish(next(), "Sample review passed\nCOVE_PASS")
	if runSyntheticGit(t, lead.Path, "log", "-1", "--format=%s") != "fix: handle blank samples" {
		t.Fatal("repair message ignored")
	}
	click(a.t("flow.signoff"))
	pr := draft()
	if !strings.Contains(pr.req.Prompt, "## Sample checklist") {
		t.Error("missing PR template")
	}
	for _, s := range []string{"Sample tests passed", "Sample review passed", "sample repair", f.Reviewed} {
		if !strings.Contains(pr.req.Prompt, s) {
			t.Fatal("PR context missing", s)
		}
	}
	finish(pr, `{"title":"feat: support sample search","body":"## Summary\n\nSearch sample entries."}`)
	shot("pr")
	if a.flowPRTitle(f).Peek() != "feat: support sample search" || !strings.Contains(a.flowPRBody(f), "Search sample entries.") {
		t.Fatal("PR draft missing")
	}
	click(a.t("flow.prBody"))
	tt.Type(" edited")
	before := a.flowPRBody(f)
	if !strings.Contains(before, "edited") {
		t.Fatal("manual body missing")
	}
	finish(draft(), `{"title":"incomplete"}`)
	if a.flowPRBody(f) != before || a.flowPRTitle(f).Peek() != "feat: support sample search" || f.PRNumber != 0 || f.State != "merge" || runSyntheticGit(t, root, "rev-parse", "HEAD") != f.BaseSHA {
		t.Fatal("invalid draft changed delivery")
	}
	delayed := draft()
	click(a.t("chat.stop"))
	finish(delayed, `{"title":"too late","body":"discard this"}`)
	if a.flowBusy(f) || a.flowPRBody(f) != before || !tt.HasText(a.t("flow.publish")) {
		t.Fatal("cancelled draft replaced manual edits or blocked delivery")
	}
	write(lead.Path, "local.txt", "do not publish")
	click(a.t("flow.draftWithLead"))
	frameUntil(t, tt, "reject dirty checkout", func() bool { return !a.flowBusy(f) || len(runner) > 0 })
	if len(runner) > 0 || a.flowPRBody(f) != before {
		t.Fatal("used a dirty reviewed checkout")
	}
}

func TestFlowDeliveryDraftValidation(t *testing.T) {
	a, tt := newHeadlessApp(true, "en")
	defer a.Close()
	repo := Repo{ID: "sample", Name: "example", Path: t.TempDir(), BaseBranch: "main", RemoteHost: "github.com", RemoteSlug: "example/sample"}
	a.Repos = []Repo{repo}
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "Sample goal", [4]config.AgentRole{role, role, role, role})
	f.State = "integrate"
	d := a.deliveryDraft(f)
	before := d.commits[0].text.Peek()
	for _, bad := range []string{`{"commits":{"front":"new","back":" "}}`, `{"commits":{"front":"new","other":"invalid"}}`, `{"commits":{"front":"new","back":"valid","extra":"oops"}}`} {
		if d.apply(bad) || d.commits[0].text.Peek() != before {
			t.Fatal("invalid batch partially replaced messages")
		}
	}
	f.State, f.Reviewed = "merge", "sample-revision"
	a.showFlow(f)
	tt.Frame()
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "pr-dark.png"), tt.Image())
	}
	tt.Resize(880, 580)
	tt.Advance(300 * time.Millisecond)
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "pr-compact.png"), tt.Image())
	}
	if rect, ok := tt.Find(a.t("flow.publish")); !ok || rect.Y < 0 || rect.Y+rect.H > 580 || rect.X+rect.W > 880 {
		t.Fatalf("publish hidden by graph: %v", rect)
	}
}
