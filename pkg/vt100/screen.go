package vt100

import (
	"image/color"
	"strconv"
	"strings"
)

const MaxScrollback = 5000

type Cell struct {
	Rune      rune
	Fg        color.RGBA
	Bg        color.RGBA
	Bold      bool
	Underline bool
	Inverse   bool
}

type Screen struct {
	Rows, Cols   int
	Grid         [][]Cell
	AltGrid      [][]Cell
	InAltScreen  bool
	SavedCursorX int
	SavedCursorY int

	Scrollback   [][]Cell
	ScrollOffset int

	CursorX int
	CursorY int
	CurFg   color.RGBA
	CurBg   color.RGBA
	CurBold bool
	CurUnd  bool
	CurInv  bool

	DefaultFg color.RGBA
	DefaultBg color.RGBA

	escBuf strings.Builder
	inEsc  bool
}

func NewScreen(rows, cols int) *Screen {
	defFg := color.RGBA{220, 220, 220, 255}
	defBg := color.RGBA{18, 18, 24, 255}
	s := &Screen{
		Rows:       rows,
		Cols:       cols,
		CurFg:      defFg,
		CurBg:      defBg,
		DefaultFg:  defFg,
		DefaultBg:  defBg,
		Scrollback: make([][]Cell, 0, 512),
	}
	s.Clear()
	return s
}

func (s *Screen) makeBlankRow(cols int) []Cell {
	row := make([]Cell, cols)
	for c := 0; c < cols; c++ {
		row[c] = Cell{Rune: ' ', Fg: s.DefaultFg, Bg: s.DefaultBg}
	}
	return row
}

func (s *Screen) Clear() {
	s.Grid = make([][]Cell, s.Rows)
	for r := 0; r < s.Rows; r++ {
		s.Grid[r] = s.makeBlankRow(s.Cols)
	}
	s.CursorX, s.CursorY = 0, 0
	s.ScrollOffset = 0
}

func (s *Screen) Resize(newRows, newCols int) {
	if newRows < 2 {
		newRows = 2
	}
	if newCols < 10 {
		newCols = 10
	}
	if newRows == s.Rows && newCols == s.Cols {
		return
	}
	newGrid := make([][]Cell, newRows)
	for r := 0; r < newRows; r++ {
		newGrid[r] = s.makeBlankRow(newCols)
		if r < len(s.Grid) {
			copyCols := newCols
			if len(s.Grid[r]) < copyCols {
				copyCols = len(s.Grid[r])
			}
			copy(newGrid[r][:copyCols], s.Grid[r][:copyCols])
		}
	}
	s.Grid = newGrid
	s.Rows = newRows
	s.Cols = newCols
	s.CursorX = clamp(s.CursorX, 0, s.Cols-1)
	s.CursorY = clamp(s.CursorY, 0, s.Rows-1)
}

func (s *Screen) ScrollUpView(lines int) {
	if s.InAltScreen {
		return
	}
	s.ScrollOffset += lines
	if s.ScrollOffset > len(s.Scrollback) {
		s.ScrollOffset = len(s.Scrollback)
	}
}

func (s *Screen) ScrollDownView(lines int) {
	s.ScrollOffset -= lines
	if s.ScrollOffset < 0 {
		s.ScrollOffset = 0
	}
}

func (s *Screen) GetVisibleCell(r, c int) Cell {
	if r < 0 || r >= s.Rows || c < 0 || c >= s.Cols {
		return Cell{Rune: ' ', Fg: s.DefaultFg, Bg: s.DefaultBg}
	}
	if s.ScrollOffset == 0 || s.InAltScreen {
		return s.Grid[r][c]
	}
	totalHist := len(s.Scrollback)
	virtualIdx := totalHist - s.ScrollOffset + r
	if virtualIdx < 0 {
		return Cell{Rune: ' ', Fg: s.DefaultFg, Bg: s.DefaultBg}
	}
	if virtualIdx < totalHist {
		row := s.Scrollback[virtualIdx]
		if c < len(row) {
			return row[c]
		}
		return Cell{Rune: ' ', Fg: s.DefaultFg, Bg: s.DefaultBg}
	}
	gridRow := virtualIdx - totalHist
	if gridRow >= 0 && gridRow < s.Rows {
		return s.Grid[gridRow][c]
	}
	return Cell{Rune: ' ', Fg: s.DefaultFg, Bg: s.DefaultBg}
}

func (s *Screen) Write(data []byte) {
	if len(data) > 0 && s.ScrollOffset > 0 {
		s.ScrollOffset = 0
	}

	for _, b := range data {
		if s.inEsc {
			s.escBuf.WriteByte(b)
			bufStr := s.escBuf.String()

			if strings.HasPrefix(bufStr, "]") {
				if b == 0x07 || strings.HasSuffix(bufStr, "\x1b\\") {
					s.inEsc = false
					s.escBuf.Reset()
				}
				continue
			}

			if strings.HasPrefix(bufStr, "[") {
				if len(bufStr) >= 2 && b >= 0x40 && b <= 0x7E {
					params := bufStr[1 : len(bufStr)-1]
					s.handleCSI(params, b)
					s.inEsc = false
					s.escBuf.Reset()
				}
				continue
			}

			if len(bufStr) == 1 && b != '[' && b != ']' && b != '(' && b != ')' {
				switch b {
				case '7':
					s.SavedCursorX, s.SavedCursorY = s.CursorX, s.CursorY
				case '8':
					s.CursorX, s.CursorY = clamp(s.SavedCursorX, 0, s.Cols-1), clamp(s.SavedCursorY, 0, s.Rows-1)
				case 'M':
					if s.CursorY > 0 {
						s.CursorY--
					}
				}
				s.inEsc = false
				s.escBuf.Reset()
				continue
			}
			if len(bufStr) > 64 {
				s.inEsc = false
				s.escBuf.Reset()
			}
			continue
		}

		if b == 0x1b {
			s.inEsc = true
			s.escBuf.Reset()
			continue
		}

		ch := rune(b)
		switch ch {
		case '\n':
			s.CursorY++
			if s.CursorY >= s.Rows {
				s.scrollUp()
			}
		case '\r':
			s.CursorX = 0
		case '\b':
			if s.CursorX > 0 {
				s.CursorX--
			}
		case '\t':
			nextTab := ((s.CursorX / 8) + 1) * 8
			if nextTab >= s.Cols {
				nextTab = s.Cols - 1
			}
			s.CursorX = nextTab
		case 0x07:
		default:
			if ch >= 32 {
				if s.CursorX >= s.Cols {
					s.CursorX = 0
					s.CursorY++
					if s.CursorY >= s.Rows {
						s.scrollUp()
					}
				}
				fg, bg := s.CurFg, s.CurBg
				if s.CurInv {
					fg, bg = bg, fg
				}
				s.Grid[s.CursorY][s.CursorX] = Cell{
					Rune:      ch,
					Fg:        fg,
					Bg:        bg,
					Bold:      s.CurBold,
					Underline: s.CurUnd,
					Inverse:   s.CurInv,
				}
				s.CursorX++
			}
		}
	}
}

func (s *Screen) scrollUp() {
	if !s.InAltScreen && len(s.Grid) > 0 {
		topRow := make([]Cell, len(s.Grid[0]))
		copy(topRow, s.Grid[0])
		s.Scrollback = append(s.Scrollback, topRow)
		if len(s.Scrollback) > MaxScrollback {
			s.Scrollback = s.Scrollback[len(s.Scrollback)-MaxScrollback:]
		}
	}
	copy(s.Grid, s.Grid[1:])
	s.Grid[s.Rows-1] = s.makeBlankRow(s.Cols)
	s.CursorY = s.Rows - 1
}

func (s *Screen) enterAltScreen() {
	if s.InAltScreen {
		return
	}
	s.AltGrid = make([][]Cell, s.Rows)
	for r := 0; r < s.Rows; r++ {
		s.AltGrid[r] = make([]Cell, s.Cols)
		copy(s.AltGrid[r], s.Grid[r])
	}
	s.SavedCursorX, s.SavedCursorY = s.CursorX, s.CursorY
	s.InAltScreen = true
	s.Clear()
}

func (s *Screen) exitAltScreen() {
	if !s.InAltScreen {
		return
	}
	if s.AltGrid != nil {
		s.Resize(len(s.AltGrid), len(s.AltGrid[0]))
		for r := 0; r < s.Rows && r < len(s.AltGrid); r++ {
			copy(s.Grid[r], s.AltGrid[r])
		}
	}
	s.CursorX = clamp(s.SavedCursorX, 0, s.Cols-1)
	s.CursorY = clamp(s.SavedCursorY, 0, s.Rows-1)
	s.InAltScreen = false
	s.AltGrid = nil
}

func (s *Screen) handleCSI(params string, cmd byte) {
	if strings.HasPrefix(params, "?") {
		mode := strings.TrimPrefix(params, "?")
		switch cmd {
		case 'h':
			if mode == "1049" || mode == "47" || mode == "1047" {
				s.enterAltScreen()
			}
		case 'l':
			if mode == "1049" || mode == "47" || mode == "1047" {
				s.exitAltScreen()
			}
		}
		return
	}

	switch cmd {
	case 'J':
		switch params {
		case "", "0":
			for c := s.CursorX; c < s.Cols; c++ {
				s.Grid[s.CursorY][c] = Cell{Rune: ' ', Fg: s.CurFg, Bg: s.CurBg}
			}
			for r := s.CursorY + 1; r < s.Rows; r++ {
				s.Grid[r] = s.makeBlankRow(s.Cols)
			}
		case "1":
			for r := 0; r < s.CursorY; r++ {
				s.Grid[r] = s.makeBlankRow(s.Cols)
			}
			for c := 0; c <= s.CursorX && c < s.Cols; c++ {
				s.Grid[s.CursorY][c] = Cell{Rune: ' ', Fg: s.CurFg, Bg: s.CurBg}
			}
		case "2", "3":
			s.Clear()
		}
	case 'K':
		switch params {
		case "", "0":
			for c := s.CursorX; c < s.Cols; c++ {
				s.Grid[s.CursorY][c] = Cell{Rune: ' ', Fg: s.CurFg, Bg: s.CurBg}
			}
		case "1":
			for c := 0; c <= s.CursorX && c < s.Cols; c++ {
				s.Grid[s.CursorY][c] = Cell{Rune: ' ', Fg: s.CurFg, Bg: s.CurBg}
			}
		case "2":
			s.Grid[s.CursorY] = s.makeBlankRow(s.Cols)
		}
	case 'A':
		n := parseNum(params, 1)
		s.CursorY = clamp(s.CursorY-n, 0, s.Rows-1)
	case 'B':
		n := parseNum(params, 1)
		s.CursorY = clamp(s.CursorY+n, 0, s.Rows-1)
	case 'C':
		n := parseNum(params, 1)
		s.CursorX = clamp(s.CursorX+n, 0, s.Cols-1)
	case 'D':
		n := parseNum(params, 1)
		s.CursorX = clamp(s.CursorX-n, 0, s.Cols-1)
	case 'G':
		c := parseNum(params, 1)
		s.CursorX = clamp(c-1, 0, s.Cols-1)
	case 'd':
		r := parseNum(params, 1)
		s.CursorY = clamp(r-1, 0, s.Rows-1)
	case 'H', 'f':
		parts := strings.Split(params, ";")
		r, c := 1, 1
		if len(parts) > 0 && parts[0] != "" {
			r, _ = strconv.Atoi(parts[0])
		}
		if len(parts) > 1 && parts[1] != "" {
			c, _ = strconv.Atoi(parts[1])
		}
		s.CursorY = clamp(r-1, 0, s.Rows-1)
		s.CursorX = clamp(c-1, 0, s.Cols-1)
	case 'L':
		n := parseNum(params, 1)
		for k := 0; k < n; k++ {
			if s.CursorY < s.Rows-1 {
				copy(s.Grid[s.CursorY+1:], s.Grid[s.CursorY:s.Rows-1])
			}
			s.Grid[s.CursorY] = s.makeBlankRow(s.Cols)
		}
	case 'M':
		n := parseNum(params, 1)
		for k := 0; k < n; k++ {
			if s.CursorY < s.Rows-1 {
				copy(s.Grid[s.CursorY:], s.Grid[s.CursorY+1:])
			}
			s.Grid[s.Rows-1] = s.makeBlankRow(s.Cols)
		}
	case 'P':
		n := parseNum(params, 1)
		row := s.Grid[s.CursorY]
		if s.CursorX+n < s.Cols {
			copy(row[s.CursorX:], row[s.CursorX+n:])
		}
		for c := clamp(s.Cols-n, s.CursorX, s.Cols); c < s.Cols; c++ {
			row[c] = Cell{Rune: ' ', Fg: s.CurFg, Bg: s.CurBg}
		}
	case 's':
		s.SavedCursorX, s.SavedCursorY = s.CursorX, s.CursorY
	case 'u':
		s.CursorX = clamp(s.SavedCursorX, 0, s.Cols-1)
		s.CursorY = clamp(s.SavedCursorY, 0, s.Rows-1)
	case 'm':
		s.applySGR(params)
	}
}

func (s *Screen) applySGR(params string) {
	if params == "" || params == "0" {
		s.CurFg = s.DefaultFg
		s.CurBg = s.DefaultBg
		s.CurBold = false
		s.CurUnd = false
		s.CurInv = false
		return
	}

	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		code, _ := strconv.Atoi(parts[i])
		switch {
		case code == 0:
			s.CurFg = s.DefaultFg
			s.CurBg = s.DefaultBg
			s.CurBold = false
			s.CurUnd = false
			s.CurInv = false
		case code == 1:
			s.CurBold = true
		case code == 4:
			s.CurUnd = true
		case code == 7:
			s.CurInv = true
		case code == 22:
			s.CurBold = false
		case code == 24:
			s.CurUnd = false
		case code == 27:
			s.CurInv = false
		case code >= 30 && code <= 37:
			s.CurFg = ansi16Color(code - 30)
		case code == 39:
			s.CurFg = s.DefaultFg
		case code >= 40 && code <= 47:
			s.CurBg = ansi16Color(code - 40)
		case code == 49:
			s.CurBg = s.DefaultBg
		case code >= 90 && code <= 97:
			s.CurFg = ansi16Color(code - 90 + 8)
		case code >= 100 && code <= 107:
			s.CurBg = ansi16Color(code - 100 + 8)
		case code == 38 || code == 48:
			isFg := (code == 38)
			if i+1 < len(parts) {
				mode, _ := strconv.Atoi(parts[i+1])
				if mode == 5 && i+2 < len(parts) {
					idx, _ := strconv.Atoi(parts[i+2])
					col := ansi256Color(idx)
					if isFg {
						s.CurFg = col
					} else {
						s.CurBg = col
					}
					i += 2
				} else if mode == 2 && i+4 < len(parts) {
					r, _ := strconv.Atoi(parts[i+2])
					g, _ := strconv.Atoi(parts[i+3])
					b, _ := strconv.Atoi(parts[i+4])
					col := color.RGBA{uint8(clamp(r, 0, 255)), uint8(clamp(g, 0, 255)), uint8(clamp(b, 0, 255)), 255}
					if isFg {
						s.CurFg = col
					} else {
						s.CurBg = col
					}
					i += 4
				}
			}
		}
	}
}

func ansi16Color(idx int) color.RGBA {
	table := [16]color.RGBA{
		{30, 32, 44, 255},
		{255, 85, 85, 255},
		{80, 250, 123, 255},
		{241, 250, 140, 255},
		{100, 170, 255, 255},
		{255, 121, 198, 255},
		{139, 233, 253, 255},
		{220, 224, 235, 255},
		{98, 114, 164, 255},
		{255, 110, 110, 255},
		{105, 255, 148, 255},
		{255, 255, 165, 255},
		{140, 195, 255, 255},
		{255, 146, 223, 255},
		{164, 255, 255, 255},
		{255, 255, 255, 255},
	}
	if idx < 0 || idx >= 16 {
		return table[7]
	}
	return table[idx]
}

func ansi256Color(idx int) color.RGBA {
	if idx < 16 {
		return ansi16Color(idx)
	}
	if idx >= 232 {
		v := uint8(8 + (idx-232)*10)
		return color.RGBA{v, v, v, 255}
	}
	idx -= 16
	r := idx / 36
	g := (idx % 36) / 6
	b := idx % 6
	conv := func(v int) uint8 {
		if v == 0 {
			return 0
		}
		return uint8(55 + v*40)
	}
	return color.RGBA{conv(r), conv(g), conv(b), 255}
}

func parseNum(s string, def int) int {
	if s == "" {
		return def
	}
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		return def
	}
	return v
}

func clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
