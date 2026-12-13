package coveui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cove/internal/components"
	"cove/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestFlowDeliverPRTitleNoNilPanicAndIsolatedPerFlow(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	repo := Repo{ID: "repo-pr", Name: "sample", Path: t.TempDir(), BaseBranch: "main", RemoteHost: "github.com", RemoteSlug: "example/sample"}
	a.Repos = []Repo{repo}
	role := config.AgentRole{Provider: "codex"}
	f1 := a.newFlow(repo, "First flow title", [4]config.AgentRole{role, role, role, role})
	f2 := a.newFlow(repo, "Second flow title", [4]config.AgentRole{role, role, role, role})
	f1.State = "ciWait"
	f1.Reviewed = "deadbeef"
	f1.PRNumber = 42
	f1.PRRepo = "example/sample"
	f1.PRHead = "deadbeef"

	// Simulate fresh start where detail page was never visited.
	a.flow.prTitles = nil

	// Must not panic when refreshing PR from an inline card before visiting Detail.
	a.deliverFlow(f1, "refresh")

	// Per-flow PR title isolation: visiting f2 must not overwrite f1's custom title.
	a.flowPRTitle(f1).Set("Custom PR title for f1")
	a.showFlow(f2)
	if got := a.flowPRTitle(f1).Peek(); got != "Custom PR title for f1" {
		t.Fatalf("f1 PR title clobbered: got %q", got)
	}
	if got := a.flowPRTitle(f2).Peek(); got != "Second flow title" {
		t.Fatalf("unexpected f2 PR title: got %q", got)
	}
}

func TestFlowPromptMissingDepAndSavedFlowsDeepClone(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	tester := config.AgentRole{ID: "role-t", Name: "QA", Provider: "claude"}
	f := a.newFlow(a.Repos[0], "Goal text", [4]config.AgentRole{role, role, role, role})
	f.Tester = &tester
	f.Workers = []config.TeamWorker{{ID: "front", Role: role}}
	f.Tasks = []config.FlowTask{
		{ID: "t1", Title: "Do work", Role: role, DependsOn: []string{"missing-dep"}},
	}

	// Must not panic when a persisted DependsOn references an unknown task ID.
	_ = a.flowPrompt(f, firstTask)

	// savedFlows must clone Workers and Tester so later mutations do not race with async JSON writes.
	snap := a.savedFlows()
	if len(snap) != 1 || len(snap[0].Workers) != 1 || snap[0].Tester == nil {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	f.Workers[0].Role.Provider = "claude"
	f.Tester.Provider = "codex"
	if snap[0].Workers[0].Role.Provider != "codex" {
		t.Fatalf("savedFlows did not clone Workers: got %q", snap[0].Workers[0].Role.Provider)
	}
	if snap[0].Tester.Provider != "claude" {
		t.Fatalf("savedFlows did not clone Tester: got %q", snap[0].Tester.Provider)
	}
}

func TestFlowConsoleDiffDoesNotResetOnChatRev(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("line1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runSyntheticGit(t, root, "add", "sample.txt")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "-m", "base")
	baseSHA := strings.TrimSpace(runSyntheticGit(t, root, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runSyntheticGit(t, root, "add", "sample.txt")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "-m", "change")
	reviewedSHA := strings.TrimSpace(runSyntheticGit(t, root, "rev-parse", "HEAD"))

	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	repo := Repo{ID: "repo-diff", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "Check diff stability", [4]config.AgentRole{role, role, role, role})
	f.BaseSHA = baseSHA
	f.Reviewed = reviewedSHA
	f.State = "accept"
	review := &Thread{ID: "rev-th", RepoID: repo.ID, Provider: ProviderCodex, Branch: "task/rev", Messages: []*Message{{ID: "m1", Text: "Looks good"}}}
	a.Threads = append(a.Threads, review)
	f.Steps[flowReview] = config.FlowStep{ThreadID: review.ID, Done: true, ReportID: "m1"}

	a.showFlowMember(f, flowReview)
	tt.Frame()
	if err := tt.Click(a.t("flow.memberChanges")); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "diff loaded", func() bool { return tt.HasText("sample.txt") })
	if err := tt.Click("sample.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Simulate streaming token in another chat bumping chatRev.
	bumpSig(a.sig.chatRev)
	tt.Frame()
	if tt.HasText(a.t("flow.loadingDiff")) {
		t.Fatal("renderFlowDiff restarted git diff on chatRev bump")
	}
	if !tt.HasText("sample.txt") {
		t.Fatal("diff file list disappeared on chatRev bump")
	}
}

func TestFlowCheckFailurePassedToFixPrompt(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")

	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "repo-check", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 4)
	a.Runner = runner

	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "Fix check command failure", [4]config.AgentRole{role, role, role, role})
	f.CheckCommand = "go test ./..."
	f.Phase = "verify"
	f.State = "revise"
	f.RepairOwner = "back"
	f.Error = "exit status 1\n--- FAIL: TestSample (0.01s)"
	f.Feedback = "Please fix the failing test"

	a.startFlow(f, "fix")
	frameUntil(t, tt, "fix started", func() bool { return len(runner) > 0 || f.State == "failed" })
	if len(runner) == 0 {
		t.Fatalf("fix did not launch: state=%s err=%s", f.State, f.Error)
	}
	turn := <-runner
	if !strings.Contains(turn.req.Prompt, "go test ./...") || !strings.Contains(turn.req.Prompt, "--- FAIL: TestSample") {
		t.Fatalf("fix prompt missing check failure output:\n%s", turn.req.Prompt)
	}
}

func TestFlowPlanPhaseAnalysisPassedToPlannedTasks(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Build search", [4]config.AgentRole{role, role, role, role})
	planThread := &Thread{
		ID:       "plan-th",
		Provider: ProviderCodex,
		Messages: []*Message{
			{ID: "m-plan", Text: "Shared API contract: GET /items returns JSON array"},
		},
	}
	a.Threads = append(a.Threads, planThread)
	f.Steps[flowPlan] = config.FlowStep{ThreadID: planThread.ID, Running: true}
	f.State, f.Phase = "plan", "plan"

	// Complete Phase 1 (plan) without launching real runner (Runner is nil so split fails/stops cleanly after recording ReportID).
	a.flowTurnEnded(planThread, planThread.Messages[0])

	// Simulate Phase 2 (split) reply appended to same thread.
	splitMsg := &Message{ID: "m-split", Text: `{"tasks":[{"id":"ui","title":"Build search input","role":"front","depends_on":[]}]}`}
	planThread.Messages = append(planThread.Messages, splitMsg)
	f.Steps[flowPlan].Running = true
	f.State, f.Phase = "split", "split"
	a.flowTurnEnded(planThread, splitMsg)

	if len(f.Tasks) != 1 {
		t.Fatalf("expected 1 parsed task, got %d", len(f.Tasks))
	}
	prompt := a.flowPrompt(f, firstTask)
	if !strings.Contains(prompt, "Shared API contract: GET /items returns JSON array") {
		t.Fatalf("planned task prompt missing Phase 1 analysis:\n%s", prompt)
	}
	if strings.Contains(prompt, `"tasks":[{"id":"ui"`) {
		t.Fatalf("planned task prompt leaked split JSON:\n%s", prompt)
	}
}

func TestFlowPausedPlanAddDeleteAndProviderValidation(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")

	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "repo-plan", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 8)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex"}

	// Case A: deleting the only remaining unintegrated task in a paused plan must be rejected.
	fDeadlock := a.newFlow(repo, "Wave test", [4]config.AgentRole{role, role, role, role})
	fDeadlock.State, fDeadlock.Phase = "paused", "build"
	fDeadlock.Tasks = []config.FlowTask{
		{ID: "w1", Title: "Wave 1", Role: role, Integrated: true, Step: config.FlowStep{Done: true, ThreadID: "th-w1"}},
		{ID: "w2", Title: "Wave 2", Role: role, DependsOn: []string{"w1"}},
	}
	a.preparePlan(fDeadlock)
	a.flow.removeTask(1)
	if a.savePlan(fDeadlock) {
		t.Fatal("savePlan allowed deleting the last unintegrated task in a paused flow")
	}

	// Case B: empty Provider in edited plan must be rejected.
	fBadRole := a.newFlow(repo, "Provider validation", [4]config.AgentRole{role, role, role, role})
	fBadRole.State = "confirm"
	fBadRole.Tasks = []config.FlowTask{{ID: "t1", Title: "Task", Role: config.AgentRole{}}}
	a.preparePlan(fBadRole)
	if a.savePlan(fBadRole) {
		t.Fatal("savePlan accepted task with empty provider")
	}

	// Case C: adding a new task while paused and resuming it creates its worktree without unpausing task1.
	fAdd := a.newFlow(repo, "Add while paused", [4]config.AgentRole{role, role, role, role})
	fAdd.Parallel = 2
	fAdd.Tasks = []config.FlowTask{{ID: "t1", Title: "First task", Role: role}}
	a.startFlow(fAdd, "build")
	frameUntil(t, tt, "t1 started", func() bool { return len(runner) > 0 || fAdd.State == "failed" })
	if len(runner) == 0 {
		t.Fatalf("initial build failed: %s %s", fAdd.State, fAdd.Error)
	}
	<-runner
	a.pauseFlow(fAdd, "paused")
	if fAdd.State != "paused" || fAdd.Tasks[0].Step.Hold != "paused" {
		t.Fatalf("expected paused flow, got state=%s hold=%s", fAdd.State, fAdd.Tasks[0].Step.Hold)
	}
	a.preparePlan(fAdd)
	a.flow.addTask(fAdd)
	a.flow.plan[1].title.Set("Added task")
	if !a.savePlan(fAdd) {
		t.Fatal("failed to save newly added task while paused")
	}
	a.resumeWorker(fAdd, firstTask+1)
	frameUntil(t, tt, "added task launched", func() bool { return len(runner) > 0 || fAdd.Tasks[1].Step.Hold == "failed" })
	if len(runner) == 0 {
		t.Fatalf("added task failed instead of launching: hold=%s problem=%s", fAdd.Tasks[1].Step.Hold, fAdd.Tasks[1].Step.Problem)
	}
	if fAdd.Tasks[0].Step.Running || fAdd.Tasks[0].Step.Hold != "paused" {
		t.Fatalf("resuming added task unexpectedly unpaused t1: running=%v hold=%s", fAdd.Tasks[0].Step.Running, fAdd.Tasks[0].Step.Hold)
	}
}

func TestFlowCoordinatorInlineApprovalNotDuplicated(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	lead := a.activeThread()
	ap := &ApprovalCard{ID: "coord-ap-1", Headline: "Run coordinator tool", State: ApprovalPending}
	lead.Messages = []*Message{{ID: "coord-m1", Text: "Planning", Approvals: []*ApprovalCard{ap}}}
	f := a.newFlow(a.Repos[0], "Coordinator approval", [4]config.AgentRole{role, role, role, role})
	f.State, f.Phase = "plan", "plan"
	f.Steps[flowPlan] = config.FlowStep{ThreadID: lead.ID, Running: true}

	// Open the same coordinator thread in two split panes simultaneously to test key scoping + dedup.
	a.ToggleSplit()
	a.openThreadInPane(a.Panes[1], lead.ID)
	tt.Frame()

	// Should render cleanly without duplicate-key panic, and each pane should show the approval once (2 panes => 2 total, not 4).
	count := 0
	for _, txt := range tt.Texts() {
		if txt == ap.Headline {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("expected approval headline once per pane (2), got %d", count)
	}
}

func TestFlowSharedCheckoutAndFeedbackAndPreflightSafety(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Orchestration safety", [4]config.AgentRole{role, role, role, role})

	// Shared checkout trees[0]: while test/review/fix is running, Lead must not accept concurrent manual turns.
	f.State, f.Phase = "test", "test"
	f.Steps[flowTest].Running = true
	if canMessageStep(f, flowPlan) {
		t.Fatal("Lead should not be messageable while test is running in shared checkout")
	}
	f.Steps[flowTest].Running = false

	// Feedback is only for repair turns, not plan/worker prompts, and clears after fix completes.
	f.Feedback = "Fix edge case X"
	if strings.Contains(a.flowPrompt(f, flowPlan), "Fix edge case X") {
		t.Fatal("f.Feedback leaked into plan prompt")
	}
	if !strings.Contains(a.flowPrompt(f, flowFix), "Fix edge case X") {
		t.Fatal("f.Feedback missing from fix prompt")
	}
	fixThread := &Thread{ID: "fix-th", Provider: ProviderCodex, Messages: []*Message{{ID: "fix-m", Text: "Fixed"}}}
	a.Threads = append(a.Threads, fixThread)
	f.State, f.Phase = "fix", "fix"
	f.Steps[flowFix] = config.FlowStep{ThreadID: fixThread.ID, Running: true}
	a.flowTurnEnded(fixThread, fixThread.Messages[0])
	if f.Feedback != "" {
		t.Fatalf("f.Feedback was not cleared after fix completed: %q", f.Feedback)
	}

	// Pre-flight validation must not erase Hold/Problem or Done when budget is reached.
	usageThread := &Thread{ID: "usage-th", Provider: ProviderCodex, Messages: []*Message{{ID: "u1", Usage: &MessageUsage{TotalTokens: 20000}}}}
	a.Threads = append(a.Threads, usageThread)
	f2 := a.newFlow(a.Repos[0], "Budget preflight", [4]config.AgentRole{role, role, role, role})
	f2.TokenBudget = 10000
	f2.PastThreads = []string{usageThread.ID}
	f2.State, f2.Phase = "paused", "build"
	f2.Steps[flowFront] = config.FlowStep{Hold: "failed", Problem: "prior error"}
	f2.Steps[flowBack] = config.FlowStep{Done: true}
	a.startFlow(f2, "build")
	if f2.Steps[flowFront].Hold != "failed" || f2.Steps[flowFront].Problem != "prior error" {
		t.Fatalf("startFlow wiped worker Hold/Problem on budget failure: %+v", f2.Steps[flowFront])
	}
	a.resumeWorker(f2, flowBack)
	if !f2.Steps[flowBack].Done {
		t.Fatal("resumeWorker wiped step.Done when budget was already reached")
	}
}

func TestFlowResumeBackgroundRunsPausesUnattached(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	th := &Thread{
		ID:       "bg-th",
		Provider: ProviderCodex,
		Messages: []*Message{{ID: "bg-m", backgroundRun: &config.SavedAgentRun{ID: "run-1"}}},
	}
	a.Threads = append(a.Threads, th)
	f := a.newFlow(a.Repos[0], "Background reconnect", [4]config.AgentRole{role, role, role, role})
	f.State, f.Phase = "build", "build"
	f.Steps[flowFront] = config.FlowStep{ThreadID: th.ID, Running: true}

	// With no background client available, ResumeBackgroundRuns must pause unattached flow steps.
	a.ResumeBackgroundRuns()
	if f.Steps[flowFront].Running || f.State != "paused" {
		t.Fatalf("unattached flow step stayed running: running=%v state=%s", f.Steps[flowFront].Running, f.State)
	}
}

func TestFlowParsingVerdictQuotaAndDedupEvents(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Parsing resilience", [4]config.AgentRole{role, role, role, role})

	// 1. parseTasks handles prose around fenced JSON, trims titles, deduplicates depends_on.
	raw := "Here is the breakdown:\n```json\n{\"tasks\":[{\"id\":\"a\",\"title\":\"  Build API  \",\"role\":\"back\",\"depends_on\":[]},{\"id\":\"b\",\"title\":\"Build UI\",\"role\":\"front\",\"depends_on\":[\"a\",\"a\"]}]}\n```\nLet me know if you want edits."
	tasks, err := a.parseTasks(f, raw)
	if err != nil {
		t.Fatalf("parseTasks failed on prose+fenced JSON: %v", err)
	}
	if tasks[0].Title != "Build API" {
		t.Fatalf("title not trimmed: %q", tasks[0].Title)
	}
	if len(tasks[1].DependsOn) != 1 {
		t.Fatalf("duplicate depends_on not deduplicated: %v", tasks[1].DependsOn)
	}

	// 2. finishQuality handles markdown-wrapped verdict and prose mentioning COVE_PASS.
	f.State, f.Phase = "review", "review"
	a.finishQuality(f, flowReview, "Verified that parser handles COVE_PASS correctly.\n**COVE_PASS**")
	if f.State != "accept" {
		t.Fatalf("expected accept for markdown-wrapped COVE_PASS, got state=%s err=%s", f.State, f.Error)
	}

	// 3. Auto-select sole remaining non-skipped worker in default 2-worker flow.
	fSolo := a.newFlow(a.Repos[0], "Solo worker revise", [4]config.AgentRole{role, role, role, role})
	fSolo.Steps[flowFront].Skipped = true
	fSolo.State, fSolo.Phase = "review", "review"
	a.finishQuality(fSolo, flowReview, "Found bug\n`COVE_REVISE`")
	if fSolo.State != "revise" || fSolo.RepairOwner != "back" {
		t.Fatalf("expected sole remaining worker 'back', got state=%s owner=%q", fSolo.State, fSolo.RepairOwner)
	}

	// 4. Non-quota lastError with prose mentioning rate limit 429 must NOT trigger quota failover.
	fQuota := a.newFlow(a.Repos[0], "Quota false positive", [4]config.AgentRole{role, role, role, role})
	fQuota.Fallback = "claude"
	fQuota.State, fQuota.Phase = "build", "build"
	a.handleTurnFailure(fQuota, flowFront, &Message{Text: "Implementing HTTP 429 rate limit middleware", lastError: "exit status 1"})
	if fQuota.Steps[flowFront].Hold == "quota" || fQuota.Steps[flowFront].Backup != "" {
		t.Fatalf("false-positive quota failover triggered on prose: %+v", fQuota.Steps[flowFront])
	}

	// 5. Non-conflict integration failure still allows worker recovery.
	fInt := a.newFlow(a.Repos[0], "Integrate recovery", [4]config.AgentRole{role, role, role, role})
	fInt.Phase, fInt.State = "integrate", "failed"
	if !editableWorker(fInt, flowFront) {
		t.Fatal("worker should remain editable after non-conflict integration failure")
	}

	// 6. recordFlow deduplicates consecutive summary event right after detailed step event.
	fHist := a.newFlow(a.Repos[0], "History dedup", [4]config.AgentRole{role, role, role, role})
	before := len(fHist.History)
	fHist.State = "plan"
	recordFlow(fHist, "plan", "Plan", "codex")
	a.flowTransition(fHist)
	if len(fHist.History) != before+1 {
		t.Fatalf("expected 1 new history entry, got %d: %+v", len(fHist.History)-before, fHist.History[before:])
	}
}

func TestInboxExcludesCompletedFlowStepsAndPassiveCIWait(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	stepTh := &Thread{ID: "step-done-th", Title: "Finished worker", Provider: ProviderCodex, RepoID: a.Repos[0].ID, Status: StatusReady, Unread: true}
	a.Threads = append(a.Threads, stepTh)
	f := a.newFlow(a.Repos[0], "Flow with finished step", [4]config.AgentRole{role, role, role, role})
	f.State = "integrate"
	f.Steps[flowFront] = config.FlowStep{ThreadID: stepTh.ID, Done: true, Running: false}

	// Passive CI wait flow must not trigger inbox badge or follow-up item.
	fCI := a.newFlow(a.Repos[0], "Passive CI run", [4]config.AgentRole{role, role, role, role})
	fCI.State = "ciWait"

	a.flow.inboxCategory = nil
	a.flow.page = "inbox"
	a.Sync()
	tt.Frame()

	for _, item := range a.inboxItems() {
		if item.thread == stepTh {
			t.Fatal("completed flow step leaked into Inbox as unread chat")
		}
		if item.flow == fCI {
			t.Fatal("passive ciWait flow should not appear in Inbox")
		}
	}
	if flowNeedsAction("ciWait") {
		t.Fatal("flowNeedsAction should be false for passive ciWait")
	}
}

func TestFlowBackFromWorkspaceReturnsToWorkspace(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Inline flow back", [4]config.AgentRole{role, role, role, role})
	a.flow.page = ""
	a.showFlow(f)
	tt.Frame()
	if err := tt.Click(a.t("settings.back")); err != nil {
		t.Fatal(err)
	}
	if a.flow.page != "" {
		t.Fatalf("expected back from workspace-opened flow to return to workspace, got %q", a.flow.page)
	}
}

func TestCommandPaletteAndShortcutsWithFlowPages(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.goFlow("center")
	tt.Frame()

	a.CommandPalette.Query = ""
	items := a.buildCommandPaletteItems()
	hasAgents, hasInbox, hasWorkflows := false, false, false
	var toggleSidebar func()
	for _, it := range items {
		switch it.id {
		case "act-open-agents":
			hasAgents = true
		case "act-open-inbox":
			hasInbox = true
		case "act-open-workflows":
			hasWorkflows = true
		case "act-toggle-sidebar":
			toggleSidebar = it.run
		}
	}
	if !hasAgents || !hasInbox || !hasWorkflows {
		t.Fatalf("command palette missing rail destinations: workflows=%v agents=%v inbox=%v", hasWorkflows, hasAgents, hasInbox)
	}
	if toggleSidebar == nil {
		t.Fatal("missing act-toggle-sidebar")
	}
	toggleSidebar()
	if a.flow.page != "" {
		t.Fatalf("act-toggle-sidebar did not leave flow page: %q", a.flow.page)
	}
}

func TestRemoveRepoAndForgetWorktreeCleanUpFlows(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	repo := Repo{ID: "repo-rm", Name: "removable", Path: t.TempDir(), BaseBranch: "main"}
	a.Repos = append(a.Repos, repo)
	role := config.AgentRole{Provider: "codex"}

	// Team host thread uses WorkspaceQuick + RepoID=="" with Team.RepoID set.
	host := &Thread{ID: "team-host", Title: "Team host", Workspace: WorkspaceQuick, Provider: ProviderCodex, Team: &config.ChatTeam{RepoID: repo.ID, Base: "main"}}
	wt := &Thread{ID: "flow-wt", RepoID: repo.ID, Branch: "task/flow-1", WorktreePath: t.TempDir(), Workspace: WorkspaceWorktree, Provider: ProviderCodex}
	a.Threads = append(a.Threads, host, wt)

	f := a.newFlow(repo, "Repo flow", [4]config.AgentRole{role, role, role, role})
	f.State = "paused"
	f.Steps[flowFront] = config.FlowStep{ThreadID: wt.ID}

	// Forgetting a worktree must clear Step.ThreadID so the flow isn't bricked with a dangling ID.
	a.forgetWorktree(wt.ID)
	if f.Steps[flowFront].ThreadID != "" {
		t.Fatalf("forgetWorktree left dangling step.ThreadID: %q", f.Steps[flowFront].ThreadID)
	}

	// Removing the repo must also remove team host threads and flows owned by that repo.
	a.removeRepo(repo.ID)
	if a.threadByID(host.ID) != nil {
		t.Fatal("removeRepo left orphaned team host thread")
	}
	for _, run := range a.flow.runs {
		if run.RepoID == repo.ID {
			t.Fatal("removeRepo left orphaned flow")
		}
	}
}

func TestQuotaPopoverOpensBesideLeftRail(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	tt.Frame()
	if err := tt.Click(a.t("quota.shortcut")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rect, ok := tt.Find(a.t("quota.title"))
	if !ok {
		t.Fatal("quota popover did not open")
	}
	if rect.X < flowRailWidth {
		t.Fatalf("quota popover overlapped left rail: X=%v < %d", rect.X, flowRailWidth)
	}
}

func TestFlowBoardClearFiltersClearsSearch(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.goFlow("center")
	a.flow.search.Set("needle")
	a.flow.filter = "build"
	bumpSig(a.sig.flowRev)
	tt.Frame()
	if err := tt.Click(a.t("flow.clear")); err != nil {
		t.Fatal(err)
	}
	if a.flow.search.Peek() != "" || a.flow.filter != "" || a.flow.project != "" {
		t.Fatalf("clear filters left stale state: search=%q filter=%q project=%q", a.flow.search.Peek(), a.flow.filter, a.flow.project)
	}
}

func TestFlowDeleteAndCancelledWorktreeCleanup(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	wt := &Thread{ID: "wt-cancel", RepoID: a.Repos[0].ID, Branch: "task/cancel", WorktreePath: t.TempDir(), Workspace: WorkspaceWorktree, Provider: ProviderCodex}
	a.Threads = append(a.Threads, wt)
	f := a.newFlow(a.Repos[0], "Cancelled cleanup run", [4]config.AgentRole{role, role, role, role})
	f.State = "cancelled"
	f.Steps[flowPlan] = config.FlowStep{ThreadID: wt.ID}

	a.goFlow("center")
	a.showFlow(f)
	tt.Frame()
	if err := tt.Click(a.t("flow.tasksView")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(a.t("flow.cleanup")) {
		t.Fatal("cancelled flow should allow worktree cleanup")
	}
	if err := tt.Click(a.t("flow.cleanup")); err != nil {
		t.Fatal(err)
	}
	if !a.ConfirmDelete.Open {
		t.Fatal("cleanup did not open confirm delete modal")
	}
	if a.flow.page != "detail" {
		t.Fatalf("cleanup kicked user away from detail page to %q", a.flow.page)
	}
	a.ConfirmDelete.Open = false
	a.Sync()
	tt.Frame()

	// Delete the cancelled flow (two-step confirm).
	if err := tt.Click(a.t("approval.delete")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(a.t("flow.confirmAction") + " · " + a.t("approval.delete")); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(a.flow.runs, f) {
		t.Fatal("deleteFlow did not remove flow from runs")
	}
	if a.flow.page != "center" {
		t.Fatalf("deleting active detail flow should return to center, got %q", a.flow.page)
	}
}

func TestFlowConsoleChronologicalChatAndCheckpointResults(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	leadTh := &Thread{
		ID: "th-lead-order", RepoID: a.Repos[0].ID, Branch: "task/order", Workspace: WorkspaceWorktree, Provider: ProviderCodex,
		Messages: []*Message{
			{ID: "m1", IsUser: true, Text: "First chronological prompt"},
			{ID: "m2", IsUser: false, Text: "Second chronological reply"},
		},
	}
	fixTh := &Thread{
		ID: "th-fix-files", RepoID: a.Repos[0].ID, Branch: "task/order", Workspace: WorkspaceWorktree, Provider: ProviderCodex,
		Files: []*DiffFile{newDiffFile("fix.go", "pkg/fix.go", "M", "old\n", "new\n")},
	}
	a.Threads = append(a.Threads, leadTh, fixTh)
	f := a.newFlow(a.Repos[0], "Chronological inspector", [4]config.AgentRole{role, role, role, role})
	f.State = "checkpoint"
	f.Phase = "fix"
	f.Reviewed = ""
	f.Steps[flowPlan].ThreadID = leadTh.ID
	f.Steps[flowFix].ThreadID = fixTh.ID

	a.showFlow(f)
	tt.Frame()
	r1, ok1 := tt.Find("First chronological prompt")
	r2, ok2 := tt.Find("Second chronological reply")
	if !ok1 || !ok2 {
		t.Fatalf("messages not rendered in inspector: ok1=%v ok2=%v", ok1, ok2)
	}
	if r1.Y >= r2.Y {
		t.Fatalf("inspector messages are not chronological: first.Y=%v >= second.Y=%v", r1.Y, r2.Y)
	}

	if err := tt.Click(a.t("flow.results")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("pkg/fix.go") {
		t.Fatal("checkpoint results should display uncommitted fix files when f.Reviewed is cleared")
	}
}

func TestFlowGraphBoundedHeight(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Wide parallel run", [4]config.AgentRole{role, role, role, role})
	f.State = "confirm"
	for i := range 12 {
		f.Tasks = append(f.Tasks, config.FlowTask{
			ID:    fmt.Sprintf("t%d", i+1),
			Title: fmt.Sprintf("Task %d", i+1),
			Role:  role,
		})
	}
	a.showFlow(f)
	tt.Frame()
	approveRect, ok := tt.Find(a.t("flow.approve"))
	if !ok {
		t.Fatal("approve button missing")
	}
	// With bounded graph height, the gate footer stays well within the viewport rather than pushed 1500px down.
	if approveRect.Y > 780 {
		t.Fatalf("12-task graph pushed gate footer off-screen: approve.Y=%v", approveRect.Y)
	}
}

func TestTeamFollowUpPersistsRolesAndMultilingualMentions(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderCodex] = true
	a.EnabledAgents[ProviderClaude] = true

	// Multilingual duty matching (zh-Hant, ja, ko).
	for _, tc := range []struct {
		goal string
		slot int
		want string
	}{
		{"請 @Claude 負責後端與 API", flowBack, "claude"},
		{"@Claude フロントエンドを実装して", flowFront, "claude"},
		{"@Claude 리뷰를 진행해 주세요", 3, "claude"},
		{"@Claude 測試這個功能", testerSlot, "claude"},
	} {
		d := teamDraft{goal: tc.goal}
		a.assignMentions(&d)
		var got string
		if tc.slot == testerSlot {
			if d.tester != nil {
				got = d.tester.Provider
			}
		} else {
			got = d.roles[tc.slot].Provider
		}
		if got != tc.want {
			t.Fatalf("assignMentions(%q) slot %d = %q, want %q", tc.goal, tc.slot, got, tc.want)
		}
	}

	// Follow-up round persists updated Roles and Tester back to source.Team.
	codex := config.AgentRole{Provider: "codex"}
	claude := config.AgentRole{Provider: "claude"}
	source := &Thread{
		ID: "team-persist", Title: "Team", Workspace: WorkspaceQuick, Provider: ProviderCodex,
		Team: &config.ChatTeam{RepoID: a.Repos[0].ID, Base: "main", Roles: [4]config.AgentRole{codex, codex, codex, codex}},
	}
	a.Threads = append(a.Threads, source)
	tab := a.activeTab()
	tab.ThreadID = source.ID
	tester := claude
	a.startChatTeam(tab, source, a.Repos[0], teamDraft{
		repo:   a.Repos[0].ID,
		base:   "main",
		goal:   "Second round",
		roles:  [4]config.AgentRole{codex, claude, codex, claude},
		tester: &tester,
	}, false)
	if source.Team.Roles[flowFront].Provider != "claude" || source.Team.Tester == nil || source.Team.Tester.Provider != "claude" {
		t.Fatalf("startChatTeam did not persist updated roles/tester to source.Team: %+v", source.Team)
	}
}

func TestFlowPageToastViewportPosition(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	tt.Frame()
	a.goFlow("center")
	a.toast("Workflow toast notice")
	a.Sync()
	tt.Frame()
	rect, ok := tt.Find("Workflow toast notice")
	if !ok {
		t.Fatal("toast did not render on workflow page")
	}
	// On flow pages, toasts should sit near the top bar rather than workspace's 96px chat offset.
	if rect.Y >= 60 {
		t.Fatalf("toast on flow page used stale workspace vertical offset: Y=%v", rect.Y)
	}
	// tt.Find reports window-space coordinates while currentWinBounds/flowRailWidth are unzoomed DIPs.
	zoom := float32(a.EffectiveFontSize()) / 13.0
	winW := a.currentWinBounds().W * zoom
	railW := float32(flowRailWidth) * zoom
	wantCenter := (railW + winW) / 2
	gotCenter := rect.X + rect.W/2
	if diff := gotCenter - wantCenter; diff < -40 || diff > 40 {
		t.Fatalf("toast on flow page not centered beside left rail: center=%v want~%v", gotCenter, wantCenter)
	}
}

func TestFlowPickerStaysOpenAcrossFlowRevAndEscapeCloses(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.goFlow("center")
	tt.Frame()
	if err := tt.Click(a.t("flow.states")); err != nil {
		t.Fatalf("open state filter picker: %v", err)
	}
	if !a.flowPickerOpen("flow-filter").Peek() {
		t.Fatal("expected state filter picker to be open")
	}
	// Background workflow updates bump flowRev; open pickers must stay open.
	a.flowChanged()
	tt.Frame()
	if !a.flowPickerOpen("flow-filter").Peek() {
		t.Fatal("state filter picker snapped shut on background flowRev")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.flowPickerOpen("flow-filter").Peek() {
		t.Fatal("Escape did not close open flow picker")
	}
}

func TestFlowEscapeNavigationPreservesHiddenWorkspaceEdit(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	tab := a.activeTab()
	tab.edit = &messageEdit{target: &Message{ID: "msg-1"}}
	a.goFlow("center")
	a.flow.search.Set("sample")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.flow.search.Peek() != "" {
		t.Fatalf("Escape should clear board search, got %q", a.flow.search.Peek())
	}
	if tab.edit == nil {
		t.Fatal("Escape on flow page cancelled hidden workspace message edit")
	}
	a.editFlow(nil, nil)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.flow.page != "center" {
		t.Fatalf("Escape on new flow page should return to center, got %q", a.flow.page)
	}
}

func TestLiveNodeStateAndMemberEmptyCopy(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	repo := Repo{ID: "repo-live", Name: "sample", Path: t.TempDir(), BaseBranch: "main"}
	a.Repos = []Repo{repo}
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "Check approval propagation", [4]config.AgentRole{role, role, role, role})
	f.State = "build"
	f.Phase = "build"
	f.Steps[flowPlan].Done = true
	worker := &Thread{
		ID:     "th-worker-auth",
		Status: StatusWaiting,
		Messages: []*Message{{
			ID:        "m-auth",
			Approvals: []*ApprovalCard{{ID: "ap-1", State: ApprovalPending, Headline: "Run tests"}},
		}},
	}
	a.Threads = append(a.Threads, worker)
	f.Steps[flowFront] = config.FlowStep{ThreadID: worker.ID, Running: true}

	if got := a.liveNodeState(f, flowFront); got != "authorize" {
		t.Fatalf("liveNodeState = %q, want authorize", got)
	}
	if got := a.memberEmptyCopy(f, flowPlan); got != a.t("flow.done") {
		t.Fatalf("memberEmptyCopy on completed step without thread = %q, want %q", got, a.t("flow.done"))
	}
	if got := a.memberEmptyCopy(f, flowBack); got != a.t("flow.beforeStart") {
		t.Fatalf("memberEmptyCopy on not-started step = %q, want %q", got, a.t("flow.beforeStart"))
	}
}

func TestFlowStateBadgeSemanticColors(t *testing.T) {
	p := components.NewPalette(false)
	for _, neutral := range []string{"ready", "queuedTask", "skipped", "cancelled", "archived"} {
		if got := flowStateColor(p, neutral); got != p.TextMuted {
			t.Errorf("flowStateColor(%q) = %v, want TextMuted", neutral, got)
		}
		if got := flowStateBg(p, neutral); got != p.SurfaceMuted {
			t.Errorf("flowStateBg(%q) = %v, want SurfaceMuted", neutral, got)
		}
	}
	for _, danger := range []string{"failed", "conflict", "quota", "ciFail"} {
		if got := flowStateColor(p, danger); got != p.Danger {
			t.Errorf("flowStateColor(%q) = %v, want Danger", danger, got)
		}
	}
	if got := flowStateColor(p, "ciPass"); got != p.Success {
		t.Errorf("flowStateColor(ciPass) = %v, want Success", got)
	}
}

func TestFlowListAndFilteredEmptyState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dark   bool
		locale string
	}{
		{"light-zh", false, "zh-Hans"},
		{"dark-zh", true, "zh-Hans"},
		{"light-en", false, "en"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newHeadlessApp(tc.dark, tc.locale)
			defer a.Close()
			a.flow.runs = nil
			a.goFlow("center")
			tt.Frame()
			if err := tt.Click(a.t("flow.list")); err != nil {
				t.Fatalf("switch to list view: %v", err)
			}
			tt.Advance(250 * time.Millisecond)
			if !tt.HasText(a.t("flow.empty")) || !tt.HasText(a.t("flow.startHint")) {
				t.Fatalf("expected centered empty state title and hint in list view")
			}
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "flow-list-empty-"+tc.name+".png"), tt.Image())
			}
			// Verify filtered zero-result state offers Clear filters and restores unfiltered state.
			a.flow.search.Set("nonexistent-workflow")
			tt.Advance(250 * time.Millisecond)
			if !tt.HasText(a.t("flow.clear")) {
				t.Fatalf("expected clear filters action in filtered empty state")
			}
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "flow-filtered-empty-"+tc.name+".png"), tt.Image())
			}
			if err := tt.Click(a.t("flow.clear")); err != nil {
				t.Fatalf("click clear filters: %v", err)
			}
			tt.Frame()
			if a.flow.search.Peek() != "" {
				t.Fatalf("expected search cleared, got %q", a.flow.search.Peek())
			}
		})
	}
}

func TestSettingsNoResultsClearAndFlowEditorNoReposEmptyState(t *testing.T) {
	a, tt := newHeadlessApp(false, "zh-Hans")
	defer a.Close()

	// 1. Settings search no-results empty state offers one-click Clear filters.
	a.OpenSettings()
	a.sig.settingsSearch.Set("no-such-setting-xyz")
	tt.Frame()
	if !tt.HasText(a.t("settings.noResults")) || !tt.HasText(a.t("flow.clear")) {
		t.Fatal("expected settings no-results empty state with clear button")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "settings-empty-zh.png"), tt.Image())
	}
	if err := tt.Click(a.t("flow.clear")); err != nil {
		t.Fatalf("click settings clear search: %v", err)
	}
	tt.Frame()
	if a.sig.settingsSearch.Peek() != "" {
		t.Fatalf("expected settings search cleared, got %q", a.sig.settingsSearch.Peek())
	}
	a.closeSettings()

	// 2. Flow editor with no local Git repos shows a clean centered repo-setup card instead of an unsubmittable form.
	a.Repos = nil
	a.editFlow(nil, nil)
	tt.Frame()
	if !tt.HasText(a.t("flow.repoRequired")) || !tt.HasText(a.t("sidebar.addRepoTitle")) {
		t.Fatal("expected flow editor no-repo empty state")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-editor-norepos-zh.png"), tt.Image())
	}
}

func TestFlowConsoleConversationAutoScrollsToLatest(t *testing.T) {
	a, tt := newHeadlessApp(false, "zh-Hans")
	defer a.Close()
	repo := Repo{ID: "repo-scroll", Name: "sample", Path: t.TempDir(), BaseBranch: "main"}
	a.Repos = []Repo{repo}
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "Verify auto scroll to latest conversation turn", [4]config.AgentRole{role, role, role, role})
	f.State = "confirm"
	f.Phase = "plan"

	msgs := make([]*Message, 0, 15)
	for i := 1; i <= 15; i++ {
		msgs = append(msgs, &Message{
			ID:     fmt.Sprintf("m-%d", i),
			IsUser: i%2 == 1,
			Text:   fmt.Sprintf("Synthetic turn %d: %s", i, strings.Repeat("details ", 18)),
		})
	}
	th := &Thread{ID: "th-lead-scroll", Provider: ProviderCodex, Status: StatusReady, Messages: msgs}
	a.Threads = append(a.Threads, th)
	f.Steps[flowPlan] = config.FlowStep{ThreadID: th.ID, Done: true}

	a.showFlow(f)
	tt.Frame()
	tt.Frame()
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-console-autoscroll-zh.png"), tt.Image())
	}

	// The latest message at the bottom must be scrolled into the visible viewport on open.
	latestRect, ok := tt.Find(msgs[len(msgs)-1].Text)
	if !ok {
		t.Fatal("latest conversation message did not render")
	}
	winH := float32(840)
	if latestRect.Y+latestRect.H > winH+2 || latestRect.Y < 0 {
		t.Fatalf("latest conversation message is outside visible viewport on open: rect=%+v (winH=%v)", latestRect, winH)
	}
	// The oldest message should have scrolled above the visible chat area.
	firstRect, ok := tt.Find(msgs[0].Text)
	if !ok {
		t.Fatal("first conversation message missing")
	}
	if firstRect.Y >= latestRect.Y || firstRect.Y >= 0 {
		t.Fatalf("expected oldest message scrolled above viewport: first=%+v latest=%+v", firstRect, latestRect)
	}

	// Appending a new message while at the bottom must keep following to the newest message.
	nextMsg := &Message{ID: "m-16", IsUser: true, Text: "Synthetic newest streamed reply at bottom"}
	th.Messages = append(th.Messages, nextMsg)
	bumpSig(th.outputRev)
	tt.Frame()
	tt.Frame()
	newestRect, ok := tt.Find(nextMsg.Text)
	if !ok {
		t.Fatal("newly appended message did not render")
	}
	if newestRect.Y+newestRect.H > winH+2 || newestRect.Y < 0 {
		t.Fatalf("newly appended message did not auto-scroll into view: rect=%+v", newestRect)
	}
}

func TestFlowSplitPaneKeyScopingAndThemes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		themeMode int
	}{
		{"light", 1},
		{"dark", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp()
			a.DisableLiveTerminal()
			a.ThemeMode = tc.themeMode
			defer a.Close()
			tt := ui.NewTester(a.View, 1320, 840)
			tt.SetLocale("en")

			repo := Repo{ID: "repo-split", Name: "sample", Path: t.TempDir(), BaseBranch: "main", Branches: []string{"main"}}
			a.Repos = []Repo{repo}
			a.EnabledAgents[ProviderCodex] = true
			a.EnabledAgents[ProviderClaude] = true

			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(repo, "Split pane isolation check", [4]config.AgentRole{role, role, role, role})
			f.Tasks = []config.FlowTask{
				{ID: "ui", Title: "Frontend slice", Role: role, Step: config.FlowStep{Hold: "paused"}},
				{ID: "api", Title: "Backend slice", Role: role, Step: config.FlowStep{Running: true}},
			}
			leadTh := &Thread{
				ID:       "th-lead-split",
				RepoID:   repo.ID,
				Title:    "Coordinator thread",
				Provider: ProviderCodex,
				Status:   StatusReady,
				Messages: []*Message{{ID: "m-lead-1", Text: "Plan ready"}},
			}
			a.Threads = append(a.Threads, leadTh)
			f.Steps[flowPlan] = config.FlowStep{ThreadID: leadTh.ID, Done: true}

			// Open the same coordinator thread in two side-by-side split panes.
			a.openThreadInPane(a.focusedPane(), leadTh.ID)
			a.ToggleSplit()
			if len(a.Panes) < 2 {
				t.Fatalf("expected 2 split panes, got %d", len(a.Panes))
			}
			p0, p1 := a.Panes[0], a.Panes[1]
			a.openThreadInPane(p1, leadTh.ID)
			tab0, tab1 := p0.currentTab(), p1.currentTab()
			if tab0 == nil || tab1 == nil {
				t.Fatal("expected active tabs in both split panes")
			}

			// 1. Merge confirm button must be scoped per pane/tab, not shared globally.
			f.Tasks[0].Step = config.FlowStep{Done: true}
			f.Tasks[1].Step = config.FlowStep{Done: true}
			f.Steps[flowTest].Done = true
			f.Steps[flowReview].Done = true
			f.State, f.Phase = "merge", "review"
			f.Reviewed = "abc12345"
			a.Sync()
			tt.Frame()

			mergeLabel := a.t("flow.localMerge") + " · " + f.Base
			if err := tt.Click(mergeLabel); err != nil {
				t.Fatalf("click local merge in split pane: %v", err)
			}
			tt.Frame()
			if a.isConfirmArmed("merge-" + f.ID) {
				t.Fatal("merge confirm key is not scoped by pane/tab")
			}
			scope0 := p0.ID + "-" + tab0.ID + "-flow-" + f.ID
			scope1 := p1.ID + "-" + tab1.ID + "-flow-" + f.ID
			armed0 := a.isConfirmArmed(scope0 + "-merge-" + f.ID)
			armed1 := a.isConfirmArmed(scope1 + "-merge-" + f.ID)
			if armed0 == armed1 {
				t.Fatalf("expected exactly one split pane merge confirm armed, got pane0=%v pane1=%v", armed0, armed1)
			}

			// 2. Build state with a held worker: reassign picker must be scoped per pane/tab.
			apiTh := &Thread{ID: "th-api-split", RepoID: repo.ID, Title: "Backend worker", Provider: ProviderCodex, Status: StatusRunning}
			a.Threads = append(a.Threads, apiTh)
			f.Steps[flowTest].Done = false
			f.Steps[flowReview].Done = false
			f.Tasks[0].Step = config.FlowStep{Hold: "paused"}
			f.Tasks[1].Step = config.FlowStep{Running: true, ThreadID: apiTh.ID}
			f.State, f.Phase = "build", "build"
			a.flowTransition(f)
			tt.Frame()
			if err := tt.Click(a.t("flow.reassign")); err != nil {
				t.Fatalf("click reassign picker in split pane: %v", err)
			}
			tt.Frame()
			slug := stepSlug(f, firstTask)
			if a.flowPickerOpen("reassign-" + slug + "-hold").Peek() {
				t.Fatal("held worker reassign picker key is not scoped by pane/tab")
			}
			open0 := a.flowPickerOpen("reassign-" + scope0 + "-" + slug + "-hold").Peek()
			open1 := a.flowPickerOpen("reassign-" + scope1 + "-" + slug + "-hold").Peek()
			if open0 == open1 {
				t.Fatalf("expected exactly one split pane reassign picker open, got pane0=%v pane1=%v", open0, open1)
			}
			a.closeFlowPickers()

			// 3. Blank tabs in team mode across both split panes: custom team role editor
			// must scope provider/model pickers by pane.ID and tab.ID.
			b0 := a.openBlankTab(p0)
			b1 := a.openBlankTab(p1)
			a.Sync()
			tt.Frame()
			if err := tt.Click(a.t("team.custom")); err != nil {
				t.Fatalf("open custom team setup: %v", err)
			}
			tt.Frame()
			if err := tt.Click(a.t("flow.roles")); err != nil {
				t.Fatalf("open team role library: %v", err)
			}
			tt.Frame()
			if err := tt.Click(a.t("flow.newRole")); err != nil {
				t.Fatalf("open team new role form: %v", err)
			}
			tt.Frame()
			if err := tt.Click(modelLabelFor(Provider(a.defaultRole().Provider))); err != nil {
				t.Fatalf("open role provider picker in team modal: %v", err)
			}
			tt.Frame()
			if a.flowPickerOpen("role-provider").Peek() {
				t.Fatal("team modal role-provider picker collided with global role-provider key")
			}
			teamKey0 := "team-" + p0.ID + "-" + b0.ID + "-role-provider"
			teamKey1 := "team-" + p1.ID + "-" + b1.ID + "-role-provider"
			if !a.flowPickerOpen(teamKey0).Peek() && !a.flowPickerOpen(teamKey1).Peek() {
				t.Fatalf("expected pane/tab scoped team role-provider picker open (%q or %q)", teamKey0, teamKey1)
			}
			a.closeFlowPickers()

			// 4. Smoke-render flow board, flow editor, flow detail console, and plan editor
			// under both Light and Dark themes.
			a.goFlow("center")
			tt.Frame()
			a.editFlow(nil, nil)
			tt.Frame()
			f.State, f.Phase = "confirm", "plan"
			a.showFlow(f)
			tt.Frame()
			a.editPlan(f)
			tt.Frame()
		})
	}
}
