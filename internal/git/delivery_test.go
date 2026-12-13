package git

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestDeliveryChecks(t *testing.T) {
	d := Delivery{Repo: "example/sample", Tree: Checkout{Branch: "task/fixture"}, Base: "main", SHA: "abc", Number: 42}
	clean := `{"number":42,"baseRefName":"main","headRefName":"task/fixture","headRefOid":"abc","state":"OPEN","mergeStateStatus":"CLEAN","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"}]}`
	for _, tc := range []struct{ from, to, state string }{
		{"", "", "ciPass"},
		{"SUCCESS", "FAILURE", "ciFail"},
		{"COMPLETED", "IN_PROGRESS", "ciWait"},
		{"CLEAN", "BLOCKED", "ciWait"},
		{`[{"status":"COMPLETED","conclusion":"SUCCESS"}]`, "[]", "ciNone"},
		{"abc", "xyz", ""},
		{"main", "other", ""},
		{"OPEN", "MERGED", "merged"},
		{"OPEN", "CLOSED", "ciClosed"},
		{`"state"`, `"isCrossRepository":true,"state"`, ""},
	} {
		raw := strings.Replace(clean, tc.from, tc.to, 1)
		var pr pullStatus
		if err := json.Unmarshal([]byte(raw), &pr); err != nil {
			t.Fatal(err)
		}
		state, err := d.status(pr)
		if state != tc.state || (err != nil) != (tc.state == "") {
			t.Errorf("%s: %s %v", raw, state, err)
		}
	}
	merged := false
	d.gh = func(ctx context.Context, args ...string) (string, error) {
		if args[1] == "merge" {
			if !slices.Contains(args, "--match-head-commit") || !slices.Contains(args, "abc") {
				t.Fatal(args)
			}
			merged = true
			return "", nil
		}
		if merged {
			return strings.Replace(clean, "OPEN", "MERGED", 1), nil
		}
		return clean, nil
	}
	if st, err := d.syncPR(t.Context(), true); err != nil || st != "merged" || !merged {
		t.Fatalf("merge %q %v", st, err)
	}
	merged = false
	d.gh = func(ctx context.Context, args ...string) (string, error) {
		if args[1] == "merge" {
			t.Fatal("merged stale or failing PR")
		}
		return strings.Replace(clean, "SUCCESS", "FAILURE", 1), nil
	}
	if st, _ := d.syncPR(t.Context(), true); st != "ciFail" {
		t.Fatal(st)
	}
}

func TestDeliveryBranchRoundTrip(t *testing.T) {
	ctx := t.Context()
	root := initSyntheticRepo(t)
	bare := t.TempDir()
	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := runGit(ctx, dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	run(bare, "init", "--bare")
	run(root, "remote", "add", "origin", bare)
	run(root, "switch", "-c", "task/sample")
	d := Delivery{Repo: "example/sample", Tree: Checkout{root, "task/sample"}, Base: "main", SHA: HeadSHA(ctx, root), Title: "fixture"}
	list := "[]"
	created := 0
	d.gh = func(ctx context.Context, args ...string) (string, error) {
		if args[1] == "list" {
			return list, nil
		}
		if args[1] != "create" {
			t.Fatal(args)
		}
		created++
		return "https://github.com/example/sample/pull/42", nil
	}
	if err := d.publishBranch(ctx); err != nil || d.Number != 42 || created != 1 {
		t.Fatal(err, d.Number)
	}
	if run(bare, "rev-parse", "refs/heads/task/sample") != d.SHA {
		t.Fatal("wrong first commit")
	}
	list = `[{"number":42,"baseRefName":"main","headRefName":"task/sample","state":"OPEN","headRefOid":"` + d.SHA + `"}]`
	if err := d.publishBranch(ctx); err != nil || created != 1 {
		t.Fatal("duplicate PR", err)
	}
	run(root, "-c", "user.name=Fixture", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "repair")
	old := d.SHA
	d.SHA = HeadSHA(ctx, root)
	if err := d.publishBranch(ctx); err == nil {
		t.Fatal("updated unrelated PR")
	}
	d.Previous = old
	if err := d.publishBranch(ctx); err != nil || created != 1 {
		t.Fatal("update", err)
	}
	if run(bare, "rev-parse", "refs/heads/task/sample") != d.SHA {
		t.Fatal("wrong repair commit")
	}
}

func TestDeliverySkippedChecksAndConflicts(t *testing.T) {
	d := Delivery{Repo: "example/sample", Tree: Checkout{Branch: "task/fixture"}, Base: "main", SHA: "abc", Number: 42, Title: "Sample"}
	skipped := `{"number":42,"baseRefName":"main","headRefName":"task/fixture","headRefOid":"abc","state":"OPEN","mergeStateStatus":"CLEAN","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SKIPPED"},{"status":"COMPLETED","conclusion":"NEUTRAL"}]}`
	var pr pullStatus
	if err := json.Unmarshal([]byte(skipped), &pr); err != nil {
		t.Fatal(err)
	}
	if st, err := d.status(pr); err != nil || st != "ciWait" {
		t.Fatalf("all-skipped clean PR: got (%q, %v), want (ciWait, nil)", st, err)
	}

	dirty := `{"number":42,"baseRefName":"main","headRefName":"task/fixture","headRefOid":"abc","state":"OPEN","mergeStateStatus":"DIRTY","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"}]}`
	pr = pullStatus{}
	if err := json.Unmarshal([]byte(dirty), &pr); err != nil {
		t.Fatal(err)
	}
	if _, err := d.status(pr); err == nil {
		t.Fatal("expected conflict error for DIRTY PR mergeStateStatus")
	}

	ctx := t.Context()
	root := initSyntheticRepo(t)
	bare := t.TempDir()
	_, _ = runGit(ctx, bare, "init", "--bare")
	_, _ = runGit(ctx, root, "remote", "add", "origin", bare)
	_, _ = runGit(ctx, root, "switch", "-c", "task/body-check")
	d2 := Delivery{Repo: "example/sample", Tree: Checkout{root, "task/body-check"}, Base: "main", SHA: HeadSHA(ctx, root), Title: "Sample", Body: "## Summary\nAll good"}
	var gotBody string
	d2.gh = func(ctx context.Context, args ...string) (string, error) {
		if args[1] == "list" {
			return "[]", nil
		}
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--body" {
				gotBody = args[i+1]
			}
		}
		return "https://github.com/example/sample/pull/7", nil
	}
	if err := d2.publishBranch(ctx); err != nil {
		t.Fatal(err)
	}
	if gotBody != "## Summary\nAll good" {
		t.Fatalf("expected PR body to be forwarded, got %q", gotBody)
	}
}
