package ui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

func (v *View) layoutServersPage(gtx layout.Context, state Snapshot) layout.Dimensions {
	if v.cpuToggleBtn.Clicked(gtx) {
		v.cpuShowsAll = !v.cpuShowsAll
	}
	if v.sortBtn.Clicked(gtx) {
		modes := []ServerSort{SortPort, SortUsage, SortRecency, SortName}
		for i, m := range modes {
			if m == v.sort {
				v.sort = modes[(i+1)%len(modes)]
				break
			}
		}
	}
	if v.cleanUpBtn.Clicked(gtx) {
		v.enterSelectionMode(modeCleanUp, state)
	}
	if v.pauseManyBtn.Clicked(gtx) {
		v.enterSelectionMode(modePauseMany, state)
	}
	if v.sessionsBtn.Clicked(gtx) {
		v.page = PageSessions
	}
	if v.historyBtn.Clicked(gtx) {
		v.page = PageHistory
	}
	if v.settingsBtn.Clicked(gtx) {
		v.page = PageSettings
	}
	if v.modeCancelBtn.Clicked(gtx) {
		v.selMode = modeNone
		v.selected = map[int]string{}
	}
	if v.modeApplyBtn.Clicked(gtx) {
		v.applySelectionMode(state)
	}

	running := state.RunningServers()
	var filtered []ServerRow
	switch v.selMode {
	case modeCleanUp:
		for _, r := range running {
			if !r.IsProtected {
				filtered = append(filtered, r)
			}
		}
	case modePauseMany:
		for _, r := range running {
			if !r.IsProtected && !r.Paused {
				filtered = append(filtered, r)
			}
		}
	default:
		filtered = running
	}

	sections := ArrangeSections(filtered, v.sort, v.heldOrder)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.layoutHomeSummary(gtx, state, running, filtered)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.layoutSortDivider(gtx, len(filtered) > 0)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return v.layoutHomeBody(gtx, state, sections)
		}),
		layout.Rigid(layoutDivider),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.layoutHomeFooter(gtx, state, running, filtered)
		}),
	)
}

func (v *View) layoutHomeSummary(gtx layout.Context, state Snapshot, running, filtered []ServerRow) layout.Dimensions {
	if len(running) == 0 && v.selMode == modeNone {
		return layout.Inset{Top: 12, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return renderLabel(gtx, v.shaper, "Servers", 14, font.SemiBold, colorText1, false, 1)
		})
	}

	if v.selMode != modeNone {
		title := "Clean up"
		prompt := "Pick servers to stop"
		if v.selMode == modePauseMany {
			title = "Pause multiple"
			prompt = "Pick servers to pause"
		}
		var selMem uint64
		for _, r := range v.selectedServers(filtered) {
			selMem += r.MemoryBytes
		}
		return layout.Inset{Top: 12, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, title, 14, font.SemiBold, colorText1, false, 1)
				}),
				layout.Rigid(layout.Spacer{Height: 8}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, FormatBytes(selMem), 24, font.Medium, colorText1, true, 1)
				}),
				layout.Rigid(layout.Spacer{Height: 2}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, prompt, 12, font.Normal, colorText2, false, 1)
				}),
			)
		})
	}

	hasContainers := false
	for _, r := range running {
		if r.IsContainer {
			hasContainers = true
			break
		}
	}

	return layout.Inset{Top: 12, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		var children []layout.FlexChild
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, "Servers", 14, font.SemiBold, colorText1, false, 1)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, "Host memory used", 11, font.Normal, colorText2, false, 1)
			}),
			layout.Rigid(layout.Spacer{Height: 3}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if state.SystemMemory == nil || state.SystemMemory.Total == 0 {
					return renderLabel(gtx, v.shaper, "Measuring…", 13, font.Normal, colorText3, false, 1)
				}
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderLabel(gtx, v.shaper, FormatTotalMemory(state.SystemMemory.Used), 24, font.Medium, colorText1, true, 1)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderLabel(gtx, v.shaper, "/ "+FormatTotalMemory(state.SystemMemory.Total), 13, font.Normal, colorText3, true, 1)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutHostMemoryBar(gtx, state.HostSegments, v.hoveredPort)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				cpuLabel := "CPU (servers)"
				cpuVal := state.ServersShareCPU
				if v.cpuShowsAll {
					cpuLabel = "CPU (all)"
					if state.SystemCPU != nil {
						cpuVal = *state.SystemCPU
					} else {
						cpuVal = 0
					}
				}
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderLabel(gtx, v.shaper, "Servers "+FormatBytes(state.TotalServerMem), 11, font.Normal, colorText2, false, 1)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return v.cpuToggleBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return renderLabel(gtx, v.shaper, cpuLabel, 11, font.Normal, colorText3, false, 1)
								}),
								layout.Rigid(layout.Spacer{Width: 5}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return renderLabel(gtx, v.shaper, FormatPercent(cpuVal), 12, font.Normal, colorText2, true, 1)
								}),
							)
						})
					}),
				)
			}),
		)
		if hasContainers {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, "Container RAM uses cgroup accounting; host memory is measured from /proc/meminfo.", 10, font.Normal, colorText3, false, 2)
				}),
			)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (v *View) layoutSortDivider(gtx layout.Context, showSort bool) layout.Dimensions {
	if !showSort {
		return layoutDivider(gtx)
	}
	label := "Port ▾"
	switch v.sort {
	case SortUsage:
		label = "Usage ▾"
	case SortRecency:
		label = "Recency ▾"
	case SortName:
		label = "Name ▾"
	}
	return layout.Inset{Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, layoutDivider),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.sortBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, label, 11, font.Normal, colorText3, false, 1)
				})
			}),
		)
	})
}

func (v *View) layoutHomeBody(gtx layout.Context, state Snapshot, sections []ServerSection) layout.Dimensions {
	type listEntry struct {
		kind    string
		section ServerSection
		server  ServerRow
		warning string
	}
	var entries []listEntry
	for _, sec := range sections {
		if sec.Title != "" {
			entries = append(entries, listEntry{kind: "section", section: sec})
		}
		for _, srv := range sec.Servers {
			entries = append(entries, listEntry{kind: "server", server: srv})
		}
	}
	for _, w := range state.Warnings {
		entries = append(entries, listEntry{kind: "warning", warning: w})
	}

	if len(entries) == 0 {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 28, Bottom: 28, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutDotMatrix(gtx, 46)
					}),
					layout.Rigid(layout.Spacer{Height: 12}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						msg := "Scanning…"
						if state.HasScanned {
							msg = "Nothing running"
						}
						if v.selMode != modeNone && len(state.RunningServers()) > 0 {
							msg = "No eligible servers"
						}
						return renderLabel(gtx, v.shaper, msg, 13, font.Medium, colorText2, false, 1)
					}),
					layout.Rigid(layout.Spacer{Height: 4}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderLabel(gtx, v.shaper, "Stopped services are in history.", 11, font.Normal, colorText3, false, 1)
					}),
				)
			})
		})
	}

	var nextHover int
	return layout.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		dims := v.list.Layout(gtx, len(entries), func(gtx layout.Context, i int) layout.Dimensions {
			e := entries[i]
			switch e.kind {
			case "section":
				return v.layoutSectionHeader(gtx, e.section)
			case "server":
				d, hovered := v.layoutServerRow(gtx, state, e.server)
				if hovered {
					nextHover = e.server.Port
				}
				return d
			case "warning":
				return layout.Inset{Top: 6, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, "Warning: "+e.warning, 11, font.Normal, colorAmber, false, 2)
				})
			default:
				return layout.Dimensions{}
			}
		})
		v.updateHoveredPort(nextHover, sections)
		return dims
	})
}

func (v *View) layoutSectionHeader(gtx layout.Context, sec ServerSection) layout.Dimensions {
	stopBtn := v.rowActionBtn("secstop:" + sec.ID)
	if stopBtn.Clicked(gtx) {
		v.requestStopSection(sec)
	}
	return layout.Inset{Top: 10, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, sec.Title, 11, font.Medium, colorText1, false, 1)
			}),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if sec.Detail == "" {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
				}
				return renderLabel(gtx, v.shaper, sec.Detail, 11, font.Normal, colorText3, false, 1)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if v.selMode != modeNone {
					return layout.Dimensions{}
				}
				return layoutActionChip(gtx, v.shaper, stopBtn, "Stop all", true, false)
			}),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, FormatBytes(sec.Memory), 11, font.Normal, colorText3, true, 1)
			}),
		)
	})
}

func (v *View) layoutServerRow(gtx layout.Context, state Snapshot, srv ServerRow) (layout.Dimensions, bool) {
	rowBtn := v.rowActionBtn("row:" + srv.IdentityKey)
	openBtn := v.rowActionBtn("open:" + srv.IdentityKey)
	pauseBtn := v.rowActionBtn("pause:" + srv.IdentityKey)
	stopBtn := v.rowActionBtn("stop:" + srv.IdentityKey)

	if openBtn.Clicked(gtx) && v.actions.OnOpenURL != nil {
		v.actions.OnOpenURL(fmt.Sprintf("http://localhost:%d", srv.Port))
	}
	if pauseBtn.Clicked(gtx) {
		if srv.IsContainer && !srv.ContainerRun {
			v.requestStart(srv)
		} else {
			v.requestTogglePause(srv)
		}
	}
	if stopBtn.Clicked(gtx) && (!srv.IsContainer || srv.ContainerRun) {
		v.requestStop(srv, false)
	}
	if rowBtn.Clicked(gtx) {
		if v.selMode != modeNone {
			v.togglePortSelection(srv)
		} else {
			v.page = PageDetail
			v.detailPort = srv.Port
		}
	}

	hovered := rowBtn.Hovered() || openBtn.Hovered() || pauseBtn.Hovered() || stopBtn.Hovered()
	thresh := ThresholdBytes(state.Config)
	status := srv.Status(thresh, state.Now)
	attention := status == StatusAttention
	portCol := PortColor(srv.ColorIndex)
	if attention {
		portCol = colorAmber
	}

	titleCol := colorText1
	subCol := colorText2
	if attention {
		subCol = colorAmber
	}
	if status == StatusPaused && !hovered {
		titleCol = colorText2
		subCol = colorText3
	}

	subtitle := srv.Subtitle(thresh, state.Now)
	if v.selMode == modeCleanUp && srv.CleanUpReason != nil {
		subtitle = srv.CleanUpReason.Label
		if srv.CleanUpReason.IsLeak {
			subCol = colorAmber
		}
	}

	dims := layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if hovered {
				rr := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(8))
				paint.FillShape(gtx.Ops, colorFill, rr.Op(gtx.Ops))
			}
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return rowBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 7, Bottom: 7, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if v.selMode == modeNone {
								return layout.Dimensions{}
							}
							return layout.Inset{Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutCheckbox(gtx, v.isSelected(srv))
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layoutColonDots(gtx, status, portCol, 4, 3)
								}),
								layout.Rigid(layout.Spacer{Width: 5}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									w := gtx.Dp(48)
									gtx.Constraints.Min.X = w
									gtx.Constraints.Max.X = w
									return renderLabel(gtx, v.shaper, fmt.Sprintf("%d", srv.Port), 13, font.Medium, portCol, true, 1)
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return renderLabel(gtx, v.shaper, srv.Title(), 13, font.Medium, titleCol, false, 1)
									}),
									layout.Rigid(layout.Spacer{Height: 2}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return renderLabel(gtx, v.shaper, subtitle, 11, font.Normal, subCol, false, 1)
									}),
								)
							})
						}),
						// Fixed-width slot (96dp) keeps row text aligned when hovering actions appear.
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							slotW := gtx.Dp(96)
							gtx.Constraints.Min.X = slotW
							gtx.Constraints.Max.X = slotW
							return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								if hovered && v.selMode == modeNone {
									pauseSym := "P"
									if srv.Paused {
										pauseSym = "R"
									}
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return layoutActionChip(gtx, v.shaper, openBtn, "↗", false, srv.IsContainer && !srv.ContainerRun)
										}),
										layout.Rigid(layout.Spacer{Width: 3}.Layout),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return layoutActionChip(gtx, v.shaper, pauseBtn, pauseSym, false, false)
										}),
										layout.Rigid(layout.Spacer{Width: 3}.Layout),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return layoutActionChip(gtx, v.shaper, stopBtn, "■", true, srv.IsContainer && !srv.ContainerRun)
										}),
									)
								}
								sparkCol := withAlpha(colorText1, 0xB2)
								if attention {
									sparkCol = colorAmber
								}
								return layoutSparkline(gtx, srv.History, sparkCol, 42, 18)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							w := gtx.Dp(62)
							gtx.Constraints.Min.X = w
							gtx.Constraints.Max.X = w
							memCol := colorText1
							if attention {
								memCol = colorAmber
							}
							return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return renderLabel(gtx, v.shaper, FormatBytes(srv.MemoryBytes), 12, font.Normal, memCol, true, 1)
							})
						}),
					)
				})
			})
		}),
	)
	return dims, hovered
}

func (v *View) layoutHomeFooter(gtx layout.Context, state Snapshot, running, filtered []ServerRow) layout.Dimensions {
	return layout.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		if v.selMode != modeNone {
			sel := v.selectedServers(filtered)
			var mem uint64
			for _, r := range sel {
				mem += r.MemoryBytes
			}
			applyLabel := "Stop servers"
			kind := pillDestructive
			if v.selMode == modeCleanUp && len(sel) > 0 {
				applyLabel = fmt.Sprintf("Stop %d · free %s", len(sel), FormatBytes(mem))
			} else if v.selMode == modePauseMany {
				kind = pillPrimary
				applyLabel = "Pause servers"
				if len(sel) > 0 {
					applyLabel = fmt.Sprintf("Pause %d", len(sel))
				}
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutPillButton(gtx, v.shaper, &v.modeCancelBtn, "Cancel", pillSecondary, false)
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layoutPillButton(gtx, v.shaper, &v.modeApplyBtn, applyLabel, kind, len(sel) == 0)
				}),
			)
		}

		cleanCount := len(state.SuggestedCleanUpPorts())
		cleanText := "Clean up"
		if cleanCount > 0 {
			cleanText = fmt.Sprintf("Clean up %d", cleanCount)
		}
		pausableCount := len(state.PausableServers())
		stoppedCount := len(state.StoppedContainers()) + len(state.StoppedHosts)
		histText := "Stopped"
		if len(running) == 0 && stoppedCount > 0 {
			histText = fmt.Sprintf("Stopped %d", stoppedCount)
		}
		sessText := "Sessions"
		if len(state.ActiveSessions) > 0 {
			sessText = fmt.Sprintf("Sessions %d", len(state.ActiveSessions))
		}

		var children []layout.FlexChild
		if len(running) > 0 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutPillButton(gtx, v.shaper, &v.cleanUpBtn, cleanText, pillSecondary, false)
				}),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutPillButton(gtx, v.shaper, &v.pauseManyBtn, "Pause…", pillSecondary, pausableCount == 0)
				}),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
			)
		}
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutActionChip(gtx, v.shaper, &v.sessionsBtn, sessText, false, false)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutActionChip(gtx, v.shaper, &v.historyBtn, histText, false, false)
			}),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutActionChip(gtx, v.shaper, &v.settingsBtn, "⚙", false, false)
			}),
		)
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (v *View) updateHoveredPort(port int, sections []ServerSection) {
	v.hoveredPort = port
	if port == 0 {
		v.heldOrder = nil
		return
	}
	if len(v.heldOrder) == 0 {
		var order []int
		for _, s := range sections {
			for _, r := range s.Servers {
				order = append(order, r.Port)
			}
		}
		v.heldOrder = order
	}
}

func (v *View) enterSelectionMode(mode selectionMode, state Snapshot) {
	v.selMode = mode
	v.selected = map[int]string{}
	if mode == modeCleanUp {
		suggested := state.SuggestedCleanUpPorts()
		for _, r := range state.RunningServers() {
			if suggested[r.Port] && !r.IsProtected {
				v.selected[r.Port] = r.IdentityKey
			}
		}
	}
}

func (v *View) togglePortSelection(srv ServerRow) {
	if _, ok := v.selected[srv.Port]; ok {
		delete(v.selected, srv.Port)
		return
	}
	v.selected[srv.Port] = srv.IdentityKey
}

func (v *View) isSelected(srv ServerRow) bool {
	id, ok := v.selected[srv.Port]
	return ok && id == srv.IdentityKey
}

func (v *View) selectedServers(candidates []ServerRow) []ServerRow {
	var out []ServerRow
	for _, r := range candidates {
		if v.isSelected(r) {
			out = append(out, r)
		}
	}
	return out
}

func (v *View) applySelectionMode(state Snapshot) {
	sel := v.selectedServers(state.RunningServers())
	if len(sel) == 0 {
		return
	}
	mode := v.selMode
	var names []string
	for _, s := range sel {
		names = append(names, fmt.Sprintf(":%d %s", s.Port, s.Title()))
	}
	summary := strings.Join(names, ", ")
	if mode == modeCleanUp {
		v.pendingConfirm = &ConfirmRequest{
			Title:       fmt.Sprintf("Stop %d servers?", len(sel)),
			Detail:      summary + "\nEach native listener and container identity will be re-checked before stopping.",
			ConfirmText: "Stop all",
			Destructive: true,
			Run: func() {
				for _, s := range sel {
					if v.actions.OnStopServer != nil {
						v.actions.OnStopServer(s)
					}
				}
				v.selMode = modeNone
				v.selected = map[int]string{}
			},
		}
		return
	}
	v.pendingConfirm = &ConfirmRequest{
		Title:       fmt.Sprintf("Pause %d servers?", len(sel)),
		Detail:      summary,
		ConfirmText: "Pause all",
		Run: func() {
			for _, s := range sel {
				if v.actions.OnTogglePause != nil {
					v.actions.OnTogglePause(s)
				}
			}
			v.selMode = modeNone
			v.selected = map[int]string{}
		},
	}
}

// Unused import guard for unit.Dp if needed elsewhere.
var _ = unit.Dp(1)
