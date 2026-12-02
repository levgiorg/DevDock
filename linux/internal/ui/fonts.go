package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/text"
)

// NewSystemShaper loads available system sans and monospace fonts without bundling font binaries.
func NewSystemShaper() *text.Shaper {
	faces := loadSystemFaces()
	if len(faces) == 0 {
		return text.NewShaper()
	}
	return text.NewShaper(text.WithCollection(faces))
}

func loadSystemFaces() []font.FontFace {
	var paths []string
	if runtime.GOOS == "darwin" {
		paths = []string{
			"/System/Library/Fonts/SFNS.ttf",
			"/System/Library/Fonts/SFNSMono.ttf",
			"/System/Library/Fonts/Helvetica.ttc",
			"/System/Library/Fonts/Menlo.ttc",
		}
	} else {
		for _, family := range []string{"sans", "monospace"} {
			if p := fcMatch(family); p != "" {
				paths = append(paths, p)
			}
		}
		paths = append(paths,
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
			"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationMono-Regular.ttf",
			"/usr/share/fonts/noto/NotoSans-Regular.ttf",
			"/usr/share/fonts/TTF/DejaVuSans.ttf",
			"/usr/share/fonts/TTF/DejaVuSansMono.ttf",
		)
	}

	seen := map[string]bool{}
	var faces []font.FontFace
	for _, p := range paths {
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		data, err := os.ReadFile(clean)
		if err != nil || len(data) > 32*1024*1024 {
			continue
		}
		parsed, err := opentype.ParseCollection(data)
		if err != nil || len(parsed) == 0 {
			continue
		}
		faces = append(faces, parsed...)
	}
	return faces
}

func fcMatch(family string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "fc-match", "-f", "%{file}\n", family).Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if !filepath.IsAbs(line) {
		return ""
	}
	return line
}
