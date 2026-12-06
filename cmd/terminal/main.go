package main

import (
	"ajay-terminal/pkg/config"
	"ajay-terminal/pkg/gui"
	"ajay-terminal/pkg/nativepty"
	"ajay-terminal/pkg/vt100"
	"encoding/binary"
	"fmt"
	"image/color"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Selection struct {
	Active   bool
	Dragging bool
	StartCol int
	StartRow int
	EndCol   int
	EndRow   int
}

func (s *Selection) IsSelected(c, r int) bool {
	if !s.Active {
		return false
	}
	r1, c1, r2, c2 := s.StartRow, s.StartCol, s.EndRow, s.EndCol
	if r1 > r2 || (r1 == r2 && c1 > c2) {
		r1, c1, r2, c2 = r2, c2, r1, c1
	}
	if r < r1 || r > r2 {
		return false
	}
	if r == r1 && r == r2 {
		return c >= c1 && c <= c2
	}
	if r == r1 {
		return c >= c1
	}
	if r == r2 {
		return c <= c2
	}
	return true
}

func (s *Selection) ExtractText(screen *vt100.Screen) string {
	if !s.Active {
		return ""
	}
	r1, c1, r2, c2 := s.StartRow, s.StartCol, s.EndRow, s.EndCol
	if r1 > r2 || (r1 == r2 && c1 > c2) {
		r1, c1, r2, c2 = r2, c2, r1, c1
	}
	var lines []string
	for r := r1; r <= r2 && r < screen.Rows; r++ {
		var sb strings.Builder
		startC := 0
		endC := screen.Cols - 1
		if r == r1 {
			startC = c1
		}
		if r == r2 {
			endC = c2
		}
		for c := startC; c <= endC && c < screen.Cols; c++ {
			cell := screen.GetVisibleCell(r, c)
			ch := cell.Rune
			if ch == 0 {
				ch = ' '
			}
			sb.WriteRune(ch)
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	return strings.Join(lines, "\n")
}

type Pane struct {
	Screen *vt100.Screen
	PTMX   *os.File
	Cmd    *exec.Cmd
	Sel    Selection
}

type Tab struct {
	Title      string
	Panes      []*Pane
	ActivePane int
	SplitMode  bool
}

var (
	urlRegex      = regexp.MustCompile(`https?://[^\s"'<>]+`)
	fileLineRegex = regexp.MustCompile(`([a-zA-Z0-9_./-]+\.[a-zA-Z0-9]+):(\d+)`)
)

func newPane(rows, cols int, onExit func()) (*Pane, error) {
	ptmx, cmd, err := nativepty.StartShell("sam_linux", uint16(rows), uint16(cols))
	if err != nil {
		return nil, err
	}
	p := &Pane{
		Screen: vt100.NewScreen(rows, cols),
		PTMX:   ptmx,
		Cmd:    cmd,
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if err != nil {
				onExit()
				return
			}
			p.Screen.Write(buf[:n])
		}
	}()
	return p, nil
}

func main() {
	const (
		initCols  = 100
		initRows  = 30
		topBar    = 24
		bottomBar = 22
	)

	cfg := config.Load()
	winW := uint16(initCols * gui.GlyphW)
	winH := uint16(initRows*gui.GlyphH + topBar + bottomBar)

	win, err := gui.ConnectX11(winW, winH)
	if err != nil {
		log.Fatal(err)
	}

	ui := &gui.SettingsUI{}
	stats := gui.NewSystemStats()
	var mu sync.Mutex
	var tabs []*Tab
	activeTabIdx := 0
	tabCounter := 1

	var removeTab func(t *Tab)
	var closeTabAndKill func(t *Tab)

	createTab := func(idx int) *Tab {
		t := &Tab{Title: fmt.Sprintf("Tab %d", idx)}
		p, err := newPane(initRows, initCols, func() {
			mu.Lock()
			defer mu.Unlock()
			if len(t.Panes) > 1 {
				for i, pane := range t.Panes {
					if pane.PTMX != nil {
						_ = pane.PTMX.Close()
					}
					if i == t.ActivePane {
						t.Panes = append(t.Panes[:i], t.Panes[i+1:]...)
						t.ActivePane = 0
						t.SplitMode = false
						return
					}
				}
			}
			removeTab(t)
		})
		if err != nil {
			log.Fatal(err)
		}
		t.Panes = []*Pane{p}
		return t
	}

	removeTab = func(target *Tab) {
		for i, t := range tabs {
			if t == target {
				tabs = append(tabs[:i], tabs[i+1:]...)
				break
			}
		}
		if len(tabs) == 0 {
			os.Exit(0)
		}
		if activeTabIdx >= len(tabs) {
			activeTabIdx = len(tabs) - 1
		}
	}

	closeTabAndKill = func(target *Tab) {
		for _, p := range target.Panes {
			if p.PTMX != nil {
				_ = p.PTMX.Close()
			}
			if p.Cmd != nil && p.Cmd.Process != nil {
				_ = p.Cmd.Process.Kill()
			}
		}
		removeTab(target)
	}

	tabs = append(tabs, createTab(tabCounter))

	recalcGrid := func() {
		w := int(win.Width) - 8
		h := int(win.Height) - topBar - bottomBar
		if w < 80 || h < 40 {
			return
		}
		for _, t := range tabs {
			if t.SplitMode && len(t.Panes) == 2 {
				halfW := (w - 4) / 2
				c := halfW / (gui.GlyphW * cfg.FontScale)
				r := h / (gui.GlyphH * cfg.FontScale)
				for _, p := range t.Panes {
					p.Screen.Resize(r, c)
					nativepty.SetSize(p.PTMX, uint16(r), uint16(c))
				}
			} else if len(t.Panes) > 0 {
				c := w / (gui.GlyphW * cfg.FontScale)
				r := h / (gui.GlyphH * cfg.FontScale)
				t.Panes[0].Screen.Resize(r, c)
				nativepty.SetSize(t.Panes[0].PTMX, uint16(r), uint16(c))
			}
		}
	}

	if len(os.Args) > 1 {
		targetPath, err := filepath.Abs(os.Args[1])
		if err != nil {
			targetPath = os.Args[1]
		}
		go func(p string) {
			time.Sleep(250 * time.Millisecond)
			mu.Lock()
			ptmx := tabs[0].Panes[0].PTMX
			mu.Unlock()
			info, err := os.Stat(p)
			if err == nil && info.IsDir() {
				_, _ = ptmx.Write([]byte("cd \"" + p + "\"\r"))
			} else {
				dir := filepath.Dir(p)
				_, _ = ptmx.Write([]byte("cd \"" + dir + "\" && open \"" + p + "\"\r"))
			}
		}(targetPath)
	}

	go func() {
		for {
			ev, err := win.ReadEvent()
			if err != nil {
				os.Exit(0)
			}
			evType := ev[0] & 0x7f

			switch evType {
			case 22: // ConfigureNotify
				newW := binary.LittleEndian.Uint16(ev[20:22])
				newH := binary.LittleEndian.Uint16(ev[22:24])
				if newW > 100 && newH > 80 && (newW != win.Width || newH != win.Height) {
					win.ResizeFrame(newW, newH)
					mu.Lock()
					recalcGrid()
					mu.Unlock()
				}

			case 2: // KeyPress
				keycode := ev[1]
				state := uint16(ev[28]) | (uint16(ev[29]) << 8)
				shift := (state & 0x01) != 0
				ctrl := (state & 0x04) != 0
				alt := (state & 0x08) != 0

				if keycode == 67 { // F1
					mu.Lock()
					ui.Open = !ui.Open
					ui.SnippetsOpen = false
					ui.AssistantOpen = false
					mu.Unlock()
					continue
				}
				if keycode == 68 { // F2
					mu.Lock()
					ui.SnippetsOpen = !ui.SnippetsOpen
					ui.Open = false
					ui.AssistantOpen = false
					mu.Unlock()
					continue
				}

				// Handle typing inside Bottom-Right Assistant Dock if open
				mu.Lock()
				if ui.AssistantOpen {
					if keycode == 9 { // Esc
						ui.AssistantOpen = false
						mu.Unlock()
						continue
					}
					if keycode == 36 { // Enter -> Submit phrase to Google Learner
						ui.AssistantInput = ""
						mu.Unlock()
						continue
					}
					if keycode == 22 { // Backspace
						if len(ui.AssistantInput) > 0 {
							ui.AssistantInput = ui.AssistantInput[:len(ui.AssistantInput)-1]
						}
						mu.Unlock()
						continue
					}
					if b := keycodeToBytes(keycode, state); len(b) == 1 && b[0] >= 32 {
						ui.AssistantInput += string(b)
					}
					mu.Unlock()
					continue
				}
				mu.Unlock()

				if ctrl && keycode == 21 { // Ctrl + '='
					mu.Lock()
					if cfg.FontScale < 3 {
						cfg.FontScale++
						_ = config.Save(cfg)
						recalcGrid()
					}
					mu.Unlock()
					continue
				}
				if ctrl && keycode == 20 { // Ctrl + '-'
					mu.Lock()
					if cfg.FontScale > 1 {
						cfg.FontScale--
						_ = config.Save(cfg)
						recalcGrid()
					}
					mu.Unlock()
					continue
				}

				if ctrl && shift && keycode == 28 { // Ctrl+Shift+T
					mu.Lock()
					tabCounter++
					tabs = append(tabs, createTab(tabCounter))
					activeTabIdx = len(tabs) - 1
					recalcGrid()
					mu.Unlock()
					continue
				}

				if ctrl && shift && keycode == 25 { // Ctrl+Shift+W
					mu.Lock()
					closeTabAndKill(tabs[activeTabIdx])
					recalcGrid()
					mu.Unlock()
					continue
				}

				if ctrl && shift && keycode == 26 { // Ctrl+Shift+E
					mu.Lock()
					curTab := tabs[activeTabIdx]
					if !curTab.SplitMode {
						p2, err := newPane(curTab.Panes[0].Screen.Rows, curTab.Panes[0].Screen.Cols/2, func() {
							mu.Lock()
							if len(curTab.Panes) > 1 {
								curTab.Panes = curTab.Panes[:1]
								curTab.ActivePane = 0
								curTab.SplitMode = false
								recalcGrid()
							}
							mu.Unlock()
						})
						if err == nil {
							curTab.Panes = append(curTab.Panes, p2)
							curTab.SplitMode = true
							curTab.ActivePane = 1
							recalcGrid()
						}
					} else {
						curTab.ActivePane = (curTab.ActivePane + 1) % len(curTab.Panes)
					}
					mu.Unlock()
					continue
				}

				if alt && keycode >= 10 && keycode <= 18 {
					idx := int(keycode - 10)
					mu.Lock()
					if idx < len(tabs) {
						activeTabIdx = idx
					}
					mu.Unlock()
					continue
				}

				mu.Lock()
				curTab := tabs[activeTabIdx]
				curPane := curTab.Panes[curTab.ActivePane]

				if ctrl && keycode == 54 {
					hasSel := curPane.Sel.Active
					copied := curPane.Sel.ExtractText(curPane.Screen)
					if shift || hasSel {
						curPane.Sel.Active = false
						mu.Unlock()
						if copied != "" {
							win.SetClipboard(copied)
						}
						continue
					}
				}

				if ctrl && keycode == 55 {
					mu.Unlock()
					win.RequestPaste(false)
					continue
				}

				isModalOpen := ui.Open || ui.SnippetsOpen
				curPane.Sel.Active = false
				ptmx := curPane.PTMX
				mu.Unlock()

				if !isModalOpen {
					if bytes := keycodeToBytes(keycode, state); len(bytes) > 0 {
						_, _ = ptmx.Write(bytes)
					}
				}

			case 4: // ButtonPress
				button := ev[1]
				state := uint16(ev[28]) | (uint16(ev[29]) << 8)
				ctrl := (state & 0x04) != 0
				clickX := int(int16(binary.LittleEndian.Uint16(ev[24:26])))
				clickY := int(int16(binary.LittleEndian.Uint16(ev[26:28])))

				mu.Lock()
				curTab := tabs[activeTabIdx]
				curPane := curTab.Panes[curTab.ActivePane]

				if button == 4 {
					curPane.Screen.ScrollUpView(3)
					mu.Unlock()
					continue
				}
				if button == 5 {
					curPane.Screen.ScrollDownView(3)
					mu.Unlock()
					continue
				}
				if button == 2 {
					mu.Unlock()
					win.RequestPaste(true)
					continue
				}

				var tabTitles []string
				for _, t := range tabs {
					tabTitles = append(tabTitles, t.Title)
				}

				if action := ui.HandleTopBarClick(clickX, clickY, int(win.Width), tabTitles, curTab.SplitMode); action != "" {
					switch {
					case action == "new_tab":
						tabCounter++
						tabs = append(tabs, createTab(tabCounter))
						activeTabIdx = len(tabs) - 1
						recalcGrid()
					case action == "toggle_split":
						if !curTab.SplitMode {
							if p2, err := newPane(curTab.Panes[0].Screen.Rows, curTab.Panes[0].Screen.Cols/2, func() {}); err == nil {
								curTab.Panes = append(curTab.Panes, p2)
								curTab.SplitMode = true
								curTab.ActivePane = 1
								recalcGrid()
							}
						} else {
							if len(curTab.Panes) > 1 {
								_ = curTab.Panes[1].PTMX.Close()
								curTab.Panes = curTab.Panes[:1]
							}
							curTab.ActivePane = 0
							curTab.SplitMode = false
							recalcGrid()
						}
					case strings.HasPrefix(action, "close_tab:"):
						var idx int
						_, _ = fmt.Sscanf(action, "close_tab:%d", &idx)
						if idx >= 0 && idx < len(tabs) {
							closeTabAndKill(tabs[idx])
							recalcGrid()
						}
					case strings.HasPrefix(action, "tab:"):
						var idx int
						_, _ = fmt.Sscanf(action, "tab:%d", &idx)
						if idx >= 0 && idx < len(tabs) {
							activeTabIdx = idx
						}
					}
					mu.Unlock()
					continue
				}

				if ui.HandleModalClick(clickX, clickY, &cfg) {
					recalcGrid()
					mu.Unlock()
					continue
				}

				if snipCmd, handled := ui.HandleSnippetsClick(clickX, clickY, cfg); handled {
					ptmx := curPane.PTMX
					mu.Unlock()
					if snipCmd != "" {
						_, _ = ptmx.Write([]byte(snipCmd + "\r"))
					}
					continue
				}

				paneOffsetX := 0
				if curTab.SplitMode && len(curTab.Panes) == 2 {
					midX := int(win.Width) / 2
					if clickX >= midX {
						curTab.ActivePane = 1
						paneOffsetX = midX + 2
					} else {
						curTab.ActivePane = 0
					}
					curPane = curTab.Panes[curTab.ActivePane]
				}

				if clickY > topBar && clickY < int(win.Height)-bottomBar {
					c := (clickX - paneOffsetX) / (gui.GlyphW * cfg.FontScale)
					r := (clickY - topBar) / (gui.GlyphH * cfg.FontScale)

					if ctrl {
						handleCtrlClick(curPane.Screen, r)
						mu.Unlock()
						continue
					}

					curPane.Sel.Active = true
					curPane.Sel.Dragging = true
					curPane.Sel.StartCol, curPane.Sel.StartRow = c, r
					curPane.Sel.EndCol, curPane.Sel.EndRow = c, r
				}
				mu.Unlock()

			case 5: // ButtonRelease
				mu.Lock()
				curPane := tabs[activeTabIdx].Panes[tabs[activeTabIdx].ActivePane]
				curPane.Sel.Dragging = false
				if curPane.Sel.StartCol == curPane.Sel.EndCol && curPane.Sel.StartRow == curPane.Sel.EndRow {
					curPane.Sel.Active = false
				}
				mu.Unlock()

			case 6: // MotionNotify
				dragX := int(int16(binary.LittleEndian.Uint16(ev[24:26])))
				dragY := int(int16(binary.LittleEndian.Uint16(ev[26:28])))
				mu.Lock()
				curTab := tabs[activeTabIdx]
				curPane := curTab.Panes[curTab.ActivePane]
				paneOffsetX := 0
				if curTab.SplitMode && curTab.ActivePane == 1 {
					paneOffsetX = int(win.Width)/2 + 2
				}
				if curPane.Sel.Dragging && dragY > topBar {
					curPane.Sel.EndCol = (dragX - paneOffsetX) / (gui.GlyphW * cfg.FontScale)
					curPane.Sel.EndRow = (dragY - topBar) / (gui.GlyphH * cfg.FontScale)
				}
				mu.Unlock()

			case 31: // SelectionNotify
				pasted := win.ReadProperty()
				if pasted != "" {
					mu.Lock()
					curTab := tabs[activeTabIdx]
					ptmx := curTab.Panes[curTab.ActivePane].PTMX
					mu.Unlock()
					_, _ = ptmx.Write([]byte(pasted))
				}
			}
		}
	}()

	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()

	for range ticker.C {
		mu.Lock()
		w := int(win.Width)
		h := int(win.Height)

		defaultFG := config.ParseHexColor(cfg.FgColor, color.RGBA{224, 230, 245, 255})
		defaultBG := config.ParseHexColor(cfg.BgColor, color.RGBA{15, 17, 26, 255})
		cursorCol := config.ParseHexColor(cfg.CursorColor, color.RGBA{0, 255, 170, 255})

		gui.FillRect(win.Frame, 0, topBar, w, h-topBar-bottomBar, defaultBG)

		var tabTitles []string
		for _, t := range tabs {
			tabTitles = append(tabTitles, t.Title)
		}
		curTab := tabs[activeTabIdx]
		ui.DrawTopBar(win.Frame, tabTitles, activeTabIdx, curTab.SplitMode)

		renderPane := func(p *Pane, baseX int, isFocused bool) {
			blinkOn := (time.Now().UnixMilli()/500)%2 == 0
			for r := 0; r < p.Screen.Rows; r++ {
				for c := 0; c < p.Screen.Cols; c++ {
					cell := p.Screen.GetVisibleCell(r, c)
					fg := cell.Fg
					bg := cell.Bg

					if fg.R == 220 && fg.G == 220 && fg.B == 220 {
						fg = defaultFG
					}
					if bg.R == 18 && bg.G == 18 && bg.B == 24 {
						bg = defaultBG
					}

					cShape := ""
					if p.Sel.IsSelected(c, r) {
						bg = color.RGBA{55, 110, 210, 255}
						fg = color.RGBA{255, 255, 255, 255}
					} else if isFocused && p.Screen.ScrollOffset == 0 && r == p.Screen.CursorY && c == p.Screen.CursorX && blinkOn {
						cShape = cfg.CursorShape
					}

					gui.DrawGlyphPane(win.Frame, c, r, baseX, topBar, cell.Rune, fg, bg, cfg.FontStyle, cfg.FontScale, cell.Bold, cell.Underline, cShape, cursorCol)
				}
			}
		}

		if curTab.SplitMode && len(curTab.Panes) == 2 {
			midX := w / 2
			renderPane(curTab.Panes[0], 0, curTab.ActivePane == 0)
			gui.FillRect(win.Frame, midX-1, topBar, 2, h-topBar-bottomBar, color.RGBA{0, 200, 150, 255})
			renderPane(curTab.Panes[1], midX+2, curTab.ActivePane == 1)
		} else if len(curTab.Panes) > 0 {
			renderPane(curTab.Panes[0], 0, true)
		}

		activePane := curTab.Panes[curTab.ActivePane]
		ui.DrawScrollbar(win.Frame, topBar, h-bottomBar, activePane.Screen.ScrollOffset, len(activePane.Screen.Scrollback), activePane.Screen.Rows)
		paneLabel := fmt.Sprintf("PANE %d/%d", curTab.ActivePane+1, len(curTab.Panes))
		ui.DrawBottomStatusBar(win.Frame, stats, activePane.Screen.ScrollOffset, len(activePane.Screen.Scrollback), activePane.Screen.InAltScreen, paneLabel)

		ui.DrawModal(win.Frame, cfg)
		ui.DrawSnippetsModal(win.Frame, cfg)
		mu.Unlock()

		win.PresentFrame()
	}
}

func handleCtrlClick(screen *vt100.Screen, row int) {
	if row < 0 || row >= screen.Rows {
		return
	}
	var sb strings.Builder
	for c := 0; c < screen.Cols; c++ {
		ch := screen.GetVisibleCell(row, c).Rune
		if ch == 0 {
			ch = ' '
		}
		sb.WriteRune(ch)
	}
	lineText := sb.String()

	if url := urlRegex.FindString(lineText); url != "" {
		_ = exec.Command("xdg-open", url).Start()
		return
	}
	if m := fileLineRegex.FindStringSubmatch(lineText); len(m) == 3 {
		filePath := m[1]
		if _, err := os.Stat(filePath); err == nil {
			_ = exec.Command("xdg-open", filePath).Start()
		}
	}
}

func keycodeToBytes(code byte, state uint16) []byte {
	shift := (state & 0x01) != 0
	ctrl := (state & 0x04) != 0

	switch code {
	case 36:
		return []byte("\r")
	case 22:
		return []byte("\x7f")
	case 23:
		return []byte("\t")
	case 9:
		return []byte("\x1b")
	case 65:
		return []byte(" ")
	case 110:
		return []byte("\x1b[H")
	case 115:
		return []byte("\x1b[F")
	case 119:
		return []byte("\x1b[3~")
	case 111:
		return []byte("\x1b[A")
	case 116:
		return []byte("\x1b[B")
	case 114:
		return []byte("\x1b[C")
	case 113:
		return []byte("\x1b[D")
	}

	keymap := map[byte][2]byte{
		24: {'q', 'Q'}, 25: {'w', 'W'}, 26: {'e', 'E'}, 27: {'r', 'R'}, 28: {'t', 'T'},
		29: {'y', 'Y'}, 30: {'u', 'U'}, 31: {'i', 'I'}, 32: {'o', 'O'}, 33: {'p', 'P'},
		38: {'a', 'A'}, 39: {'s', 'S'}, 40: {'d', 'D'}, 41: {'f', 'F'}, 42: {'g', 'G'},
		43: {'h', 'H'}, 44: {'j', 'J'}, 45: {'k', 'K'}, 46: {'l', 'L'},
		52: {'z', 'Z'}, 53: {'x', 'X'}, 54: {'c', 'C'}, 55: {'v', 'V'}, 56: {'b', 'B'},
		57: {'n', 'N'}, 58: {'m', 'M'},
		10: {'1', '!'}, 11: {'2', '@'}, 12: {'3', '#'}, 13: {'4', '$'}, 14: {'5', '%'},
		15: {'6', '^'}, 16: {'7', '&'}, 17: {'8', '*'}, 18: {'9', '('}, 19: {'0', ')'},
		20: {'-', '_'}, 21: {'=', '+'}, 34: {'[', '{'}, 35: {']', '}'}, 47: {';', ':'},
		48: {'\'', '"'}, 51: {'\\', '|'}, 59: {',', '<'}, 60: {'.', '>'}, 61: {'/', '?'},
	}

	if pair, ok := keymap[code]; ok {
		if ctrl && pair[0] >= 'a' && pair[0] <= 'z' {
			return []byte{pair[0] - 'a' + 1}
		}
		if shift {
			return []byte{pair[1]}
		}
		return []byte{pair[0]}
	}
	return nil
}
