package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/levgiorg/DevDock/linux/internal/scan"
)

func renderLabel(gtx layout.Context, shaper *text.Shaper, str string, size unit.Sp, weight font.Weight, col color.NRGBA, mono bool, maxLines int) layout.Dimensions {
	var f font.Font
	f.Weight = weight
	if mono {
		f.Typeface = "monospace"
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	call := m.Stop()
	lbl := widget.Label{MaxLines: maxLines}
	return lbl.Layout(gtx, shaper, f, size, str, call)
}

func layoutDivider(gtx layout.Context) layout.Dimensions {
	h := max(gtx.Dp(1), 1)
	rect := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op()
	paint.FillShape(gtx.Ops, colorSeparator, rect)
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func layoutColonDots(gtx layout.Context, status ServerStatus, col color.NRGBA, dotDp, gapDp int) layout.Dimensions {
	dot := gtx.Dp(unit.Dp(dotDp))
	gap := gtx.Dp(unit.Dp(gapDp))
	drawDot := func(gtx layout.Context) layout.Dimensions {
		if status == StatusPaused {
			return layoutCircle(gtx, dot, withAlpha(col, 0x66))
		}
		if status == StatusIdle {
			return layoutCircleOutline(gtx, dot, col)
		}
		return layoutCircle(gtx, dot, col)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(drawDot),
		layout.Rigid(layout.Spacer{Height: unit.Dp(gap)}.Layout),
		layout.Rigid(drawDot),
	)
}

func layoutCircle(gtx layout.Context, diameter int, col color.NRGBA) layout.Dimensions {
	size := image.Pt(diameter, diameter)
	paint.FillShape(gtx.Ops, col, clip.Ellipse{Max: size}.Op(gtx.Ops))
	return layout.Dimensions{Size: size}
}

func layoutCircleOutline(gtx layout.Context, diameter int, col color.NRGBA) layout.Dimensions {
	size := image.Pt(diameter, diameter)
	var p clip.Path
	p.Begin(gtx.Ops)
	r := float32(diameter) / 2.0
	// Circle approximation for outline stroke
	const k = 0.55228475
	c := r * k
	p.MoveTo(f32.Pt(r, 0))
	p.CubeTo(f32.Pt(r+c, 0), f32.Pt(float32(diameter), r-c), f32.Pt(float32(diameter), r))
	p.CubeTo(f32.Pt(float32(diameter), r+c), f32.Pt(r+c, float32(diameter)), f32.Pt(r, float32(diameter)))
	p.CubeTo(f32.Pt(r-c, float32(diameter)), f32.Pt(0, r+c), f32.Pt(0, r))
	p.CubeTo(f32.Pt(0, r-c), f32.Pt(r-c, 0), f32.Pt(r, 0))
	p.Close()
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: 1.2}.Op())
	return layout.Dimensions{Size: size}
}

func layoutCheckbox(gtx layout.Context, checked bool) layout.Dimensions {
	sz := gtx.Dp(16)
	rect := image.Rectangle{Max: image.Pt(sz, sz)}
	rr := clip.UniformRRect(rect, gtx.Dp(4))
	if checked {
		paint.FillShape(gtx.Ops, colorText1, rr.Op(gtx.Ops))
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(float32(sz)*0.24, float32(sz)*0.52))
		p.LineTo(f32.Pt(float32(sz)*0.44, float32(sz)*0.72))
		p.LineTo(f32.Pt(float32(sz)*0.78, float32(sz)*0.30))
		paint.FillShape(gtx.Ops, colorOnPrimary, clip.Stroke{Path: p.End(), Width: 1.8}.Op())
	} else {
		paint.FillShape(gtx.Ops, colorFill, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, colorText3, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	}
	return layout.Dimensions{Size: image.Pt(sz, sz)}
}

func layoutDotMatrix(gtx layout.Context, sizeDp unit.Dp) layout.Dimensions {
	total := gtx.Dp(sizeDp)
	pitch := total / 5
	dot := max(int(float64(pitch)*0.6), 2)
	idle := [5]string{".....", "..#..", ".....", "..#..", "....."}
	for r := 0; r < 5; r++ {
		for c := 0; c < 5; c++ {
			col := colorMutedDot
			if idle[r][c] == '#' {
				col = colorText2
			}
			x := c*pitch + (pitch-dot)/2
			y := r*pitch + (pitch-dot)/2
			paint.FillShape(gtx.Ops, col, clip.Ellipse{
				Min: image.Pt(x, y),
				Max: image.Pt(x+dot, y+dot),
			}.Op(gtx.Ops))
		}
	}
	return layout.Dimensions{Size: image.Pt(total, total)}
}

func layoutSparkline(gtx layout.Context, samples []scan.Sample, col color.NRGBA, widthDp, heightDp int) layout.Dimensions {
	w := gtx.Dp(unit.Dp(widthDp))
	h := gtx.Dp(unit.Dp(heightDp))
	if len(samples) < 2 {
		var p clip.Path
		p.Begin(gtx.Ops)
		y := float32(h) * 0.66
		p.MoveTo(f32.Pt(0, y))
		p.LineTo(f32.Pt(float32(w), y))
		paint.FillShape(gtx.Ops, colorText3, clip.Stroke{Path: p.End(), Width: 1.2}.Op())
		return layout.Dimensions{Size: image.Pt(w, h)}
	}
	low, high := float64(samples[0].Memory), float64(samples[0].Memory)
	for _, s := range samples {
		v := float64(s.Memory)
		if v < low {
			low = v
		}
		if v > high {
			high = v
		}
	}
	span := math.Max(math.Max(high-low, high*0.05), 1)
	var p clip.Path
	p.Begin(gtx.Ops)
	for i, s := range samples {
		x := float32(w) * float32(i) / float32(len(samples)-1)
		norm := (float64(s.Memory) - low) / span
		y := float32(h)*(1-float32(norm))*0.8 + float32(h)*0.1
		if i == 0 {
			p.MoveTo(f32.Pt(x, y))
		} else {
			p.LineTo(f32.Pt(x, y))
		}
	}
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: 1.4}.Op())
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func layoutHostMemoryBar(gtx layout.Context, segs []HostMemorySegment, highlightedPort int) layout.Dimensions {
	w := gtx.Constraints.Max.X
	h := gtx.Dp(16)
	if len(segs) == 0 || w <= 0 {
		return layout.Dimensions{Size: image.Pt(w, h)}
	}
	gap := gtx.Dp(2)
	availW := max(w-gap*(len(segs)-1), 1)
	x := 0
	for _, seg := range segs {
		segW := max(int(math.Round(float64(availW)*seg.Fraction)), 2)
		if x+segW > w {
			segW = w - x
		}
		if segW <= 0 {
			continue
		}
		barH := gtx.Dp(4)
		var col color.NRGBA
		switch seg.Kind {
		case "native":
			barH = gtx.Dp(8)
			col = PortColor(seg.ColorIndex)
			if highlightedPort > 0 {
				if seg.ID == fmt.Sprintf("native:%d", highlightedPort) {
					barH = gtx.Dp(10)
				} else {
					col = withAlpha(col, 0x55)
				}
			}
		case "other":
			col = withAlpha(colorText1, 0x24)
		default:
			col = colorMemoryTrk
		}
		y := (h - barH) / 2
		rect := image.Rect(x, y, x+segW, y+barH)
		paint.FillShape(gtx.Ops, col, clip.UniformRRect(rect, 2).Op(gtx.Ops))
		x += segW + gap
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func layoutMemoryChart(gtx layout.Context, shaper *text.Shaper, samples []scan.Sample, currentMem, threshold uint64) layout.Dimensions {
	w := gtx.Constraints.Max.X
	chartH := gtx.Dp(58)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = w
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, "Memory", 13, font.Normal, colorText2, false, 1)
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, FormatBytes(currentMem), 13, font.Medium, colorText1, true, 1)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, "10 min", 11, font.Normal, colorText3, true, 1)
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: 8}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			top := float64(threshold)
			for _, s := range samples {
				if float64(s.Memory)*1.1 > top {
					top = float64(s.Memory) * 1.1
				}
			}
			if top <= 0 {
				top = 1073741824
			}
			// Axes
			paint.FillShape(gtx.Ops, withAlpha(colorText1, 0x24), clip.Rect{Max: image.Pt(1, chartH)}.Op())
			paint.FillShape(gtx.Ops, withAlpha(colorText1, 0x24), clip.Rect{Min: image.Pt(0, chartH-1), Max: image.Pt(w, chartH)}.Op())

			// Threshold line
			if threshold > 0 {
				ty := int(float64(chartH) * (1.0 - float64(threshold)/top))
				for dx := 0; dx < w; dx += 8 {
					end := min(dx+4, w)
					paint.FillShape(gtx.Ops, withAlpha(colorAmber, 0x99), clip.Rect{Min: image.Pt(dx, ty), Max: image.Pt(end, ty+1)}.Op())
				}
			}

			if len(samples) >= 2 {
				var p clip.Path
				p.Begin(gtx.Ops)
				for i, s := range samples {
					x := float32(w) * float32(i) / float32(len(samples)-1)
					y := float32(chartH) * float32(1.0-float64(s.Memory)/top)
					if i == 0 {
						p.MoveTo(f32.Pt(x, y))
					} else {
						p.LineTo(f32.Pt(x, y))
					}
				}
				paint.FillShape(gtx.Ops, colorText1, clip.Stroke{Path: p.End(), Width: 1.6}.Op())
			}
			return layout.Dimensions{Size: image.Pt(w, chartH)}
		}),
	)
}

func layoutCPUChart(gtx layout.Context, shaper *text.Shaper, samples []scan.Sample, currentCPU float64) layout.Dimensions {
	w := gtx.Constraints.Max.X
	chartH := gtx.Dp(54)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = w
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, "CPU", 13, font.Normal, colorText2, false, 1)
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, FormatPercent(currentCPU), 13, font.Medium, colorText1, true, 1)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, "0–100%", 11, font.Normal, colorText3, true, 1)
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: 8}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, withAlpha(colorText1, 0x24), clip.Rect{Max: image.Pt(1, chartH)}.Op())
			paint.FillShape(gtx.Ops, withAlpha(colorText1, 0x24), clip.Rect{Min: image.Pt(0, chartH-1), Max: image.Pt(w, chartH)}.Op())
			if len(samples) > 0 {
				step := float64(w) / float64(max(len(samples), 1))
				barW := max(int(math.Min(step*0.7, 5)), 2)
				for i, s := range samples {
					pct := math.Min(math.Max(s.CPU, 0), 100) / 100.0
					bh := max(int(float64(chartH-2)*pct), 1)
					x := int(float64(i) * step)
					col := withAlpha(colorText1, 0x52)
					if i == len(samples)-1 {
						col = withAlpha(colorText1, 0xD9)
					}
					rect := image.Rect(x, chartH-1-bh, min(x+barW, w), chartH-1)
					paint.FillShape(gtx.Ops, col, clip.UniformRRect(rect, 1).Op(gtx.Ops))
				}
			}
			return layout.Dimensions{Size: image.Pt(w, chartH)}
		}),
	)
}

type pillKind int

const (
	pillSecondary pillKind = iota
	pillPrimary
	pillDestructive
)

func layoutPillButton(gtx layout.Context, shaper *text.Shaper, btn *widget.Clickable, title string, kind pillKind, disabled bool) layout.Dimensions {
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := colorFill
		fg := colorText1
		switch kind {
		case pillPrimary:
			bg = colorText1
			fg = colorOnPrimary
		case pillDestructive:
			bg = colorRed
			fg = colorText1
		default:
			if btn.Hovered() && !disabled {
				bg = colorHover
			}
		}
		if disabled {
			bg = withAlpha(bg, 0x44)
			fg = withAlpha(fg, 0x77)
		}
		return layout.Stack{Alignment: layout.Center}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(8)).Op(gtx.Ops)
				paint.FillShape(gtx.Ops, bg, rect)
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 6, Bottom: 6, Left: 11, Right: 11}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, title, 12, font.Medium, fg, false, 1)
				})
			}),
		)
	})
}

func layoutActionChip(gtx layout.Context, shaper *text.Shaper, btn *widget.Clickable, title string, destructive, disabled bool) layout.Dimensions {
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := colorFill
		fg := colorText1
		if destructive {
			bg = withAlpha(colorRed, 0x26)
			fg = colorSoftRed
		} else if btn.Hovered() && !disabled {
			bg = colorHover
		}
		if disabled {
			fg = colorText3
		}
		return layout.Stack{Alignment: layout.Center}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(6)).Op(gtx.Ops)
				paint.FillShape(gtx.Ops, bg, rect)
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 4, Bottom: 4, Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return renderLabel(gtx, shaper, title, 11, font.Medium, fg, false, 1)
				})
			}),
		)
	})
}
