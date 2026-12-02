package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
)

func (v *View) layoutPageHeader(gtx layout.Context, title string, backBtn *widget.Clickable, onBack func()) layout.Dimensions {
	if backBtn != nil && backBtn.Clicked(gtx) && onBack != nil {
		onBack()
	}
	return layout.Inset{Top: 12, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if backBtn == nil {
					return layout.Dimensions{}
				}
				return layoutActionChip(gtx, v.shaper, backBtn, "< Back", false, false)
			}),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, title, 14, font.SemiBold, colorText1, false, 1)
			}),
		)
	})
}

func (v *View) layoutHistoryPage(gtx layout.Context, state Snapshot) layout.Dimensions {
	stoppedContainers := state.StoppedContainers()
	activePorts := map[int]bool{}
	for _, r := range state.RunningServers() {
		activePorts[r.Port] = true
	}
	var hosts []string
	for _, h := range state.StoppedHosts {
		if !activePorts[h.Port] {
			hosts = append(hosts, fmt.Sprintf(":%d · %s · Stopped (%s)", h.Port, strings.ReplaceAll(h.Name, "-", " "), h.Context))
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.layoutPageHeader(gtx, "Stopped services", &v.backBtn, func() { v.page = PageServers })
		}),
		layout.Rigid(layoutDivider),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(stoppedContainers) == 0 && len(hosts) == 0 {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, "No stopped services", 13, font.Normal, colorText2, false, 1)
				})
			}
			type entry struct {
				isHeader bool
				title    string
				sub      string
				row      ServerRow
			}
			var entries []entry
			if len(stoppedContainers) > 0 {
				entries = append(entries, entry{isHeader: true, title: "Containers · configured ports"})
				for _, c := range stoppedContainers {
					entries = append(entries, entry{row: c})
				}
			}
			if len(hosts) > 0 {
				entries = append(entries, entry{isHeader: true, title: "Previous hosts · seen this session"})
				for _, h := range hosts {
					entries = append(entries, entry{sub: h})
				}
			}
			return layout.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return v.historyList.Layout(gtx, len(entries), func(gtx layout.Context, i int) layout.Dimensions {
					e := entries[i]
					if e.isHeader {
						return layout.Inset{Top: 8, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return renderLabel(gtx, v.shaper, e.title, 11, font.Medium, colorText2, false, 1)
						})
					}
					if e.sub != "" {
						return layout.Inset{Top: 5, Bottom: 5, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return renderLabel(gtx, v.shaper, e.sub, 12, font.Normal, colorText2, false, 1)
						})
					}
					btn := v.rowActionBtn("start:" + e.row.IdentityKey)
					if btn.Clicked(gtx) {
						v.requestStart(e.row)
					}
					return layout.Inset{Top: 6, Bottom: 6, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderLabel(gtx, v.shaper, fmt.Sprintf(":%d", e.row.Port), 13, font.Medium, colorText3, true, 1)
							}),
							layout.Rigid(layout.Spacer{Width: 10}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return renderLabel(gtx, v.shaper, e.row.ContainerName, 13, font.Medium, colorText2, false, 1)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return renderLabel(gtx, v.shaper, "Stopped · "+e.row.ShortImage, 11, font.Normal, colorText3, false, 1)
									}),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layoutActionChip(gtx, v.shaper, btn, "Start", false, false)
							}),
						)
					})
				})
			})
		}),
		layout.Rigid(layoutDivider),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 10, Bottom: 10, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, "Stopped items do not count as running.", 11, font.Normal, colorText3, false, 1)
			})
		}),
	)
}

func (v *View) layoutSessionsPage(gtx layout.Context, state Snapshot) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.layoutPageHeader(gtx, "Sessions", &v.backBtn, func() { v.page = PageServers })
		}),
		layout.Rigid(layoutDivider),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(state.ActiveSessions) == 0 {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderLabel(gtx, v.shaper, "No sessions detected", 13, font.Medium, colorText2, false, 1)
						}),
						layout.Rigid(layout.Spacer{Height: 4}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderLabel(gtx, v.shaper, "Enable Claude Code and Codex in Settings.", 11, font.Normal, colorText3, false, 1)
						}),
					)
				})
			}
			return layout.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return v.sessionsList.Layout(gtx, len(state.ActiveSessions), func(gtx layout.Context, i int) layout.Dimensions {
					s := state.ActiveSessions[i]
					folder := filepath.Base(s.Directory)
					if folder == "." || folder == "/" {
						folder = s.Directory
					}
					meta := s.Evidence()
					if folder != "" {
						meta = folder + " · " + meta
					}
					idLine := fmt.Sprintf("PID %d", s.PID)
					if len(s.SessionID) >= 8 {
						idLine = fmt.Sprintf("Session %s · PID %d", s.SessionID[:8], s.PID)
					}
					return layout.Inset{Top: 8, Bottom: 8, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderLabel(gtx, v.shaper, string(s.Kind), 13, font.Medium, colorText1, false, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderLabel(gtx, v.shaper, meta, 11, font.Normal, colorText2, false, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderLabel(gtx, v.shaper, idLine, 11, font.Normal, colorText3, true, 1)
							}),
						)
					})
				})
			})
		}),
		layout.Rigid(layoutDivider),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 10, Bottom: 10, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, "Read-only agent activity · separate from the server count", 11, font.Normal, colorText3, false, 1)
			})
		}),
	)
}
