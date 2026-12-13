package coveui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"cove/internal/agent"
	"cove/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestAgentsNavigation(t *testing.T) {
	for _, tc := range []struct {
		locale string
		dark   bool
	}{{"zh-Hans", true}, {"en", false}} {
		t.Run(tc.locale, func(t *testing.T) {
			a, tt := newHeadlessApp(tc.dark, tc.locale)
			defer a.Close()
			a.PrefsPath = filepath.Join(t.TempDir(), "prefs.json")
			a.EnabledAgents[ProviderCodex] = true
			a.EnabledAgents[ProviderClaude] = true
			a.DefaultModels[ProviderCodex] = "sample-model"
			a.CLIStatus = map[agent.Provider]agent.CLIStatus{"codex": {Installed: true}, "claude": {Installed: true}, "opencode": {}}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			shot := func(key string) {
				if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
					tt.Advance(300 * time.Millisecond)
					savePNG(t, filepath.Join(dir, "agents-"+tc.locale+"-"+key+".png"), tt.Image())
				}
			}
			click("Agents")
			click("Codex CLI")
			toggle := a.tf("settings.agents.toggle", map[string]any{"agent": "Codex"})
			click(toggle)
			if a.EnabledAgents[ProviderCodex] {
				t.Fatal("toggle did not update the agent preference")
			}
			click(toggle)
			click(a.t("flow.newRole"))
			if a.flow.role.Provider != "codex" || a.flow.model.Peek() != "sample-model" {
				t.Fatal("new role did not inherit the selected agent")
			}
			a.flow.name.Set("Sample reviewer")
			a.flow.prompt.Set("Review sample docs")
			tt.Frame()
			click(a.t("flow.saveRole"))
			if !tt.HasText("Sample reviewer") || !tt.HasText(a.t("chat.tuiNewSession")) {
				t.Fatal("missing provider role after save")
			}
			shot("provider")
			click(a.t("flow.roles"))
			click("Sample reviewer")
			if !tt.HasText("Review sample docs") {
				t.Fatal("missing role instructions")
			}
			shot("roles")
			click(a.t("agents.team"))
			if !tt.HasText(a.t("flow.empty")) {
				t.Fatal("expected empty team")
			}
			shot("empty")
			role := a.flow.roles[0]
			other := config.AgentRole{Provider: "claude"}
			f := a.newFlow(a.Repos[0], "Sample integration", [4]config.AgentRole{other, role, other, role})
			a.newFlow(a.Repos[0], "Another sample", [4]config.AgentRole{other, other, other, other})
			a.flowChanged()
			tt.Frame()
			click("Sample integration")
			if !tt.HasText("Sample reviewer") {
				t.Fatal("missing assigned role")
			}
			shot("team")
			click(a.t("agents.edit"))
			click("Claude Code")
			click("Sample reviewer · Codex CLI")
			if f.Roles[0].ID != role.ID || !tt.HasText(a.t("agents.done")) {
				t.Fatal("team editor must stay open after updating an assignment")
			}
			shot("edit")
			click(a.t("agents.done"))
			click(a.t("agents.open"))
			if a.flow.selected != f || a.flow.page != "detail" {
				t.Fatal("wrong workflow")
			}
			click(a.t("settings.back"))
			if !tt.HasText("Sample reviewer") || !tt.HasText(a.t("agents.open")) {
				t.Fatal("lost team on return")
			}
			tt.Resize(880, 580)
			shot("compact")
			// Click the Agents segmented tab (disambiguating from the left rail's Agents button).
			rolesRect, ok := tt.Find(a.t("flow.roles"))
			if !ok {
				t.Fatal("missing Roles tab")
			}
			tt.ClickAt(ui.Point{X: rolesRect.X - rolesRect.W/2, Y: rolesRect.Y + rolesRect.H/2})
			tt.Frame()
			click(a.t("chat.tuiNewSession"))
			if a.flow.page != "" || a.activeTab().NewProvider != ProviderCodex || a.activeTab().NewModelID != "sample-model" {
				t.Fatal("wrong new chat")
			}
		})
	}
}

func TestAgentsPlannedTeam(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Sample flow", [4]config.AgentRole{role, role, role, role})
	f.State = "paused"
	th := a.Threads[1]
	f.Tasks = []config.FlowTask{{ID: "fixture", Title: "Mock task", Role: config.AgentRole{Name: "Fixture author", Provider: "claude"}, Step: config.FlowStep{Running: true, ThreadID: th.ID}}}
	a.goFlow("agents")
	tt.Frame()
	if err := tt.Click(a.t("agents.team")); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("fixture · Mock task") || !tt.HasText("Fixture author") || tt.HasText(a.t("agents.edit")) {
		t.Fatal("running planned task must be shown read-only")
	}
	if err := tt.Click(a.t("flow.session")); err != nil {
		t.Fatal(err)
	}
	if a.flow.page != "" || a.activeThread() != th {
		t.Fatal("wrong team member session")
	}
}

func TestAgentsPresetWithoutCLI(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents = map[Provider]bool{}
	a.goFlow("agents")
	tt.Frame()
	for _, label := range []string{a.t("flow.roles"), a.t("flow.front"), a.t("flow.copyRole")} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if a.flow.role.Name != a.t("flow.front") || a.flow.prompt.Peek() != a.t("flow.instruction.front") || a.flow.role.ID != "" {
		t.Fatal("preset must keep its instructions without installed agents")
	}
}
