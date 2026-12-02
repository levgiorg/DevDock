package ui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/levgiorg/DevDock/linux/internal/prefs"
)

type settingsTab int

const (
	tabGeneral settingsTab = iota
	tabAlerts
	tabCleanUp
	tabIntegrations
)

func (v *View) layoutSettingsPage(gtx layout.Context, state Snapshot) layout.Dimensions {
	if v.tabGeneralBtn.Clicked(gtx) {
		v.settingsTab = tabGeneral
	}
	if v.tabAlertsBtn.Clicked(gtx) {
		v.settingsTab = tabAlerts
	}
	if v.tabCleanUpBtn.Clicked(gtx) {
		v.settingsTab = tabCleanUp
	}
	if v.tabIntegrationsBtn.Clicked(gtx) {
		v.settingsTab = tabIntegrations
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.layoutPageHeader(gtx, "Settings", &v.backBtn, func() { v.page = PageServers })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 10, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Spacing: layout.SpaceEvenly}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutPillButton(gtx, v.shaper, &v.tabGeneralBtn, "General", tabKind(v.settingsTab == tabGeneral), false)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutPillButton(gtx, v.shaper, &v.tabAlertsBtn, "Alerts", tabKind(v.settingsTab == tabAlerts), false)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutPillButton(gtx, v.shaper, &v.tabCleanUpBtn, "Clean up", tabKind(v.settingsTab == tabCleanUp), false)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutPillButton(gtx, v.shaper, &v.tabIntegrationsBtn, "Tools", tabKind(v.settingsTab == tabIntegrations), false)
					}),
				)
			})
		}),
		layout.Rigid(layoutDivider),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return v.settingsList.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return layout.Inset{Top: 12, Bottom: 16, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					switch v.settingsTab {
					case tabAlerts:
						return v.layoutAlertsSettings(gtx, state.Config)
					case tabCleanUp:
						return v.layoutCleanUpSettings(gtx, state.Config)
					case tabIntegrations:
						return v.layoutIntegrationsSettings(gtx, state.Config)
					default:
						return v.layoutGeneralSettings(gtx, state)
					}
				})
			})
		}),
	)
}

func tabKind(active bool) pillKind {
	if active {
		return pillPrimary
	}
	return pillSecondary
}

func (v *View) layoutGeneralSettings(gtx layout.Context, state Snapshot) layout.Dimensions {
	cfg := state.Config
	if v.setAutostartBtn.Clicked(gtx) && v.actions.OnSetAutostart != nil {
		v.actions.OnSetAutostart(!state.AutostartEnabled)
	}
	if v.setWtpBtn.Clicked(gtx) {
		if state.WtpStatus == prefs.WtpInstalled && v.actions.OnUninstallWtp != nil {
			v.actions.OnUninstallWtp()
		} else if state.WtpStatus == prefs.WtpNotInstalled && v.actions.OnInstallWtp != nil {
			v.actions.OnInstallWtp()
		}
	}
	if v.setScanBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		switch cfg.ScanIntervalSec {
		case 1:
			next.ScanIntervalSec = 2
		case 2:
			next.ScanIntervalSec = 5
		case 5:
			next.ScanIntervalSec = 10
		default:
			next.ScanIntervalSec = 1
		}
		v.actions.OnSaveConfig(next)
	}
	if v.setEditorBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		editors := []string{"auto", "cursor", "code", "zed", "subl", "files"}
		next := cfg
		next.PreferredEditor = cycleString(cfg.PreferredEditor, editors)
		v.actions.OnSaveConfig(next)
	}

	autostartVal := "Off"
	if state.AutostartEnabled {
		autostartVal = "On"
	}
	wtpLabel := "Install…"
	wtpDisabled := false
	wtpCaption := "Adds ~/.local/bin/wtp without overwriting existing tools"
	switch state.WtpStatus {
	case prefs.WtpInstalled:
		wtpLabel = "Remove"
		wtpCaption = "Installed at ~/.local/bin/wtp"
	case prefs.WtpOther:
		wtpLabel = "Taken"
		wtpDisabled = true
		wtpCaption = "~/.local/bin/wtp belongs to another program"
	case prefs.WtpUnavailable:
		wtpLabel = "Unavailable"
		wtpDisabled = true
		wtpCaption = "Place the devdock binary alongside devdock-tray"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingStaticRow(gtx, "Language", "English only")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Launch at login", "XDG autostart in ~/.config/autostart", &v.setAutostartBtn, autostartVal, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "wtp command", wtpCaption, &v.setWtpBtn, wtpLabel, wtpDisabled)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Scan interval", "Polling cadence for listeners & containers", &v.setScanBtn, fmt.Sprintf("%ds", cfg.ScanIntervalSec), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Open code in", "Editor used from server details", &v.setEditorBtn, cfg.PreferredEditor, false)
		}),
		layout.Rigid(layout.Spacer{Height: 12}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return renderLabel(gtx, v.shaper, "Telemetry is disabled in this build. No usage reports are sent.", 11, font.Normal, colorText3, false, 2)
		}),
	)
}

func (v *View) layoutAlertsSettings(gtx layout.Context, cfg prefs.Config) layout.Dimensions {
	if v.setNotifyBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.NotificationsEnabled = !cfg.NotificationsEnabled
		v.actions.OnSaveConfig(next)
	}
	if v.setThreshMinusBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.ThresholdGB = max(0.5, cfg.ThresholdGB-0.5)
		v.actions.OnSaveConfig(next)
	}
	if v.setThreshPlusBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.ThresholdGB = min(32.0, cfg.ThresholdGB+0.5)
		v.actions.OnSaveConfig(next)
	}
	if v.setLeakBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.LeakWarnings = !cfg.LeakWarnings
		v.actions.OnSaveConfig(next)
	}
	if v.setSnoozeBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.SnoozeMinutes = cycleInt(cfg.SnoozeMinutes, []int{15, 60, 240, 1440})
		v.actions.OnSaveConfig(next)
	}
	if v.setStartStopBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.StartStopAlerts = !cfg.StartStopAlerts
		v.actions.OnSaveConfig(next)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Desktop notifications", "Opt-in alerts via org.freedesktop.Notifications", &v.setNotifyBtn, boolLabel(cfg.NotificationsEnabled), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return v.settingTextBlock(gtx, "Memory threshold", "Alert when a server stays over limit for 30s")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutActionChip(gtx, v.shaper, &v.setThreshMinusBtn, "-", false, false)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderLabel(gtx, v.shaper, fmt.Sprintf("%.1f GB", cfg.ThresholdGB), 12, font.Medium, colorText1, true, 1)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutActionChip(gtx, v.shaper, &v.setThreshPlusBtn, "+", false, false)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Warn about leaks", "Grows more than 500 MB in 10 minutes", &v.setLeakBtn, boolLabel(cfg.LeakWarnings), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Snooze duration", "Silence repeated alerts for a port", &v.setSnoozeBtn, fmt.Sprintf("%dm", cfg.SnoozeMinutes), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Start / stop alerts", "Off by default: dev servers restart often", &v.setStartStopBtn, boolLabel(cfg.StartStopAlerts), false)
		}),
	)
}

func (v *View) layoutCleanUpSettings(gtx layout.Context, cfg prefs.Config) layout.Dimensions {
	if v.setCleanModeBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		if cfg.CleanUpMode == prefs.CleanUpOff {
			next.CleanUpMode = prefs.CleanUpAsk
		} else {
			next.CleanUpMode = prefs.CleanUpOff
		}
		v.actions.OnSaveConfig(next)
	}
	if v.setCleanNotifyBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.CleanUpNotify = !cfg.CleanUpNotify
		v.actions.OnSaveConfig(next)
	}
	if v.setWorktreeBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.CleanUpDeletedWorktree = !cfg.CleanUpDeletedWorktree
		v.actions.OnSaveConfig(next)
	}
	if v.setIdleHoursBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.CleanUpIdleHours = cycleInt(cfg.CleanUpIdleHours, []int{1, 2, 4, 8, 24})
		v.actions.OnSaveConfig(next)
	}
	if v.setRunningDaysBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.CleanUpRunningDays = cycleInt(cfg.CleanUpRunningDays, []int{1, 3, 7, 14})
		v.actions.OnSaveConfig(next)
	}
	if v.setForceQuitBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.ForceQuitSeconds = cycleInt(cfg.ForceQuitSeconds, []int{1, 3, 5, 10})
		v.actions.OnSaveConfig(next)
	}

	modeVal := "Off"
	if cfg.CleanUpMode == prefs.CleanUpAsk {
		modeVal = "Ask"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Clean up mode", "Ask suggests candidates; every stop confirms first", &v.setCleanModeBtn, modeVal, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Notify on candidates", "Requires desktop notifications enabled", &v.setCleanNotifyBtn, boolLabel(cfg.CleanUpNotify), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Deleted worktree", "Suggest stopping when folder disappeared", &v.setWorktreeBtn, boolLabel(cfg.CleanUpDeletedWorktree), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Idle after", "No CPU and no open connections", &v.setIdleHoursBtn, fmt.Sprintf("%dh", cfg.CleanUpIdleHours), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Running for", "Long-lived server suggestion threshold", &v.setRunningDaysBtn, fmt.Sprintf("%dd", cfg.CleanUpRunningDays), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Force quit after", "SIGTERM verified listener first, then SIGKILL", &v.setForceQuitBtn, fmt.Sprintf("%ds", cfg.ForceQuitSeconds), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingStaticRow(gtx, "Protected", strings.Join(cfg.ProtectedProcesses, ", "))
		}),
	)
}

func (v *View) layoutIntegrationsSettings(gtx layout.Context, cfg prefs.Config) layout.Dimensions {
	if v.setPortPresetBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		if cfg.MinPort == 1 {
			next.MinPort = 3000
		} else {
			next.MinPort = 1
		}
		v.actions.OnSaveConfig(next)
	}
	if v.setClaudeBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.LinkClaude = !cfg.LinkClaude
		v.actions.OnSaveConfig(next)
	}
	if v.setCodexBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.LinkCodex = !cfg.LinkCodex
		v.actions.OnSaveConfig(next)
	}
	if v.setBranchesBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.ShowBranches = !cfg.ShowBranches
		v.actions.OnSaveConfig(next)
	}
	if v.setPrefixesBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.ShowBranchPrefixes = !cfg.ShowBranchPrefixes
		v.actions.OnSaveConfig(next)
	}
	if v.setContainersBtn.Clicked(gtx) && v.actions.OnSaveConfig != nil {
		next := cfg
		next.ShowContainers = !cfg.ShowContainers
		v.actions.OnSaveConfig(next)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Watch ports", "Toggle all (1–65535) or dev (3000–65535)", &v.setPortPresetBtn, fmt.Sprintf("%d–%d", cfg.MinPort, cfg.MaxPort), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Claude Code", "Read-only ~/.claude session attribution", &v.setClaudeBtn, boolLabel(cfg.LinkClaude), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Codex", "Read-only ~/.codex session attribution", &v.setCodexBtn, boolLabel(cfg.LinkCodex), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Git branches", "Read .git/HEAD without executing git", &v.setBranchesBtn, boolLabel(cfg.ShowBranches), false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Branch prefixes", "Show feature/name instead of name", &v.setPrefixesBtn, boolLabel(cfg.ShowBranchPrefixes), !cfg.ShowBranches)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.settingToggleRow(gtx, "Docker containers", "Local Unix socket only; no remote contexts", &v.setContainersBtn, boolLabel(cfg.ShowContainers), false)
		}),
	)
}

func (v *View) settingToggleRow(gtx layout.Context, title, caption string, btn *widget.Clickable, value string, disabled bool) layout.Dimensions {
	return layout.Inset{Top: 7, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return v.settingTextBlock(gtx, title, caption)
			}),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutActionChip(gtx, v.shaper, btn, value, false, disabled)
			}),
		)
	})
}

func (v *View) settingStaticRow(gtx layout.Context, title, value string) layout.Dimensions {
	return layout.Inset{Top: 7, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, title, 12, font.Medium, colorText1, false, 1)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, value, 11, font.Normal, colorText2, true, 1)
			}),
		)
	})
}

func (v *View) settingTextBlock(gtx layout.Context, title, caption string) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return renderLabel(gtx, v.shaper, title, 12, font.Medium, colorText1, false, 1)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return renderLabel(gtx, v.shaper, caption, 11, font.Normal, colorText3, false, 2)
		}),
	)
}

func boolLabel(b bool) string {
	if b {
		return "On"
	}
	return "Off"
}

func cycleString(cur string, vals []string) string {
	for i, v := range vals {
		if v == cur {
			return vals[(i+1)%len(vals)]
		}
	}
	return vals[0]
}

func cycleInt(cur int, vals []int) int {
	for i, v := range vals {
		if v == cur {
			return vals[(i+1)%len(vals)]
		}
	}
	return vals[0]
}
