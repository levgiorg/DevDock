package ui

import (
	"fmt"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/levgiorg/DevDock/linux/internal/prefs"
)

// Page identifies the active screen inside the tray window.
type Page int

const (
	PageServers Page = iota
	PageDetail
	PageHistory
	PageSessions
	PageSettings
)

type selectionMode int

const (
	modeNone selectionMode = iota
	modeCleanUp
	modePauseMany
)

// Actions bridges UI interactions to the tray controller.
type Actions struct {
	OnRefresh        func()
	OnQuit           func()
	OnOpenURL        func(url string)
	OnOpenDir        func(path string)
	OnCopy           func(text, label string)
	OnStopServer     func(srv ServerRow)
	OnRestartServer  func(srv ServerRow)
	OnTogglePause    func(srv ServerRow)
	OnStartContainer func(srv ServerRow)
	OnStopSection    func(sec ServerSection)
	OnSaveConfig     func(cfg prefs.Config)
	OnSetAutostart   func(enabled bool)
	OnInstallWtp     func()
	OnUninstallWtp   func()
	OnClearBanner    func()
}

// View holds interactive widget state for the DevDock Linux tray window.
type View struct {
	shaper  *text.Shaper
	actions Actions

	page        Page
	detailPort  int
	sort        ServerSort
	cpuShowsAll bool
	selMode     selectionMode
	selected    map[int]string
	heldOrder   []int
	hoveredPort int
	settingsTab settingsTab

	detailInfoExpanded bool
	detailProcExpanded bool
	pendingConfirm     *ConfirmRequest

	list         widget.List
	detailList   widget.List
	historyList  widget.List
	sessionsList widget.List
	settingsList widget.List

	backBtn          widget.Clickable
	cpuToggleBtn     widget.Clickable
	sortBtn          widget.Clickable
	cleanUpBtn       widget.Clickable
	pauseManyBtn     widget.Clickable
	sessionsBtn      widget.Clickable
	historyBtn       widget.Clickable
	settingsBtn      widget.Clickable
	modeCancelBtn    widget.Clickable
	modeApplyBtn     widget.Clickable
	bannerDismissBtn widget.Clickable
	confirmCancelBtn widget.Clickable
	confirmApplyBtn  widget.Clickable

	detailRestartBtn  widget.Clickable
	detailPauseBtn    widget.Clickable
	detailStopBtn     widget.Clickable
	detailInfoBtn     widget.Clickable
	detailProcBtn     widget.Clickable
	detailOpenBtn     widget.Clickable
	detailEditorBtn   widget.Clickable
	detailCopyURLBtn  widget.Clickable
	detailCopyMetaBtn widget.Clickable

	tabGeneralBtn      widget.Clickable
	tabAlertsBtn       widget.Clickable
	tabCleanUpBtn      widget.Clickable
	tabIntegrationsBtn widget.Clickable
	setAutostartBtn    widget.Clickable
	setWtpBtn          widget.Clickable
	setScanBtn         widget.Clickable
	setEditorBtn       widget.Clickable
	setNotifyBtn       widget.Clickable
	setThreshMinusBtn  widget.Clickable
	setThreshPlusBtn   widget.Clickable
	setLeakBtn         widget.Clickable
	setSnoozeBtn       widget.Clickable
	setStartStopBtn    widget.Clickable
	setCleanModeBtn    widget.Clickable
	setCleanNotifyBtn  widget.Clickable
	setWorktreeBtn     widget.Clickable
	setIdleHoursBtn    widget.Clickable
	setRunningDaysBtn  widget.Clickable
	setForceQuitBtn    widget.Clickable
	setPortPresetBtn   widget.Clickable
	setClaudeBtn       widget.Clickable
	setCodexBtn        widget.Clickable
	setBranchesBtn     widget.Clickable
	setPrefixesBtn     widget.Clickable
	setContainersBtn   widget.Clickable

	rowBtns map[string]*widget.Clickable
}

// NewView constructs a View using shaper and action callbacks.
func NewView(shaper *text.Shaper, actions Actions) *View {
	v := &View{
		shaper:   shaper,
		actions:  actions,
		sort:     SortPort,
		selected: map[int]string{},
		rowBtns:  map[string]*widget.Clickable{},
	}
	v.list.Axis = layout.Vertical
	v.detailList.Axis = layout.Vertical
	v.historyList.Axis = layout.Vertical
	v.sessionsList.Axis = layout.Vertical
	v.settingsList.Axis = layout.Vertical
	return v
}

// SetPage selects the active page (used for notification deep links and snapshot capture).
func (v *View) SetPage(page Page, detailPort int) {
	v.pendingConfirm = nil
	v.page = page
	v.detailPort = detailPort
}

// PromptStop opens the stop confirmation modal for srv.
func (v *View) PromptStop(srv ServerRow) {
	v.requestStop(srv, false)
}

func (v *View) rowActionBtn(key string) *widget.Clickable {
	btn, ok := v.rowBtns[key]
	if !ok {
		btn = &widget.Clickable{}
		v.rowBtns[key] = btn
	}
	return btn
}

// Layout draws the active DevDock page and any active confirmation modal into gtx.
func (v *View) Layout(gtx layout.Context, state Snapshot) layout.Dimensions {
	paint.Fill(gtx.Ops, colorWindowBg)

	bannerText := state.ActionNotice
	bannerErr := false
	if state.ActionError != "" {
		bannerText = state.ActionError
		bannerErr = true
	}

	content := func(gtx layout.Context) layout.Dimensions {
		pageLayout := func(gtx layout.Context) layout.Dimensions {
			switch v.page {
			case PageDetail:
				return v.layoutDetailPage(gtx, state, v.detailPort)
			case PageHistory:
				return v.layoutHistoryPage(gtx, state)
			case PageSessions:
				return v.layoutSessionsPage(gtx, state)
			case PageSettings:
				return v.layoutSettingsPage(gtx, state)
			default:
				return v.layoutServersPage(gtx, state)
			}
		}
		if bannerText == "" {
			return pageLayout(gtx)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.layoutBanner(gtx, bannerText, bannerErr, &v.bannerDismissBtn, v.actions.OnClearBanner)
			}),
			layout.Flexed(1, pageLayout),
		)
	}

	if v.pendingConfirm == nil {
		return content(gtx)
	}
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return content(gtx.Disabled())
		}),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return v.layoutConfirmModal(gtx, v.pendingConfirm)
		}),
	)
}

func (v *View) requestStop(srv ServerRow, backOnStop bool) {
	v.pendingConfirm = confirmForServer("Stop", srv, func() {
		if v.actions.OnStopServer != nil {
			v.actions.OnStopServer(srv)
		}
		if backOnStop {
			v.page = PageServers
		}
	})
}

func (v *View) requestRestart(srv ServerRow) {
	v.pendingConfirm = confirmForServer("Restart", srv, func() {
		if v.actions.OnRestartServer != nil {
			v.actions.OnRestartServer(srv)
		}
	})
}

func (v *View) requestTogglePause(srv ServerRow) {
	verb := "Pause"
	if srv.Paused {
		verb = "Resume"
	}
	v.pendingConfirm = confirmForServer(verb, srv, func() {
		if v.actions.OnTogglePause != nil {
			v.actions.OnTogglePause(srv)
		}
	})
}

func (v *View) requestStart(srv ServerRow) {
	v.pendingConfirm = confirmForServer("Start", srv, func() {
		if v.actions.OnStartContainer != nil {
			v.actions.OnStartContainer(srv)
		}
	})
}

func (v *View) requestStopSection(sec ServerSection) {
	var names []string
	for _, s := range sec.Servers {
		if s.ContainerRun {
			names = append(names, fmt.Sprintf(":%d %s", s.Port, s.ContainerName))
		}
	}
	if len(names) == 0 {
		return
	}
	v.pendingConfirm = &ConfirmRequest{
		Title:       fmt.Sprintf("Stop all in %s?", sec.Title),
		Detail:      strings.Join(names, ", ") + "\nEvery running container in this group will be stopped.",
		ConfirmText: "Stop all",
		Destructive: true,
		Run: func() {
			if v.actions.OnStopSection != nil {
				v.actions.OnStopSection(sec)
			}
		},
	}
}

func findServerByPort(servers []ServerRow, port int) (ServerRow, bool) {
	for _, s := range servers {
		if s.Port == port {
			return s, true
		}
	}
	return ServerRow{}, false
}
