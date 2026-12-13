package coveui

import (
	"os"
	"path/filepath"
	"testing"

	"cove/internal/config"
)

// TestFlowDarkScreenshots renders the confirmation and delivery pages in Dark
// mode. Theme and flow selection are captured when the view mounts, so each
// page needs its own dark app instance; the Light captures live in
// TestFlowExecution and TestFlowDeliveryGates.
func TestFlowDarkScreenshots(t *testing.T) {
	role := config.AgentRole{Provider: "codex", Name: "Example"}

	a, tt := newHeadlessApp(true, "zh-Hans")
	t.Cleanup(a.Close)
	f := a.newFlow(a.Repos[0], "Sample task", [4]config.AgentRole{role, role, role, role})
	f.State = "confirm"
	f.Tasks = []config.FlowTask{
		{ID: "one", Title: "sample plan", Role: role},
		{ID: "two", Title: "second", Role: role},
		{ID: "three", Title: "dependent", Role: role, DependsOn: []string{"one", "two"}},
	}
	a.showFlow(f)
	tt.Frame()
	if !tt.HasText(a.t("flow.confirm")) || !tt.HasText("three · dependent") {
		t.Fatal("missing confirmation page")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-plan-dark.png"), tt.Image())
	}

	d, dt := newHeadlessApp(true, "zh-Hans")
	t.Cleanup(d.Close)
	repo := &d.Repos[0]
	repo.RemoteHost = "github.com"
	repo.RemoteSlug = "example/sample"
	delivery := d.newFlow(*repo, "example task", [4]config.AgentRole{})
	delivery.State = "merge"
	delivery.Reviewed = "abc"
	delivery.Steps[flowPlan].ThreadID = d.Threads[0].ID
	d.showFlow(delivery)
	dt.Frame()
	if !dt.HasText(d.t("flow.publish")) {
		t.Fatal("missing delivery page")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-delivery-dark.png"), dt.Image())
	}
}
