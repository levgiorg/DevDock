package ui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
)

// ConfirmRequest describes a pending user-confirmed lifecycle action.
type ConfirmRequest struct {
	Title       string
	Detail      string
	ConfirmText string
	Destructive bool
	Run         func()
}

func confirmForServer(action string, srv ServerRow, run func()) *ConfirmRequest {
	title := fmt.Sprintf("%s %s on :%d?", action, srv.Title(), srv.Port)
	var detail string
	if srv.IsContainer {
		detail = fmt.Sprintf("Container: %s\nID: %s\nPorts: %s\nThis affects every port and service in this container.",
			srv.ContainerName, srv.ContainerShort, strings.Join(srv.PortMappings, ", "))
	} else {
		dir := srv.Directory
		if dir == "" {
			dir = "Unknown"
		}
		detail = fmt.Sprintf("PID: %d (%s)\nFolder: %s\nOnly the verified listener PID will receive a signal.",
			srv.PID, srv.ProcessName, dir)
	}
	return &ConfirmRequest{
		Title:       title,
		Detail:      detail,
		ConfirmText: action,
		Destructive: action == "Stop",
		Run:         run,
	}
}

func (v *View) layoutConfirmModal(gtx layout.Context, req *ConfirmRequest) layout.Dimensions {
	if v.confirmCancelBtn.Clicked(gtx) {
		v.pendingConfirm = nil
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	if v.confirmApplyBtn.Clicked(gtx) {
		fn := req.Run
		v.pendingConfirm = nil
		if fn != nil {
			fn()
		}
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	paint.FillShape(gtx.Ops, colorModalScrim, clip.Rect{Max: gtx.Constraints.Max}.Op())

	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Stack{}.Layout(gtx,
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					rr := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(12))
					paint.FillShape(gtx.Ops, colorCardBg, rr.Op(gtx.Ops))
					paint.FillShape(gtx.Ops, colorSeparator, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
					return layout.Dimensions{Size: gtx.Constraints.Min}
				}),
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: 16, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderLabel(gtx, v.shaper, req.Title, 14, font.SemiBold, colorText1, false, 2)
							}),
							layout.Rigid(layout.Spacer{Height: 8}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderLabel(gtx, v.shaper, req.Detail, 11, font.Normal, colorText2, false, 6)
							}),
							layout.Rigid(layout.Spacer{Height: 14}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layoutPillButton(gtx, v.shaper, &v.confirmCancelBtn, "Cancel", pillSecondary, false)
									}),
									layout.Rigid(layout.Spacer{Width: 8}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										kind := pillPrimary
										if req.Destructive {
											kind = pillDestructive
										}
										return layoutPillButton(gtx, v.shaper, &v.confirmApplyBtn, req.ConfirmText, kind, false)
									}),
								)
							}),
						)
					})
				}),
			)
		})
	})
}

func (v *View) layoutBanner(gtx layout.Context, msg string, isError bool, dismissBtn *widget.Clickable, onDismiss func()) layout.Dimensions {
	if dismissBtn.Clicked(gtx) && onDismiss != nil {
		onDismiss()
	}
	bg := withAlpha(colorFill, 0x22)
	fg := colorText1
	if isError {
		bg = withAlpha(colorRed, 0x2A)
		fg = colorSoftRed
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Dp(32))}.Op())
	return layout.Inset{Top: 6, Bottom: 6, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return renderLabel(gtx, v.shaper, msg, 11, font.Normal, fg, false, 2)
			}),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutActionChip(gtx, v.shaper, dismissBtn, "Dismiss", false, false)
			}),
		)
	})
}
