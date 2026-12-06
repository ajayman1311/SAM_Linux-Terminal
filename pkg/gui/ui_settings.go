package gui

import (
	"ajay-terminal/pkg/config"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Swatch struct {
	Name string
	Hex  string
	Col  color.RGBA
}

var Palette = []Swatch{
	{"Obsidian", "#0F111A", color.RGBA{15, 17, 26, 255}},
	{"PureBlack", "#000000", color.RGBA{0, 0, 0, 255}},
	{"Dracula", "#282A36", color.RGBA{40, 42, 54, 255}},
	{"Nord", "#2E3440", color.RGBA{46, 52, 64, 255}},
	{"MatrixGrn", "#00FF99", color.RGBA{0, 255, 153, 255}},
	{"IceWhite", "#E0E6F5", color.RGBA{224, 230, 245, 255}},
	{"AmberGold", "#FFCC00", color.RGBA{255, 204, 0, 255}},
	{"NeonCyan", "#00E5FF", color.RGBA{0, 229, 255, 255}},
}

type ThemePreset struct {
	Name   string
	Bg     string
	Fg     string
	Cursor string
}

var ThemePresets = []ThemePreset{
	{"Obsidian", "#0F111A", "#E0E6F5", "#00FFAA"},
	{"Dracula", "#282A36", "#F8F8F2", "#FF79C6"},
	{"Nord", "#2E3440", "#D8DEE9", "#88C0D0"},
	{"Cyberpunk", "#090B16", "#00E5FF", "#FFCC00"},
}

type SystemStats struct {
	mu        sync.RWMutex
	CPUPct    float64
	MemUsed   string
	GitBranch string
	prevIdle  uint64
	prevTot   uint64
}

func NewSystemStats() *SystemStats {
	st := &SystemStats{MemUsed: "0M", GitBranch: "-"}
	go st.loop()
	return st
}

func (st *SystemStats) loop() {
	for {
		cpu := st.readCPU()
		mem := readMem()
		git := readGitBranch()
		st.mu.Lock()
		st.CPUPct = cpu
		st.MemUsed = mem
		st.GitBranch = git
		st.mu.Unlock()
		time.Sleep(1500 * time.Millisecond)
	}
}

func (st *SystemStats) Snapshot() (float64, string, string) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.CPUPct, st.MemUsed, st.GitBranch
}

func (st *SystemStats) readCPU() float64 {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 {
		return 0
	}
	fields := strings.Fields(lines[0])
	if len(fields) < 5 {
		return 0
	}
	var total, idle uint64
	for i := 1; i < len(fields); i++ {
		v, _ := strconv.ParseUint(fields[i], 10, 64)
		total += v
		if i == 4 || i == 5 {
			idle += v
		}
	}
	diffTot := total - st.prevTot
	diffIdle := idle - st.prevIdle
	st.prevTot = total
	st.prevIdle = idle
	if diffTot == 0 {
		return 0
	}
	return float64(diffTot-diffIdle) * 100.0 / float64(diffTot)
}

func readMem() string {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return "N/A"
	}
	var total, avail uint64
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[0] == "MemTotal:" {
			total, _ = strconv.ParseUint(fields[1], 10, 64)
		} else if fields[0] == "MemAvailable:" {
			avail, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}
	if total == 0 {
		return "N/A"
	}
	usedMB := (total - avail) / 1024
	totalMB := total / 1024
	return fmt.Sprintf("%d/%dM", usedMB, totalMB)
}

func readGitBranch() string {
	dir, err := os.Getwd()
	if err != nil {
		return "-"
	}
	for {
		headPath := filepath.Join(dir, ".git", "HEAD")
		if data, err := os.ReadFile(headPath); err == nil {
			s := strings.TrimSpace(string(data))
			if strings.HasPrefix(s, "ref: refs/heads/") {
				return strings.TrimPrefix(s, "ref: refs/heads/")
			}
			if len(s) >= 7 {
				return s[:7]
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "-"
}

type SettingsUI struct {
	Open            bool
	SnippetsOpen    bool
	AssistantOpen   bool
	AssistantInput  string
	AssistantStatus string
}

func tabWidth(title string) int {
	return (len(title)+3)*GlyphW + 12
}

func (ui *SettingsUI) DrawTopBar(img *image.RGBA, tabTitles []string, activeTab int, splitMode bool) {
	w := img.Bounds().Dx()
	barBg := color.RGBA{20, 24, 34, 255}
	FillRect(img, 0, 0, w, 24, barBg)

	x := 6
	for i, title := range tabTitles {
		tw := tabWidth(title)
		bg := color.RGBA{34, 40, 56, 255}
		fg := color.RGBA{180, 190, 210, 255}
		if i == activeTab {
			bg = color.RGBA{0, 140, 105, 255}
			fg = color.RGBA{255, 255, 255, 255}
		}
		FillRect(img, x, 2, tw, 20, bg)
		DrawText(img, x+6, 4, title, fg, bg)
		closeX := x + tw - (GlyphW + 6)
		DrawText(img, closeX, 4, "x", color.RGBA{255, 110, 110, 255}, bg)
		x += tw + 4
	}

	plusBg := color.RGBA{45, 52, 75, 255}
	FillRect(img, x, 2, 28, 20, plusBg)
	DrawText(img, x+10, 4, "+", color.RGBA{0, 255, 170, 255}, plusBg)

	btnSet := "[SET]"
	setX := w - (len(btnSet)*GlyphW + 12)
	FillRect(img, setX, 2, len(btnSet)*GlyphW+8, 20, plusBg)
	DrawText(img, setX+4, 4, btnSet, color.RGBA{255, 255, 255, 255}, plusBg)

	btnSnip := "[SNIP]"
	snipX := setX - (len(btnSnip)*GlyphW + 12)
	FillRect(img, snipX, 2, len(btnSnip)*GlyphW+8, 20, plusBg)
	DrawText(img, snipX+4, 4, btnSnip, color.RGBA{255, 204, 0, 255}, plusBg)

	btnSplit := "[SPLIT]"
	if splitMode {
		btnSplit = "[1-PANE]"
	}
	splitX := snipX - (len(btnSplit)*GlyphW + 12)
	FillRect(img, splitX, 2, len(btnSplit)*GlyphW+8, 20, plusBg)
	DrawText(img, splitX+4, 4, btnSplit, color.RGBA{0, 229, 255, 255}, plusBg)
}

func (ui *SettingsUI) DrawBottomStatusBar(img *image.RGBA, stats *SystemStats, scrollOffset, totalScrollback int, inAltScreen bool, paneLabel string) {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	y := h - 22
	barBg := color.RGBA{18, 22, 32, 255}
	FillRect(img, 0, y, w, 22, barBg)
	FillRect(img, 0, y, w, 1, color.RGBA{45, 55, 78, 255})

	cpu, mem, git := stats.Snapshot()
	leftText := fmt.Sprintf(" %s | GIT:%s | CPU:%.1f%% | RAM:%s | [! :60Cmds]", paneLabel, git, cpu, mem)
	DrawText(img, 4, y+3, leftText, color.RGBA{165, 225, 200, 255}, barBg)

	rightText := "Ctrl+Shift+T:Tab Ctrl+Shift+W:Close "
	rx := w - len(rightText)*GlyphW - 4
	if rx > len(leftText)*GlyphW+8 {
		DrawText(img, rx, y+3, rightText, color.RGBA{140, 160, 195, 255}, barBg)
	}
}

// DrawAssistantDock renders the bottom-right interactive Google Command Learner dock
func (ui *SettingsUI) DrawAssistantDock(img *image.RGBA) {
	if !ui.AssistantOpen {
		return
	}
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	dw := 460
	dh := 126
	dx := w - dw - 10
	dy := h - dh - 26
	if dx < 10 {
		dx = 10
	}

	panelBg := color.RGBA{20, 24, 36, 255}
	accent := color.RGBA{0, 229, 255, 255}
	FillRect(img, dx, dy, dw, dh, panelBg)
	StrokeRect(img, dx, dy, dw, dh, accent)

	DrawText(img, dx+12, dy+10, "AI COMMAND LEARNER (Google -> JSON Buffer)", accent, panelBg)
	DrawText(img, dx+dw-34, dy+10, "[X]", color.RGBA{255, 85, 85, 255}, panelBg)

	// Input Box
	inX, inY, inW, inH := dx+12, dy+36, dw-95, 26
	inBg := color.RGBA{12, 14, 22, 255}
	FillRect(img, inX, inY, inW, inH, inBg)
	StrokeRect(img, inX, inY, inW, inH, color.RGBA{80, 100, 140, 255})

	dispTxt := ui.AssistantInput
	if dispTxt == "" {
		DrawText(img, inX+6, inY+5, "Type task (e.g. check wifi password)...", color.RGBA{110, 125, 155, 255}, inBg)
	} else {
		if len(dispTxt) > 40 {
			dispTxt = dispTxt[len(dispTxt)-40:]
		}
		DrawText(img, inX+6, inY+5, dispTxt+"_", color.RGBA{255, 255, 255, 255}, inBg)
	}

	// [ ADD ] Button
	addX, addY, addW, addH := inX+inW+8, inY, 64, 26
	addBg := color.RGBA{0, 155, 115, 255}
	FillRect(img, addX, addY, addW, addH, addBg)
	DrawText(img, addX+12, addY+5, "ADD", color.RGBA{255, 255, 255, 255}, addBg)

	// Status line
	statusMsg := ui.AssistantStatus
	if statusMsg == "" {
		statusMsg = "Saves to ~/.sam_command_buffer.json (auto-deduplicated)"
	}
	if len(statusMsg) > 54 {
		statusMsg = statusMsg[:54] + "..."
	}
	DrawText(img, dx+12, dy+74, statusMsg, color.RGBA{170, 235, 180, 255}, panelBg)
	DrawText(img, dx+12, dy+96, "Press Enter or click ADD to fetch in background", color.RGBA{140, 155, 185, 255}, panelBg)
}

func (ui *SettingsUI) HandleBottomBarClick(x, y, winW, winH int) bool {
	if y < winH-22 || y > winH {
		return false
	}
	btnW := 11*GlyphW + 12
	btnX := winW - btnW - 4
	if x >= btnX && x <= btnX+btnW {
		ui.AssistantOpen = !ui.AssistantOpen
		ui.Open = false
		ui.SnippetsOpen = false
		return true
	}
	return false
}

// HandleAssistantDockClick returns (phraseToLearn, handled)
func (ui *SettingsUI) HandleAssistantDockClick(x, y, winW, winH int) (string, bool) {
	if !ui.AssistantOpen {
		return "", false
	}
	dw, dh := 460, 126
	dx := winW - dw - 10
	dy := winH - dh - 26
	if dx < 10 {
		dx = 10
	}

	if x < dx || x > dx+dw || y < dy || y > dy+dh {
		return "", false
	}

	// Close [X]
	if x >= dx+dw-40 && y <= dy+30 {
		ui.AssistantOpen = false
		return "", true
	}

	// ADD button
	inX, inY, inW := dx+12, dy+36, dw-95
	addX := inX + inW + 8
	if x >= addX && x <= addX+64 && y >= inY && y <= inY+26 {
		phrase := strings.TrimSpace(ui.AssistantInput)
		ui.AssistantInput = ""
		return phrase, true
	}
	return "", true
}

func (ui *SettingsUI) DrawScrollbar(img *image.RGBA, topY, bottomY, scrollOffset, totalScrollback, visibleRows int) {
	if totalScrollback <= 0 {
		return
	}
	w := img.Bounds().Dx()
	trackH := bottomY - topY
	if trackH <= 10 {
		return
	}
	sbX := w - 6
	FillRect(img, sbX, topY, 6, trackH, color.RGBA{26, 30, 42, 255})

	totalLines := totalScrollback + visibleRows
	thumbH := (visibleRows * trackH) / totalLines
	if thumbH < 16 {
		thumbH = 16
	}
	posRatio := float64(totalScrollback-scrollOffset) / float64(totalScrollback)
	thumbY := topY + int(posRatio*float64(trackH-thumbH))
	FillRect(img, sbX+1, thumbY, 4, thumbH, color.RGBA{0, 220, 160, 255})
}

func (ui *SettingsUI) DrawSnippetsModal(img *image.RGBA, cfg config.ThemeConfig) {
	if !ui.SnippetsOpen {
		return
	}
	mx, my, mw, mh := 100, 45, 500, 240
	bgPanel := color.RGBA{22, 25, 36, 255}
	FillRect(img, mx, my, mw, mh, bgPanel)
	StrokeRect(img, mx, my, mw, mh, color.RGBA{255, 204, 0, 255})

	DrawText(img, mx+14, my+12, "QUICK COMMAND SNIPPETS (Click to Insert)", color.RGBA{255, 204, 0, 255}, bgPanel)
	DrawText(img, mx+mw-36, my+12, "[X]", color.RGBA{255, 85, 85, 255}, bgPanel)

	keys := []string{"sysinfo", "ports", "gitlog", "dockerps"}
	for i, k := range keys {
		cmdStr := cfg.Snippets[k]
		rowY := my + 44 + i*42
		btnBg := color.RGBA{36, 42, 60, 255}
		FillRect(img, mx+14, rowY, mw-28, 34, btnBg)
		label := fmt.Sprintf("%-10s -> %s", k, cmdStr)
		if len(label) > 56 {
			label = label[:56] + "..."
		}
		DrawText(img, mx+22, rowY+9, label, color.RGBA{230, 240, 255, 255}, btnBg)
	}
}

func (ui *SettingsUI) DrawModal(img *image.RGBA, cfg config.ThemeConfig) {
	if !ui.Open {
		return
	}
	mx, my, mw, mh := 80, 36, 540, 380
	bgPanel := color.RGBA{22, 25, 36, 255}
	white := color.RGBA{240, 244, 255, 255}
	accent := color.RGBA{0, 255, 170, 255}

	FillRect(img, mx, my, mw, mh, bgPanel)
	StrokeRect(img, mx, my, mw, mh, accent)

	DrawText(img, mx+16, my+12, "SAM_LINUX UI & THEME CUSTOMIZER", accent, bgPanel)
	DrawText(img, mx+mw-38, my+12, "[X]", color.RGBA{255, 85, 85, 255}, bgPanel)

	DrawText(img, mx+16, my+40, "1. Quick Theme Presets:", white, bgPanel)
	for i, tp := range ThemePresets {
		bx := mx + 16 + i*126
		by := my + 60
		btnBg := color.RGBA{40, 46, 66, 255}
		if cfg.ThemePreset == tp.Name {
			btnBg = color.RGBA{0, 140, 100, 255}
		}
		FillRect(img, bx, by, 118, 24, btnBg)
		DrawText(img, bx+10, by+4, tp.Name, white, btnBg)
	}

	DrawText(img, mx+16, my+96, "2. Text Color (FG): "+cfg.FgColor, white, bgPanel)
	for i, s := range Palette {
		sx := mx + 16 + i*62
		sy := my + 116
		FillRect(img, sx, sy, 52, 22, s.Col)
		if cfg.FgColor == s.Hex {
			StrokeRect(img, sx-2, sy-2, 56, 26, accent)
		}
	}

	DrawText(img, mx+16, my+150, "3. Background Color (BG): "+cfg.BgColor, white, bgPanel)
	for i, s := range Palette {
		sx := mx + 16 + i*62
		sy := my + 170
		FillRect(img, sx, sy, 52, 22, s.Col)
		if cfg.BgColor == s.Hex {
			StrokeRect(img, sx-2, sy-2, 56, 26, accent)
		}
	}

	DrawText(img, mx+16, my+204, "4. Cursor Shape:", white, bgPanel)
	shapes := []string{"block", "underline", "beam"}
	for i, sh := range shapes {
		bx := mx + 160 + i*115
		by := my + 200
		btnBg := color.RGBA{40, 46, 66, 255}
		if cfg.CursorShape == sh {
			btnBg = color.RGBA{0, 140, 100, 255}
		}
		FillRect(img, bx, by, 105, 24, btnBg)
		DrawText(img, bx+12, by+4, sh, white, btnBg)
	}

	DrawText(img, mx+16, my+244, "5. Font Style:", white, bgPanel)
	styles := []string{"classic", "bold", "retro"}
	for i, st := range styles {
		bx := mx + 160 + i*115
		by := my + 240
		btnBg := color.RGBA{40, 46, 66, 255}
		if cfg.FontStyle == st {
			btnBg = color.RGBA{0, 140, 100, 255}
		}
		FillRect(img, bx, by, 105, 24, btnBg)
		DrawText(img, bx+12, by+4, st, white, btnBg)
	}

	DrawText(img, mx+16, my+284, "6. Font Zoom (Ctrl +/-):", white, bgPanel)
	scales := []struct {
		label string
		val   int
	}{{"1x Normal", 1}, {"2x Large", 2}}
	for i, sc := range scales {
		bx := mx + 215 + i*130
		by := my + 280
		btnBg := color.RGBA{40, 46, 66, 255}
		if cfg.FontScale == sc.val {
			btnBg = color.RGBA{0, 140, 100, 255}
		}
		FillRect(img, bx, by, 118, 24, btnBg)
		DrawText(img, bx+12, by+4, sc.label, white, btnBg)
	}

	DrawText(img, mx+16, my+332, "Press '!' for 60 Built-in Cmds | Ctrl+Shift+E Split | Wheel Scroll", color.RGBA{150, 170, 200, 255}, bgPanel)
}

func (ui *SettingsUI) HandleTopBarClick(x, y, winW int, tabTitles []string, splitMode bool) string {
	if y < 0 || y > 24 {
		return ""
	}
	setX := winW - (5*GlyphW + 12)
	if x >= setX {
		ui.Open = !ui.Open
		ui.SnippetsOpen = false
		ui.AssistantOpen = false
		return "handled"
	}
	snipX := setX - (6*GlyphW + 12)
	if x >= snipX {
		ui.SnippetsOpen = !ui.SnippetsOpen
		ui.Open = false
		ui.AssistantOpen = false
		return "handled"
	}
	splitLabelLen := 7
	if splitMode {
		splitLabelLen = 8
	}
	splitX := snipX - (splitLabelLen*GlyphW + 12)
	if x >= splitX {
		return "toggle_split"
	}

	tx := 6
	for i, title := range tabTitles {
		tw := tabWidth(title)
		if x >= tx && x <= tx+tw {
			if x >= tx+tw-(GlyphW+10) {
				return fmt.Sprintf("close_tab:%d", i)
			}
			return fmt.Sprintf("tab:%d", i)
		}
		tx += tw + 4
	}
	if x >= tx && x <= tx+28 {
		return "new_tab"
	}
	return ""
}

func (ui *SettingsUI) HandleSnippetsClick(x, y int, cfg config.ThemeConfig) (string, bool) {
	if !ui.SnippetsOpen {
		return "", false
	}
	mx, my, mw := 100, 45, 500
	if x >= mx+mw-42 && x <= mx+mw && y >= my && y <= my+34 {
		ui.SnippetsOpen = false
		return "", true
	}
	keys := []string{"sysinfo", "ports", "gitlog", "dockerps"}
	for i, k := range keys {
		rowY := my + 44 + i*42
		if x >= mx+14 && x <= mx+mw-14 && y >= rowY && y <= rowY+34 {
			ui.SnippetsOpen = false
			return cfg.Snippets[k], true
		}
	}
	return "", true
}

func (ui *SettingsUI) HandleModalClick(x, y int, cfg *config.ThemeConfig) bool {
	if !ui.Open {
		return false
	}
	mx, my, mw := 80, 36, 540
	if x >= mx+mw-42 && x <= mx+mw && y >= my && y <= my+34 {
		ui.Open = false
		return true
	}

	for i, tp := range ThemePresets {
		bx := mx + 16 + i*126
		if x >= bx && x <= bx+118 && y >= my+60 && y <= my+84 {
			cfg.ThemePreset = tp.Name
			cfg.BgColor = tp.Bg
			cfg.FgColor = tp.Fg
			cfg.CursorColor = tp.Cursor
			_ = config.Save(*cfg)
			return true
		}
	}

	for i, s := range Palette {
		sx := mx + 16 + i*62
		if x >= sx && x <= sx+52 {
			if y >= my+116 && y <= my+138 {
				cfg.FgColor = s.Hex
				_ = config.Save(*cfg)
				return true
			}
			if y >= my+170 && y <= my+192 {
				cfg.BgColor = s.Hex
				_ = config.Save(*cfg)
				return true
			}
		}
	}

	shapes := []string{"block", "underline", "beam"}
	for i, sh := range shapes {
		bx := mx + 160 + i*115
		if x >= bx && x <= bx+105 && y >= my+200 && y <= my+224 {
			cfg.CursorShape = sh
			_ = config.Save(*cfg)
			return true
		}
	}

	styles := []string{"classic", "bold", "retro"}
	for i, st := range styles {
		bx := mx + 160 + i*115
		if x >= bx && x <= bx+105 && y >= my+240 && y <= my+264 {
			cfg.FontStyle = st
			_ = config.Save(*cfg)
			return true
		}
	}

	for i, val := range []int{1, 2} {
		bx := mx + 215 + i*130
		if x >= bx && x <= bx+118 && y >= my+280 && y <= my+304 {
			cfg.FontScale = val
			_ = config.Save(*cfg)
			return true
		}
	}

	return true
}

func FillRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	maxW, maxH := img.Bounds().Dx(), img.Bounds().Dy()
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			px, py := x+dx, y+dy
			if px >= 0 && py >= 0 && px < maxW && py < maxH {
				off := img.PixOffset(px, py)
				img.Pix[off+0] = c.B
				img.Pix[off+1] = c.G
				img.Pix[off+2] = c.R
				img.Pix[off+3] = 0xFF
			}
		}
	}
}

func StrokeRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	FillRect(img, x, y, w, 2, c)
	FillRect(img, x, y+h-2, w, 2, c)
	FillRect(img, x, y, 2, h, c)
	FillRect(img, x+w-2, y, 2, h, c)
}

func DrawText(img *image.RGBA, x, y int, s string, fg, bg color.RGBA) {
	maxW, maxH := img.Bounds().Dx(), img.Bounds().Dy()
	for i, ch := range s {
		glyph, ok := font8x16[ch]
		if !ok {
			glyph = font8x16[' ']
		}
		for gy := 0; gy < GlyphH; gy++ {
			bits := glyph[gy]
			for gx := 0; gx < GlyphW; gx++ {
				c := bg
				if (bits & (1 << (7 - gx))) != 0 {
					c = fg
				}
				px, py := x+i*GlyphW+gx, y+gy
				if px >= 0 && py >= 0 && px < maxW && py < maxH {
					off := img.PixOffset(px, py)
					img.Pix[off+0] = c.B
					img.Pix[off+1] = c.G
					img.Pix[off+2] = c.R
					img.Pix[off+3] = 0xFF
				}
			}
		}
	}
}
