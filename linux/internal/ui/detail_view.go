package ui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

func (v *View) layoutDetailPage(gtx layout.Context, state Snapshot, port int) layout.Dimensions {
	srv, ok := findServerByPort(state.Servers, port)
	if !ok {
		v.page = PageServers
		return v.layoutServersPage(gtx, state)
	}

	if v.detailInfoBtn.Clicked(gtx) {
		v.detailInfoExpanded = !v.detailInfoExpanded
	}
	if v.detailProcBtn.Clicked(gtx) {
		v.detailProcExpanded = !v.detailProcExpanded
	}
	if v.detailOpenBtn.Clicked(gtx) && v.actions.OnOpenURL != nil {
		v.actions.OnOpenURL(fmt.Sprintf("http://localhost:%d", srv.Port))
	}
	if v.detailEditorBtn.Clicked(gtx) && v.actions.OnOpenDir != nil {
		target := srv.ProjectRoot
		if target == "" {
			target = srv.Directory
		}
		if target != "" {
			v.actions.OnOpenDir(target)
		}
	}
	if v.detailCopyURLBtn.Clicked(gtx) && v.actions.OnCopy != nil {
		v.actions.OnCopy(fmt.Sprintf("http://localhost:%d", srv.Port), "URL")
	}
	if v.detailCopyMetaBtn.Clicked(gtx) && v.actions.OnCopy != nil {
		if srv.IsContainer {
			v.actions.OnCopy(srv.ContainerID, "container ID")
		} else if srv.Command != "" {
			v.actions.OnCopy(srv.Command, "command")
		}
	}
	if v.detailRestartBtn.Clicked(gtx) && srv.CanRestart() {
		v.requestRestart(srv)
	}
	if v.detailPauseBtn.Clicked(gtx) {
		if srv.IsContainer && !srv.ContainerRun {
			v.requestStart(srv)
		} else {
			v.requestTogglePause(srv)
		}
	}
	if v.detailStopBtn.Clicked(gtx) && (!srv.IsContainer || srv.ContainerRun) {
		v.requestStop(srv, true)
	}

	status := srv.Status(ThresholdBytes(state.Config), state.Now)
	portCol := PortColor(srv.ColorIndex)
	pauseLabel := "Pause"
	if srv.IsContainer && !srv.ContainerRun {
		pauseLabel = "Start"
	} else if srv.Paused {
		pauseLabel = "Resume"
	}

	type infoPair struct {
		label string
		val   string
	}
	var primary, secondary []infoPair
	if srv.IsContainer {
		primary = append(primary, infoPair{"Container", "Docker · " + srv.ContainerName})
		if len(srv.PortMappings) > 0 {
			primary = append(primary, infoPair{"Ports", strings.Join(srv.PortMappings, " · ")})
		}
	}
	if srv.Agent != nil {
		title := srv.Agent.Title
		if title == "" {
			title = string(srv.Agent.Kind)
		}
		primary = append(primary, infoPair{"Session", string(srv.Agent.Kind) + " · " + title})
	}
	if srv.Branch != "" {
		primary = append(primary, infoPair{"Branch", srv.Branch})
	}
	if len(primary) < 2 && srv.AbbrevDir != "" {
		primary = append(primary, infoPair{"Folder", srv.AbbrevDir})
	}
	if (srv.Agent != nil || srv.Branch != "") && srv.AbbrevDir != "" {
		secondary = append(secondary, infoPair{"Folder", srv.AbbrevDir})
	}
	if srv.IsContainer && srv.ContainerImage != "" {
		secondary = append(secondary, infoPair{"Image", srv.ContainerImage})
	}
	if srv.Framework != "" {
		secondary = append(secondary, infoPair{"Framework", srv.Framework})
	}
	if srv.Command != "" {
		secondary = append(secondary, infoPair{"Command", srv.Command})
	}
	if srv.Agent != nil {
		secondary = append(secondary, infoPair{"Session ID", srv.Agent.ID})
	}
	if len(srv.Addresses) > 0 {
		secondary = append(secondary, infoPair{"Address", strings.Join(srv.Addresses, " · ")})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return v.layoutPageHeader(gtx, srv.ProjectName, &v.backBtn, func() { v.page = PageServers })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutColonDots(gtx, status, portCol, 6, 5)
					}),
					layout.Rigid(layout.Spacer{Width: 7}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderLabel(gtx, v.shaper, fmt.Sprintf("%d", srv.Port), 24, font.Medium, portCol, true, 1)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutActionChip(gtx, v.shaper, &v.detailRestartBtn, "Restart", false, !srv.CanRestart())
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutActionChip(gtx, v.shaper, &v.detailPauseBtn, pauseLabel, false, false)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutActionChip(gtx, v.shaper, &v.detailStopBtn, "Stop", true, srv.IsContainer && !srv.ContainerRun)
					}),
				)
			})
		}),
		layout.Rigid(layoutDivider),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return v.detailList.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return layout.Inset{Top: 10, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					var children []layout.FlexChild
					for _, row := range primary {
						r := row
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return v.layoutInfoRow(gtx, r.label, r.val)
						}))
					}
					if v.detailInfoExpanded {
						for _, row := range secondary {
							r := row
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return v.layoutInfoRow(gtx, r.label, r.val)
							}))
						}
					}
					if len(secondary) > 0 {
						toggleText := fmt.Sprintf("%d more ▾", len(secondary))
						if v.detailInfoExpanded {
							toggleText = "Less ▴"
						}
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: 4, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutActionChip(gtx, v.shaper, &v.detailInfoBtn, toggleText, false, false)
							})
						}))
					}
					children = append(children,
						layout.Rigid(layoutDivider),
						layout.Rigid(layout.Spacer{Height: 12}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutMemoryChart(gtx, v.shaper, srv.History, srv.MemoryBytes, ThresholdBytes(state.Config))
						}),
						layout.Rigid(layout.Spacer{Height: 14}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutCPUChart(gtx, v.shaper, srv.History, srv.CPU)
						}),
						layout.Rigid(layout.Spacer{Height: 14}.Layout),
						layout.Rigid(layoutDivider),
						layout.Rigid(layout.Spacer{Height: 10}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return v.layoutDetailProcesses(gtx, srv)
						}),
					)
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			})
		}),
		layout.Rigid(layoutDivider),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 10, Bottom: 10, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layoutPillButton(gtx, v.shaper, &v.detailOpenBtn, fmt.Sprintf("Open localhost:%d", srv.Port), pillPrimary, srv.IsContainer && !srv.ContainerRun)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutPillButton(gtx, v.shaper, &v.detailCopyURLBtn, "Copy URL", pillSecondary, false)
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if srv.Directory != "" && srv.DirectoryAlive {
							return layoutPillButton(gtx, v.shaper, &v.detailEditorBtn, "Editor", pillSecondary, false)
						}
						if srv.IsContainer {
							return layoutPillButton(gtx, v.shaper, &v.detailCopyMetaBtn, "Copy ID", pillSecondary, false)
						}
						return layout.Dimensions{}
					}),
				)
			})
		}),
	)
}

func (v *View) layoutInfoRow(gtx layout.Context, label, val string) layout.Dimensions {
	return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				w := gtx.Dp(72)
				gtx.Constraints.Min.X = w
				gtx.Constraints.Max.X = w
				return renderLabel(gtx, v.shaper, label, 11, font.Normal, colorText3, false, 1)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, val, 12, font.Normal, colorText1, true, 1)
			}),
		)
	})
}

func (v *View) layoutDetailProcesses(gtx layout.Context, srv ServerRow) layout.Dimensions {
	if srv.IsContainer {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, "Container", 12, font.Normal, colorText2, false, 1)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, fmt.Sprintf("%s · %s", srv.ContainerShort, FormatBytes(srv.MemoryBytes)), 12, font.Normal, colorText2, true, 1)
			}),
		)
	}

	arrow := "▸"
	if v.detailProcExpanded {
		arrow = "▾"
	}
	var maxMem uint64 = 1
	for _, p := range srv.Processes {
		if p.MemoryBytes > maxMem {
			maxMem = p.MemoryBytes
		}
	}

	var rows []layout.FlexChild
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return v.detailProcBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, fmt.Sprintf("Processes %s", arrow), 12, font.Medium, colorText2, false, 1)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, v.shaper, fmt.Sprintf("%d · %s", len(srv.Processes), FormatBytes(srv.MemoryBytes)), 12, font.Normal, colorText2, true, 1)
				}),
			)
		})
	}))

	if v.detailProcExpanded {
		for _, p := range srv.Processes {
			node := p
			prefix := ""
			if node.Depth > 0 {
				prefix = strings.Repeat("  ", node.Depth-1) + "└ "
			}
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return renderLabel(gtx, v.shaper, prefix+node.Name, 11, font.Normal, colorText1, true, 1)
						}),
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderLabel(gtx, v.shaper, fmt.Sprintf("%d", node.PID), 11, font.Normal, colorText3, true, 1)
						}),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							barW := gtx.Dp(48)
							barH := gtx.Dp(4)
							paint.FillShape(gtx.Ops, colorFill, clip.UniformRRect(image.Rect(0, 0, barW, barH), 2).Op(gtx.Ops))
							fillW := max(int(float64(barW)*float64(node.MemoryBytes)/float64(maxMem)), 3)
							paint.FillShape(gtx.Ops, withAlpha(colorText1, 0xAA), clip.UniformRRect(image.Rect(0, 0, fillW, barH), 2).Op(gtx.Ops))
							return layout.Dimensions{Size: image.Pt(barW, barH)}
						}),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderLabel(gtx, v.shaper, FormatBytes(node.MemoryBytes), 11, font.Normal, colorText2, true, 1)
						}),
					)
				})
			}))
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}
