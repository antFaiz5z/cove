package coveui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/config"
	"cove/internal/core"
	"cove/internal/git"
)

func TestFlowErrorSummary(t *testing.T) {
	for _, locale := range []string{"en", "zh-Hans"} {
		t.Run(locale, func(t *testing.T) {
			a, _ := newHeadlessApp(false, locale)
			t.Cleanup(a.Close)

			if summary, detail := a.flowErrorSummary(nil); summary != "" || detail != "" {
				t.Fatalf("nil error: got (%q, %q), want empty", summary, detail)
			}

			cases := []struct {
				name       string
				err        error
				wantKey    string
				wantDetail string
			}{
				{
					name:       "integration conflict sentinel",
					err:        fmt.Errorf("%w: CONFLICT (content): Merge conflict in app.go", git.ErrIntegrationConflict),
					wantKey:    "flow.error.conflict",
					wantDetail: "CONFLICT (content): Merge conflict in app.go",
				},
				{
					name:       "worktree busy sentinel",
					err:        fmt.Errorf("prepare: %w", core.ErrWorktreeBusy),
					wantKey:    "flow.error.worktreeBusy",
					wantDetail: "worktree is busy",
				},
				{
					name:       "worktree lock contention",
					err:        errors.New("fatal: Unable to create '/repo/.git/index.lock': File exists. Another git process seems to be running"),
					wantKey:    "flow.error.worktreeBusy",
					wantDetail: "index.lock",
				},
				{
					name:       "worktree dirty sentinel",
					err:        git.ErrWorktreeDirty,
					wantKey:    "flow.error.worktreeDirty",
					wantDetail: git.ErrWorktreeDirty.Error(),
				},
				{
					name:       "uncommitted changes",
					err:        errors.New("uncommitted changes: /tmp/wt-sample"),
					wantKey:    "flow.error.worktreeDirty",
					wantDetail: "uncommitted changes: /tmp/wt-sample",
				},
				{
					name:       "unstaged integration changes",
					err:        errors.New("unstaged changes in integration worktree: pkg/a.go"),
					wantKey:    "flow.error.worktreeDirty",
					wantDetail: "unstaged changes in integration worktree: pkg/a.go",
				},
				{
					name:       "reviewed commit changed",
					err:        errors.New("reviewed commit changed"),
					wantKey:    "flow.error.reviewedChanged",
					wantDetail: "reviewed commit changed",
				},
				{
					name:       "base branch diverged",
					err:        errors.New("base branch has diverged"),
					wantKey:    "flow.error.baseDiverged",
					wantDetail: "base branch has diverged",
				},
				{
					name:       "pr mismatch",
					err:        errors.New("PR does not match reviewed branch, commit or base"),
					wantKey:    "flow.error.prMismatch",
					wantDetail: "PR does not match reviewed branch, commit or base",
				},
				{
					name:       "pr closed",
					err:        errors.New("original PR is no longer open"),
					wantKey:    "flow.error.prMismatch",
					wantDetail: "original PR is no longer open",
				},
				{
					name:       "github cli failure",
					err:        errors.New("gh pr create: To get started with GitHub CLI, please run: gh auth login"),
					wantKey:    "flow.error.githubUnavailable",
					wantDetail: "gh auth login",
				},
				{
					name:       "github cli missing",
					err:        fmt.Errorf("gh pr view: %w", exec.ErrNotFound),
					wantKey:    "flow.error.githubUnavailable",
					wantDetail: "gh pr view",
				},
				{
					name:       "incomplete github response",
					err:        errors.New("incomplete GitHub response"),
					wantKey:    "flow.error.githubUnavailable",
					wantDetail: "incomplete GitHub response",
				},
				{
					name:       "git unavailable sentinel",
					err:        fmt.Errorf("%w: xcrun failed", git.ErrGitUnavailable),
					wantKey:    "flow.error.gitUnavailable",
					wantDetail: "xcrun failed",
				},
				{
					name:       "not git repo sentinel",
					err:        fmt.Errorf("%w: /tmp/plain", git.ErrNotGitRepo),
					wantKey:    "flow.error.checkoutInvalid",
					wantDetail: "/tmp/plain",
				},
				{
					name:       "expected branch mismatch",
					err:        errors.New("expected branch task/demo in /tmp/wt"),
					wantKey:    "flow.error.checkoutInvalid",
					wantDetail: "expected branch task/demo in /tmp/wt",
				},
				{
					name:       "deadline exceeded sentinel",
					err:        fmt.Errorf("gh pr view: %w", context.DeadlineExceeded),
					wantKey:    "flow.error.timeout",
					wantDetail: context.DeadlineExceeded.Error(),
				},
				{
					name:       "unknown error fallback",
					err:        errors.New("fatal: unexpected synthetic failure 0x42"),
					wantKey:    "flow.error.unknown",
					wantDetail: "fatal: unexpected synthetic failure 0x42",
				},
			}

			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					summary, detail := a.flowErrorSummary(tc.err)
					wantSummary := a.t(tc.wantKey)
					if summary != wantSummary {
						t.Errorf("summary = %q, want %q (key %s)", summary, wantSummary, tc.wantKey)
					}
					if !strings.Contains(detail, tc.wantDetail) {
						t.Errorf("detail = %q, want substring %q", detail, tc.wantDetail)
					}
					if detail != strings.TrimSpace(tc.err.Error()) {
						t.Errorf("detail = %q, want full original error %q", detail, strings.TrimSpace(tc.err.Error()))
					}
				})
			}

			// Already-localized Cove flow messages keep their exact copy without redundant raw details.
			localized := a.t("flow.resolutionChanged")
			summary, detail := a.flowErrorSummary(errors.New(localized))
			if summary != localized || detail != "" {
				t.Errorf("localized message: got (%q, %q), want (%q, \"\")", summary, detail, localized)
			}
		})
	}
}

func TestFlowConflictPanelLocalizedError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dark   bool
		locale string
	}{
		{"light-en", false, "en"},
		{"dark-zh", true, "zh-Hans"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "config", "user.name", "Example")
			runSyntheticGit(t, root, "config", "user.email", "dev@example.test")
			runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")

			a, tt := newHeadlessApp(tc.dark, tc.locale)
			t.Cleanup(a.Close)
			repo := Repo{ID: "repo-err-1", Name: "sample", Path: root, BaseBranch: "main"}
			a.Repos = []Repo{repo}

			// Put an uncommitted file in the target checkout so InspectMerge returns a raw
			// "uncommitted changes: <root>" error, and attach an unknown raw stderr to f.Error.
			if err := os.WriteFile(filepath.Join(root, "dirty.txt"), []byte("local edit\n"), 0600); err != nil {
				t.Fatal(err)
			}
			rawFlowErr := "fatal: synthetic stderr marker 99182"
			role := config.AgentRole{Provider: "codex", Name: "Example"}
			f := a.newFlow(repo, "Verify localized conflict panel errors", [4]config.AgentRole{role, role, role, role})
			f.State = "conflict"
			f.Phase = "integrate"
			f.Error = rawFlowErr
			th := &Thread{ID: "th-int-1", RepoID: repo.ID, WorktreePath: root, Branch: "main", Provider: ProviderCodex}
			a.Threads = append(a.Threads, th)
			f.Steps[flowPlan].ThreadID = th.ID

			a.showFlow(f)
			wantInspectSummary := a.t("flow.error.worktreeDirty")
			wantFlowSummary := a.t("flow.error.unknown")
			frameUntil(t, tt, "localized conflict error", func() bool {
				return tt.HasText(wantInspectSummary)
			})

			if !tt.HasText(wantFlowSummary) {
				t.Fatalf("expected localized fallback summary %q in conflict panel, texts=%v", wantFlowSummary, tt.Texts())
			}
			// Raw git stderr must stay tucked into tooltip / collapsed details by default.
			if tt.HasText("uncommitted changes:") {
				t.Fatalf("raw git inspect error should not be expanded by default")
			}
			if tt.HasText(rawFlowErr) {
				t.Fatalf("raw f.Error %q should not be expanded by default", rawFlowErr)
			}
			// f.Error must remain untouched for persistence and diagnostics.
			if f.Error != rawFlowErr {
				t.Fatalf("f.Error mutated: got %q, want %q", f.Error, rawFlowErr)
			}

			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "flow-conflict-error-"+tc.name+".png"), tt.Image())
			}

			// Expanding details reveals the raw stderr output.
			if err := tt.Click(a.t("flow.error.details")); err != nil {
				t.Fatalf("click error details toggle: %v", err)
			}
			if !tt.HasText("uncommitted changes:") {
				t.Fatalf("expected raw git error detail after expanding toggle, texts=%v", tt.Texts())
			}
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "flow-conflict-error-expanded-"+tc.name+".png"), tt.Image())
			}
		})
	}
}
