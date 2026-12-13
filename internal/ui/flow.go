package coveui

import (
	"context"
	"strings"

	"cove/internal/config"

	"github.com/egoist/mygo/ui"
)

const (
	flowPlan = iota
	flowFront
	flowBack
	flowTest
	flowReview
	flowFix
)

const (
	flowPromptBudget   = 28000
	flowDepReportLimit = 10000
	flowDepMinReport   = 64
	flowDepTruncated   = "\n… [truncated] …\n"
	flowDepOmitted     = "[report omitted: prompt budget exceeded]"
)

var flowSteps = [6]string{"plan", "front", "back", "test", "review", "fix"}
var flowRoles = [6]int{0, 1, 2, 0, 3, 2}

const flowDiffCacheLimit = 6

type flowDiffKey struct {
	root, base, reviewed string
}

type flowWorkspace struct {
	cleaning      map[*config.Flow]bool
	initialMember int
	initialTab    int
	// A single user-authorized repair turn, never restored from preferences.
	autoFix         map[*config.Flow]repairGrant
	workerCap       int
	plan            []planRow
	launches        map[*config.FlowStep]*int
	prTitles        map[string]*ui.Signal[string]
	deliveryDrafts  map[*config.Flow]*deliveryDraft
	diffCache       map[flowDiffKey][]*DiffFile
	diffOrder       []flowDiffKey // Least recently used first.
	diffSelected    map[string]*ui.Signal[string]
	check           *ui.Signal[string]
	taskChecks      map[*config.FlowStep]*context.CancelFunc
	checks          map[*config.Flow]context.CancelFunc
	verifyErrors    map[*config.Flow]string
	teams           []config.SavedTeam
	roles           []config.AgentRole
	runs            []*config.Flow
	page            string
	selected        *config.Flow
	detailBack      string
	library         agentLibrary
	inboxCategory   *ui.Signal[int]
	inboxCollapsed  *ui.Signal[bool]
	inboxQuery      *ui.Signal[string]
	agentsCollapsed *ui.Signal[bool]
	boardView       *ui.Signal[int]
	pickers         map[string]*ui.Signal[bool]
	roleForm
	search          *ui.Signal[string]
	inlineRole      bool
	draft           config.Flow
	filter, project string
	list            bool
	closed          bool
	ctx             context.Context
	cancel          context.CancelFunc
}

func (a *App) flowPickerOpen(key string) *ui.Signal[bool] {
	if a.flow.pickers == nil {
		a.flow.pickers = make(map[string]*ui.Signal[bool])
	}
	sig, ok := a.flow.pickers[key]
	if !ok {
		sig = ui.NewSignal(false)
		a.flow.pickers[key] = sig
	}
	return sig
}

func (a *App) closeFlowPickers() bool {
	closed := false
	for _, sig := range a.flow.pickers {
		if sig.Peek() {
			sig.Set(false)
			closed = true
		}
	}
	return closed
}

func (a *App) flowBoardViewSig() *ui.Signal[int] {
	if a.flow.boardView == nil {
		a.flow.boardView = ui.NewSignal(0)
	}
	return a.flow.boardView
}

// Initialize on the UI thread before starting workers so Close always sees the cancel function.
func (a *App) flowCtx() context.Context {
	if a.flow.ctx == nil {
		a.flow.ctx, a.flow.cancel = context.WithCancel(context.Background())
	}
	return a.flow.ctx
}

func (a *App) flowPRTitle(f *config.Flow) *ui.Signal[string] {
	if a.flow.prTitles == nil {
		a.flow.prTitles = make(map[string]*ui.Signal[string])
	}
	sig := a.flow.prTitles[f.ID]
	if sig == nil {
		sig = ui.NewSignal(truncateRunes(strings.Split(f.Goal, "\n")[0], 100))
		a.flow.prTitles[f.ID] = sig
	}
	return sig
}

func (a *App) flowDiffSelected(scope string) *ui.Signal[string] {
	if a.flow.diffSelected == nil {
		a.flow.diffSelected = make(map[string]*ui.Signal[string])
	}
	sig := a.flow.diffSelected[scope]
	if sig == nil {
		sig = ui.NewSignal("")
		a.flow.diffSelected[scope] = sig
	}
	return sig
}

type repairGrant struct {
	head    string
	message *Message
}
