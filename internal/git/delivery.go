package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// DeliveryGuidance reads optional project conventions from the workflow base.
// Worker edits and symlinks must not select files outside that Git tree.
func DeliveryGuidance(ctx context.Context, root, base string, pr bool) string {
	if base == "" {
		return ""
	}
	var out strings.Builder
	addFirst := func(paths ...string) {
		for _, path := range paths {
			text, err := readDiffBlob(ctx, root, base+":"+path)
			if err != nil || strings.TrimSpace(text) == "" || text == "[binary file]" {
				continue
			}
			if runes := []rune(text); len(runes) > 2400 {
				text = string(runes[:2400]) + "…"
			}
			fmt.Fprintf(&out, "\n%s\n%s\n", path, text)
			return
		}
	}
	addFirst("AGENTS.md")
	addFirst("CONTRIBUTING.md", ".github/CONTRIBUTING.md")
	if pr {
		addFirst(".github/PULL_REQUEST_TEMPLATE.md", ".github/pull_request_template.md", "PULL_REQUEST_TEMPLATE.md", "pull_request_template.md", "docs/PULL_REQUEST_TEMPLATE.md", "docs/pull_request_template.md")
	}
	return out.String()
}

// Delivery is a snapshot of what the user authorized on the confirmation screen.
type Delivery struct {
	Root, Repo, Base, SHA, Previous, Title, Body string
	Tree                                         Checkout
	Number                                       int
	gh                                           func(context.Context, ...string) (string, error)
}

type pullStatus struct {
	Number                                                        int
	BaseRefName, HeadRefName, HeadRefOid, State, MergeStateStatus string
	IsCrossRepository, IsDraft                                    bool
	StatusCheckRollup                                             []struct{ Status, Conclusion, State string }
}

const pullFields = "number,baseRefName,headRefName,headRefOid,state,mergeStateStatus,isCrossRepository,isDraft,statusCheckRollup"

func (d Delivery) status(pr pullStatus) (string, error) {
	if pr.Number <= 0 || pr.Number != d.Number || pr.IsCrossRepository || pr.BaseRefName != d.Base || pr.HeadRefName != d.Tree.Branch || pr.HeadRefOid != d.SHA {
		return "", errors.New("PR does not match reviewed branch, commit or base")
	}
	switch pr.State {
	case "MERGED":
		return "merged", nil
	case "CLOSED":
		return "ciClosed", nil
	case "OPEN":
	default:
		return "", errors.New("unknown PR state")
	}
	if pr.MergeStateStatus == "DIRTY" {
		return "", errors.New("PR has merge conflicts with base branch")
	}
	if len(pr.StatusCheckRollup) == 0 {
		return "ciNone", nil
	}
	ready := !pr.IsDraft && pr.MergeStateStatus == "CLEAN"
	passed := false
	for _, check := range pr.StatusCheckRollup {
		result := check.State
		if check.Status != "" {
			if check.Status != "COMPLETED" {
				ready = false
				continue
			}
			result = check.Conclusion
		}
		switch result {
		case "SUCCESS":
			passed = true
		case "NEUTRAL", "SKIPPED":
		case "FAILURE", "CANCELLED", "TIMED_OUT", "ERROR", "ACTION_REQUIRED", "STARTUP_FAILURE":
			return "ciFail", nil
		default:
			ready = false
		}
	}
	if ready && passed {
		return "ciPass", nil
	}
	return "ciWait", nil
}

func (d Delivery) command(ctx context.Context, args ...string) (string, error) {
	cmd := backgroundCommand(ctx, "gh", append(args, "--repo", "github.com/"+d.Repo)...)
	cmd.Dir = d.Tree.Path
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	if err != nil {
		sub := "command"
		if len(args) > 1 {
			sub = args[1]
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if detail := strings.TrimSpace(string(ee.Stderr)); detail != "" {
				return "", fmt.Errorf("gh pr %s: %s", sub, detail)
			}
		}
		return "", fmt.Errorf("gh pr %s: %w", sub, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (d Delivery) syncPR(ctx context.Context, merge bool) (string, error) {
	id := strconv.Itoa(d.Number)
	raw, err := d.gh(ctx, "pr", "view", id, "--json", pullFields)
	if err != nil {
		return "", err
	}
	var pr pullStatus
	if err = json.Unmarshal([]byte(raw), &pr); err != nil {
		return "", err
	}
	state, err := d.status(pr)
	if !merge || err != nil || state != "ciPass" {
		return state, err
	}
	// A green badge may be stale by the time the user clicks. Pin the server
	// operation too, then read back whether it actually merged or entered a queue.
	if _, err = d.gh(ctx, "pr", "merge", id, "--merge", "--match-head-commit", d.SHA); err != nil {
		return "", err
	}
	return d.syncPR(ctx, false)
}

func (d *Delivery) publish(ctx context.Context) error {
	remotes, err := runGit(ctx, d.Tree.Path, "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return err
	}
	host, slug := ParseGitRemote(remotes)
	if host != "github.com" || strings.Contains(strings.TrimSpace(remotes), "\n") || !strings.EqualFold(slug, d.Repo) {
		return errors.New("origin push destination changed")
	}
	return d.publishBranch(ctx)
}

func (d *Delivery) publishBranch(ctx context.Context) error {
	raw, err := d.gh(ctx, "pr", "list", "--state", "open", "--base", d.Base, "--head", d.Tree.Branch, "--json", pullFields)
	if err != nil {
		return err
	}
	var existing []pullStatus
	if err = json.Unmarshal([]byte(raw), &existing); err != nil {
		return err
	}
	if len(existing) > 1 {
		return errors.New("ambiguous PR")
	}
	if len(existing) == 1 {
		pr := existing[0]
		if d.Number == 0 {
			d.Number = pr.Number
		}
		if pr.HeadRefOid == d.SHA {
			_, err = d.status(pr)
			return err
		}
		// A repair may advance only the PR we tracked before this review.
		previous := *d
		previous.SHA = d.Previous
		if d.Previous == "" || pr.State != "OPEN" {
			return errors.New("unexpected remote head")
		}
		if _, err = previous.status(pr); err != nil {
			return err
		}
	} else if d.Number != 0 {
		return errors.New("original PR is no longer open")
	}
	// Push exactly the verified object even if another process switches branches.
	if _, err = runGit(ctx, d.Tree.Path, "push", "--no-follow-tags", "origin", d.SHA+":refs/heads/"+d.Tree.Branch); err != nil {
		return err
	}
	if d.Number != 0 {
		return nil
	}
	link, err := d.gh(ctx, "pr", "create", "--base", d.Base, "--head", d.Tree.Branch, "--title", d.Title, "--body", d.Body)
	if err != nil {
		return err
	}
	_, number, ok := strings.Cut(link, "/pull/")
	if !ok {
		return errors.New("unexpected PR URL")
	}
	d.Number, err = strconv.Atoi(number)
	return err
}

func (d Delivery) Run(ctx context.Context, action string) (int, string, error) {
	if !githubSlug.MatchString(d.Repo) || d.SHA == "" || d.Base == d.Tree.Branch || !strings.HasPrefix(d.Tree.Branch, "task/") {
		return 0, "", errors.New("invalid delivery target")
	}
	if err := d.Tree.Validate(ctx, d.Root); err != nil {
		return 0, "", err
	}
	rev, err := d.Tree.CleanHead(ctx)
	if err != nil {
		return 0, "", err
	}
	if rev != d.SHA {
		return 0, "", errors.New("reviewed commit changed")
	}
	d.gh = d.command
	switch action {
	case "publish":
		if err = d.publish(ctx); err != nil {
			return 0, "", err
		}
	case "refresh", "mergePR":
		if d.Number <= 0 {
			return 0, "", errors.New("missing PR number")
		}
	default:
		return 0, "", errors.New("unknown delivery action")
	}
	state, err := d.syncPR(ctx, action == "mergePR")
	return d.Number, state, err
}
