package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"

	"gioui.org/gpu/headless"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// RenderPNG renders one frame of state into a PNG file at path using Gio's headless GPU renderer.
func RenderPNG(path string, width, height int, state Snapshot, shaper *View) error {
	w, err := headless.NewWindow(width, height)
	if err != nil {
		return err
	}
	defer w.Release()

	var ops op.Ops
	gtx := layout.Context{
		Ops: &ops,
		Metric: unit.Metric{
			PxPerDp: 1,
			PxPerSp: 1,
		},
		Constraints: layout.Exact(image.Pt(width, height)),
		Locale:      system.Locale{Language: "en", Direction: system.LTR},
	}
	shaper.Layout(gtx, state)
	if err := w.Frame(&ops); err != nil {
		return err
	}

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if err := w.Screenshot(img); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
