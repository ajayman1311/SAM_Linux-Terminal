package shell

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const (
	tcgets = 0x5401
	tcsets = 0x5402
)

type termios struct {
	Iflag  uint32
	Oflag  uint32
	Cflag  uint32
	Lflag  uint32
	Line   uint8
	Cc     [32]uint8
	Ispeed uint32
	Ospeed uint32
}

type LineEditor struct {
	History  []string
	histIdx  int
	histFile string
}

func NewLineEditor() *LineEditor {
	home, _ := os.UserHomeDir()
	hFile := filepath.Join(home, ".sam_linux_history")
	le := &LineEditor{
		History:  make([]string, 0, 1000),
		histFile: hFile,
	}
	le.loadHistory()
	return le
}

func (le *LineEditor) loadHistory() {
	data, err := os.ReadFile(le.histFile)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !isSensitiveCommand(line) {
			le.History = append(le.History, line)
		}
	}
}

func (le *LineEditor) saveHistory(line string) {
	line = strings.TrimSpace(line)
	if line == "" || isSensitiveCommand(line) {
		return
	}
	if len(le.History) > 0 && le.History[len(le.History)-1] == line {
		return
	}
	le.History = append(le.History, line)
	f, err := os.OpenFile(le.histFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err == nil {
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	}
}

func isSensitiveCommand(line string) bool {
	lower := strings.ToLower(line)
	blockedKeywords := []string{
		"passwd", "password", "pass=", "pwd=", "secret", "token",
		"api_key", "apikey", "auth", "login", "mysql -p", "psql ",
		"chpasswd", "openssl", "sshpass",
	}
	for _, kw := range blockedKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func enableRawMode(fd uintptr) (*termios, error) {
	var orig termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, tcgets, uintptr(unsafe.Pointer(&orig))); errno != 0 {
		return nil, errno
	}
	raw := orig
	raw.Lflag &^= syscall.ECHO | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Iflag &^= syscall.IXON | syscall.ICRNL
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0

	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, tcsets, uintptr(unsafe.Pointer(&raw))); errno != 0 {
		return nil, errno
	}
	return &orig, nil
}

func restoreMode(fd uintptr, orig *termios) {
	if orig != nil {
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, fd, tcsets, uintptr(unsafe.Pointer(orig)))
	}
}

func (le *LineEditor) ReadLine(prompt string, aliases map[string]string) (string, error) {
	fd := os.Stdin.Fd()
	orig, err := enableRawMode(fd)
	if err != nil {
		return "", err
	}
	defer restoreMode(fd, orig)

	fmt.Print(prompt)
	var buf []rune
	cursor := 0
	le.histIdx = len(le.History)

	b := make([]byte, 1)
	for {
		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			return "", err
		}

		ch := b[0]

		// Instant '!' Built-in Command Palette when typed at start of empty prompt
		if ch == '!' && len(buf) == 0 {
			restoreMode(fd, orig)
			chosen := InteractiveBangSelector()
			orig, _ = enableRawMode(fd)
			if chosen != "" {
				buf = []rune(chosen + " ")
				cursor = len(buf)
			}
			le.redraw(prompt, buf, cursor, aliases)
			continue
		}

		switch ch {
		case '\r', '\n':
			fmt.Printf("\r\x1b[K%s%s\r\n", prompt, string(buf))
			line := string(buf)
			le.saveHistory(line)
			return line, nil

		case 0x01:
			cursor = 0
			le.redraw(prompt, buf, cursor, aliases)

		case 0x05:
			cursor = len(buf)
			le.redraw(prompt, buf, cursor, aliases)

		case 0x15:
			buf = buf[cursor:]
			cursor = 0
			le.redraw(prompt, buf, cursor, aliases)

		case 0x0b:
			buf = buf[:cursor]
			le.redraw(prompt, buf, cursor, aliases)

		case 0x17:
			if cursor > 0 {
				idx := cursor - 1
				for idx > 0 && buf[idx] == ' ' {
					idx--
				}
				for idx > 0 && buf[idx-1] != ' ' {
					idx--
				}
				buf = append(buf[:idx], buf[cursor:]...)
				cursor = idx
				le.redraw(prompt, buf, cursor, aliases)
			}

		case 0x12:
			found := le.reverseSearch()
			if found != "" {
				buf = []rune(found)
				cursor = len(buf)
			}
			le.redraw(prompt, buf, cursor, aliases)

		case 0x03:
			fmt.Print("^C\r\n")
			return "", nil

		case 0x04:
			if len(buf) == 0 {
				return "exit", nil
			}
			if cursor < len(buf) {
				buf = append(buf[:cursor], buf[cursor+1:]...)
				le.redraw(prompt, buf, cursor, aliases)
			}

		case 0x7f, 0x08:
			if cursor > 0 {
				buf = append(buf[:cursor-1], buf[cursor:]...)
				cursor--
				le.redraw(prompt, buf, cursor, aliases)
			}

		case '\t':
			completed := le.smartComplete(string(buf[:cursor]), aliases)
			if completed != "" {
				ins := []rune(completed)
				buf = append(buf[:cursor], append(ins, buf[cursor:]...)...)
				cursor += len(ins)
			}
			le.redraw(prompt, buf, cursor, aliases)

		case 0x1b:
			seq := make([]byte, 2)
			_, _ = os.Stdin.Read(seq)
			if seq[0] == '[' {
				switch seq[1] {
				case 'A':
					if le.histIdx > 0 {
						le.histIdx--
						buf = []rune(le.History[le.histIdx])
						cursor = len(buf)
						le.redraw(prompt, buf, cursor, aliases)
					}
				case 'B':
					if le.histIdx < len(le.History)-1 {
						le.histIdx++
						buf = []rune(le.History[le.histIdx])
					} else {
						le.histIdx = len(le.History)
						buf = nil
					}
					cursor = len(buf)
					le.redraw(prompt, buf, cursor, aliases)
				case 'C':
					if cursor < len(buf) {
						cursor++
						le.redraw(prompt, buf, cursor, aliases)
					}
				case 'D':
					if cursor > 0 {
						cursor--
						le.redraw(prompt, buf, cursor, aliases)
					}
				case 'H':
					cursor = 0
					le.redraw(prompt, buf, cursor, aliases)
				case 'F':
					cursor = len(buf)
					le.redraw(prompt, buf, cursor, aliases)
				}
			}

		default:
			if ch >= 32 {
				buf = append(buf[:cursor], append([]rune{rune(ch)}, buf[cursor:]...)...)
				cursor++
				le.redraw(prompt, buf, cursor, aliases)
			}
		}
	}
}

func (le *LineEditor) reverseSearch() string {
	var query []rune
	matched := ""
	b := make([]byte, 1)

	for {
		matched = ""
		qStr := string(query)
		for i := len(le.History) - 1; i >= 0; i-- {
			if strings.Contains(strings.ToLower(le.History[i]), strings.ToLower(qStr)) {
				matched = le.History[i]
				break
			}
		}
		fmt.Printf("\r\x1b[K\033[1;33m(reverse-i-search)\033[0m `%s`: %s", qStr, matched)

		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			return ""
		}
		ch := b[0]
		if ch == '\r' || ch == '\n' {
			return matched
		}
		if ch == 0x03 || ch == 0x1b {
			return ""
		}
		if ch == 0x7f || ch == 0x08 {
			if len(query) > 0 {
				query = query[:len(query)-1]
			}
			continue
		}
		if ch >= 32 {
			query = append(query, rune(ch))
		}
	}
}

func (le *LineEditor) redraw(prompt string, buf []rune, cursor int, aliases map[string]string) {
	highlighted := highlightSyntax(string(buf), aliases)
	fmt.Printf("\r\x1b[K%s%s", prompt, highlighted)
	moveBack := len(buf) - cursor
	if moveBack > 0 {
		fmt.Printf("\x1b[%dD", moveBack)
	}
}

func highlightSyntax(line string, aliases map[string]string) string {
	if strings.TrimSpace(line) == "" {
		return line
	}
	leadSpaces := len(line) - len(strings.TrimLeft(line, " "))
	trimmed := line[leadSpaces:]
	spaceIdx := strings.IndexByte(trimmed, ' ')

	cmdWord := trimmed
	rest := ""
	if spaceIdx != -1 {
		cmdWord = trimmed[:spaceIdx]
		rest = trimmed[spaceIdx:]
	}

	colorCode := "\033[1;31m"
	if strings.HasPrefix(cmdWord, "!") {
		colorCode = "\033[1;33m" // Yellow for '!' built-in commands
	} else if isCommandValid(cmdWord, aliases) {
		colorCode = "\033[1;32m"
	} else if IsNaturalChatOrTask(line, aliases) {
		colorCode = "\033[1;36m" // Cyan for natural chat/tasks
	}
	return strings.Repeat(" ", leadSpaces) + colorCode + cmdWord + "\033[0m" + rest
}

func isCommandValid(cmd string, aliases map[string]string) bool {
	if strings.HasPrefix(cmd, "!") {
		return true
	}
	builtins := map[string]bool{
		"exit": true, "cd": true, "pwd": true, "export": true, "history": true,
		"alias": true, "unalias": true, "jobs": true, "fg": true, "bg": true,
		"serve": true, "sam-db": true, "open": true, "run": true, "ai": true,
		"rec": true, "replay": true, "clear": true, "help": true, "learn": true,
	}
	if builtins[cmd] {
		return true
	}
	if _, ok := aliases[cmd]; ok {
		return true
	}
	if strings.Contains(cmd, "/") || strings.HasPrefix(cmd, ".") {
		if _, err := os.Stat(cmd); err == nil {
			return true
		}
	}
	if _, err := exec.LookPath(cmd); err == nil {
		return true
	}
	return false
}

func (le *LineEditor) smartComplete(beforeCursor string, aliases map[string]string) string {
	fields := strings.Fields(beforeCursor)
	isFirstWord := len(fields) == 0 || (len(fields) == 1 && !strings.HasSuffix(beforeCursor, " "))
	prefix := ""
	if len(fields) > 0 && !strings.HasSuffix(beforeCursor, " ") {
		prefix = fields[len(fields)-1]
	}

	var matches []string
	seen := make(map[string]bool)

	if isFirstWord && strings.HasPrefix(prefix, "!") {
		for _, c := range Builtin60Registry {
			if strings.HasPrefix(c.Name, prefix) && !seen[c.Name] {
				seen[c.Name] = true
				matches = append(matches, c.Name)
			}
		}
	} else if isFirstWord && !strings.Contains(prefix, "/") && !strings.HasPrefix(prefix, ".") {
		builtins := []string{"cd", "pwd", "export", "history", "alias", "jobs", "fg", "bg", "serve", "sam-db", "open", "run", "ai", "rec", "replay", "clear", "help", "exit"}
		for _, b := range builtins {
			if strings.HasPrefix(b, prefix) && !seen[b] {
				seen[b] = true
				matches = append(matches, b)
			}
		}
		for a := range aliases {
			if strings.HasPrefix(a, prefix) && !seen[a] {
				seen[a] = true
				matches = append(matches, a)
			}
		}
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				name := e.Name()
				if strings.HasPrefix(name, prefix) && !seen[name] {
					seen[name] = true
					matches = append(matches, name)
				}
			}
		}
	}

	pathMatches, _ := filepath.Glob(prefix + "*")
	for _, pm := range pathMatches {
		if !seen[pm] {
			seen[pm] = true
			matches = append(matches, pm)
		}
	}

	if len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)

	if len(matches) == 1 {
		suffix := strings.TrimPrefix(matches[0], prefix)
		if info, err := os.Stat(matches[0]); err == nil && info.IsDir() {
			suffix += "/"
		} else {
			suffix += " "
		}
		return suffix
	}

	common := commonPrefix(matches)
	if len(common) > len(prefix) {
		return strings.TrimPrefix(common, prefix)
	}

	limit := len(matches)
	if limit > 30 {
		limit = 30
	}
	fmt.Printf("\r\n%s\r\n", strings.Join(matches[:limit], "  "))
	return ""
}

func commonPrefix(strs []string) string {
	if len(strs) == 0 {
		return ""
	}
	p := strs[0]
	for _, s := range strs[1:] {
		for !strings.HasPrefix(s, p) {
			p = p[:len(p)-1]
			if p == "" {
				return ""
			}
		}
	}
	return p
}
