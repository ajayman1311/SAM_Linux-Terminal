package shell

import (
	"ajay-terminal/pkg/config"
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Stage struct {
	Args       []string
	InputFile  string
	OutputFile string
	Append     bool
}

type BgJob struct {
	ID      int
	Command string
	Cmd     *exec.Cmd
	Running bool
}

var (
	jobsMu   sync.Mutex
	bgJobs   []*BgJob
	nextJob  = 1
	recMu    sync.Mutex
	recFile  *os.File
	recStart time.Time
)

type SessionEvent struct {
	DelayMs int64  `json:"delay_ms"`
	Text    string `json:"text"`
}

func RecordOutput(text string) {
	recMu.Lock()
	defer recMu.Unlock()
	if recFile == nil {
		return
	}
	ev := SessionEvent{
		DelayMs: time.Since(recStart).Milliseconds(),
		Text:    text,
	}
	if b, err := json.Marshal(ev); err == nil {
		_, _ = recFile.WriteString(string(b) + "\n")
	}
}

func PrintStartupBanner(cfg config.ThemeConfig) {
	if !cfg.ShowBanner {
		return
	}
	host, _ := os.Hostname()
	cwd, _ := os.Getwd()
	ip := getLocalIP()
	fmt.Printf("\033[1;36m====================================================\033[0m\n")
	fmt.Printf("  \033[1;32m%s\033[0m | Host: \033[1;33m%s\033[0m | OS: %s/%s\n", strings.ToUpper(cfg.ShellName), host, runtime.GOOS, runtime.GOARCH)
	fmt.Printf("  IP: \033[1;35m%s\033[0m | CWD: %s\n", ip, cwd)
	fmt.Printf("  Press \033[1;33m!\033[0m for 60 Built-in Commands\n")
	fmt.Printf("\033[1;36m====================================================\033[0m\n")
}

func getLocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "127.0.0.1"
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && ipnet.IP.To4() != nil {
			return ipnet.IP.String()
		}
	}
	return "127.0.0.1"
}

func Execute(line string, cfg *config.ThemeConfig) error {
	start := time.Now()
	err := executeInner(line, cfg)
	elapsed := time.Since(start)
	if elapsed >= 2*time.Second {
		fmt.Printf("\033[1;33m[took %.2fs]\033[0m\n", elapsed.Seconds())
	}
	return err
}

func executeInner(line string, cfg *config.ThemeConfig) error {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil
	}

	if IsBangCommand(trimmed) {
		return ExecuteBangCommand(trimmed, cfg)
	}

	runInBg := false
	if strings.HasSuffix(trimmed, " &") || strings.HasSuffix(trimmed, "&") {
		runInBg = true
		trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, "&"))
	}

	fields := strings.Fields(trimmed)
	if len(fields) > 0 {
		if expanded, ok := cfg.Aliases[fields[0]]; ok {
			trimmed = expanded + strings.TrimPrefix(trimmed, fields[0])
		}
	}

	stages, err := parsePipeline(trimmed)
	if err != nil || len(stages) == 0 {
		return err
	}

	if len(stages) == 1 && len(stages[0].Args) > 0 {
		cmdName := stages[0].Args[0]
		args := stages[0].Args[1:]

		switch cmdName {
		case "exit":
			os.Exit(0)
		case "clear":
			fmt.Print("\x1b[2J\x1b[H")
			return nil
		case "help":
			fmt.Println("Built-in Commands:")
			fmt.Println("  !                       - Open 60 built-in commands interactive list")
			fmt.Println("  learn <task phrase>     - Search Google in background & save to JSON buffer")
			fmt.Println("  cd, pwd, export, history, clear, exit")
			fmt.Println("  alias [name=cmd]        - View or create command shortcuts")
			fmt.Println("  jobs / fg [id] / bg [id]- Background process control (run with '&')")
			fmt.Println("  serve [port]            - Instant HTTP file server in current folder")
			fmt.Println("  sam-db <file>           - Interactive CSV / JSON / SQLite table viewer")
			fmt.Println("  rec <file> / replay <f> - Record or replay terminal session")
			return nil
		case "cd":
			target := os.Getenv("HOME")
			if len(args) > 0 {
				target = args[0]
			}
			return os.Chdir(target)
		case "pwd":
			dir, err := os.Getwd()
			if err == nil {
				fmt.Println(dir)
				RecordOutput(dir + "\n")
			}
			return err
		case "export":
			for _, arg := range args {
				kv := strings.SplitN(arg, "=", 2)
				if len(kv) == 2 {
					_ = os.Setenv(kv[0], kv[1])
				}
			}
			return nil
		case "alias":
			if len(args) == 0 {
				for k, v := range cfg.Aliases {
					fmt.Printf("alias %s='%s'\n", k, v)
				}
				return nil
			}
			joined := strings.Join(args, " ")
			kv := strings.SplitN(joined, "=", 2)
			if len(kv) == 2 {
				cfg.Aliases[strings.TrimSpace(kv[0])] = strings.Trim(strings.TrimSpace(kv[1]), "'\"")
				_ = config.Save(*cfg)
			}
			return nil
		case "unalias":
			if len(args) > 0 {
				delete(cfg.Aliases, args[0])
				_ = config.Save(*cfg)
			}
			return nil
		case "jobs":
			jobsMu.Lock()
			defer jobsMu.Unlock()
			if len(bgJobs) == 0 {
				fmt.Println("(No background jobs)")
				return nil
			}
			for _, j := range bgJobs {
				status := "Running"
				if !j.Running {
					status = "Done"
				}
				fmt.Printf("[%d] %-8s PID=%d  %s\n", j.ID, status, j.Cmd.Process.Pid, j.Command)
			}
			return nil
		case "fg":
			return bringJobForeground(args)
		case "bg":
			return resumeJobBackground(args)
		case "serve":
			port := "8080"
			if len(args) > 0 {
				port = args[0]
			}
			return startHTTPServer(port)
		case "ai":
			if len(args) == 0 {
				return fmt.Errorf("usage: ai <describe what you want to do>")
			}
			return HandleConversationalAgent(strings.Join(args, " "), cfg)
		case "rec":
			if len(args) == 0 {
				return fmt.Errorf("usage: rec <session.rec | stop>")
			}
			return handleRecord(args[0])
		case "replay":
			if len(args) == 0 {
				return fmt.Errorf("usage: replay <session.rec>")
			}
			return handleReplay(args[0])
		case "history":
			home, _ := os.UserHomeDir()
			data, err := os.ReadFile(filepath.Join(home, ".sam_linux_history"))
			if err != nil {
				fmt.Println("(No history yet)")
				return nil
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			for i, l := range lines {
				fmt.Printf("  %3d  %s\n", i+1, l)
			}
			return nil
		case "sam-db":
			if len(args) < 1 {
				return fmt.Errorf("usage: sam-db <data.csv | data.json | data.db>")
			}
			return RenderDBTable(args[0])
		case "open", "run":
			if len(args) < 1 {
				return fmt.Errorf("usage: %s <file_path>", cmdName)
			}
			return openOrRunPath(args[0], args[1:])
		}

		if strings.Contains(cmdName, "/") || strings.HasPrefix(cmdName, ".") {
			if info, err := os.Stat(cmdName); err == nil && !info.IsDir() {
				return openOrRunPath(cmdName, args)
			}
		}
	}

	var cmds []*exec.Cmd
	var filesToClose []*os.File
	defer func() {
		for _, f := range filesToClose {
			_ = f.Close()
		}
	}()

	for _, st := range stages {
		if len(st.Args) == 0 {
			continue
		}
		cmd := exec.Command(st.Args[0], st.Args[1:]...)
		cmd.Stderr = os.Stderr

		if st.InputFile != "" {
			f, err := os.Open(st.InputFile)
			if err != nil {
				return err
			}
			filesToClose = append(filesToClose, f)
			cmd.Stdin = f
		}

		if st.OutputFile != "" {
			flags := os.O_CREATE | os.O_WRONLY
			if st.Append {
				flags |= os.O_APPEND
			} else {
				flags |= os.O_TRUNC
			}
			f, err := os.OpenFile(st.OutputFile, flags, 0644)
			if err != nil {
				return err
			}
			filesToClose = append(filesToClose, f)
			cmd.Stdout = f
		}

		cmds = append(cmds, cmd)
	}

	if len(cmds) == 0 {
		return nil
	}

	for i := 0; i < len(cmds)-1; i++ {
		pipeOut, err := cmds[i].StdoutPipe()
		if err != nil {
			return err
		}
		if cmds[i+1].Stdin == nil {
			cmds[i+1].Stdin = pipeOut
		}
	}

	if cmds[0].Stdin == nil && !runInBg {
		cmds[0].Stdin = os.Stdin
	}
	if cmds[len(cmds)-1].Stdout == nil {
		cmds[len(cmds)-1].Stdout = os.Stdout
	}

	for _, cmd := range cmds {
		if err := cmd.Start(); err != nil {
			return err
		}
	}

	if runInBg {
		lastCmd := cmds[len(cmds)-1]
		jobsMu.Lock()
		job := &BgJob{ID: nextJob, Command: trimmed, Cmd: lastCmd, Running: true}
		nextJob++
		bgJobs = append(bgJobs, job)
		jobsMu.Unlock()
		fmt.Printf("[%d] %d\n", job.ID, lastCmd.Process.Pid)
		go func(j *BgJob) {
			_ = j.Cmd.Wait()
			jobsMu.Lock()
			j.Running = false
			jobsMu.Unlock()
		}(job)
		return nil
	}

	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			return err
		}
	}
	return nil
}

func bringJobForeground(args []string) error {
	jobsMu.Lock()
	var target *BgJob
	if len(args) > 0 {
		id, _ := strconv.Atoi(args[0])
		for _, j := range bgJobs {
			if j.ID == id && j.Running {
				target = j
				break
			}
		}
	} else {
		for i := len(bgJobs) - 1; i >= 0; i-- {
			if bgJobs[i].Running {
				target = bgJobs[i]
				break
			}
		}
	}
	jobsMu.Unlock()
	if target == nil {
		return fmt.Errorf("fg: no active background job")
	}
	fmt.Printf("Bringing [%d] %s to foreground...\n", target.ID, target.Command)
	_ = target.Cmd.Process.Signal(syscall.SIGCONT)
	return target.Cmd.Wait()
}

func resumeJobBackground(args []string) error {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	for i := len(bgJobs) - 1; i >= 0; i-- {
		if bgJobs[i].Running {
			_ = bgJobs[i].Cmd.Process.Signal(syscall.SIGCONT)
			fmt.Printf("[%d]+ %s &\n", bgJobs[i].ID, bgJobs[i].Command)
			return nil
		}
	}
	return fmt.Errorf("bg: no stopped job")
}

func startHTTPServer(port string) error {
	dir, _ := os.Getwd()
	ip := getLocalIP()
	fmt.Printf("\033[1;32mServing %s on http://%s:%s (Press Ctrl+C to stop)\033[0m\n", dir, ip, port)
	srv := &http.Server{
		Addr:    ":" + port,
		Handler: http.FileServer(http.Dir(dir)),
	}
	return srv.ListenAndServe()
}

func handleNaturalLanguage(prompt string, cfg *config.ThemeConfig) error {
	q := strings.ToLower(prompt)
	suggested := ""

	switch {
	case strings.Contains(q, "python") && (strings.Contains(q, "find") || strings.Contains(q, "list")):
		suggested = "find . -maxdepth 3 -name '*.py'"
	default:
		suggested = "ls -lh"
	}

	fmt.Printf("\033[1;36mSuggested Command:\033[0m \033[1;33m%s\033[0m\nRun this? [y/N]: ", suggested)
	reader := bufio.NewReader(os.Stdin)
	ans, _ := reader.ReadString('\n')
	if strings.ToLower(strings.TrimSpace(ans)) == "y" {
		return Execute(suggested, cfg)
	}
	return nil
}

func handleRecord(arg string) error {
	recMu.Lock()
	defer recMu.Unlock()
	if arg == "stop" {
		if recFile != nil {
			_ = recFile.Close()
			recFile = nil
			fmt.Println("Session recording saved.")
		}
		return nil
	}
	f, err := os.Create(arg)
	if err != nil {
		return err
	}
	recFile = f
	recStart = time.Now()
	fmt.Printf("Recording session to %s (type 'rec stop' to finish)\n", arg)
	return nil
}

func handleReplay(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var lastDelay int64
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var ev SessionEvent
		if err := json.Unmarshal([]byte(line), &ev); err == nil {
			wait := ev.DelayMs - lastDelay
			if wait > 0 && wait < 3000 {
				time.Sleep(time.Duration(wait) * time.Millisecond)
			}
			lastDelay = ev.DelayMs
			fmt.Print(ev.Text)
		}
	}
	fmt.Println("\n[Replay finished]")
	return nil
}

func openOrRunPath(path string, extraArgs []string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("file not found: %s", path)
	}
	if info.IsDir() {
		return os.Chdir(path)
	}

	ext := strings.ToLower(filepath.Ext(path))
	var cmd *exec.Cmd

	switch ext {
	case ".py":
		args := append([]string{path}, extraArgs...)
		cmd = exec.Command("python3", args...)
	case ".go":
		args := append([]string{"run", path}, extraArgs...)
		cmd = exec.Command("go", args...)
	case ".sh":
		args := append([]string{path}, extraArgs...)
		cmd = exec.Command("bash", args...)
	case ".js":
		args := append([]string{path}, extraArgs...)
		cmd = exec.Command("node", args...)
	case ".csv", ".json", ".db", ".sqlite":
		return RenderDBTable(path)
	default:
		if info.Mode()&0111 != 0 {
			cmd = exec.Command(path, extraArgs...)
		} else {
			cmd = exec.Command("xdg-open", path)
		}
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func parsePipeline(line string) ([]Stage, error) {
	tokens := tokenize(line)
	var stages []Stage
	var cur Stage

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok {
		case "|":
			stages = append(stages, cur)
			cur = Stage{}
		case ">", ">>":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("syntax error near %s", tok)
			}
			cur.OutputFile = tokens[i+1]
			cur.Append = (tok == ">>")
			i++
		case "<":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("syntax error near <")
			}
			cur.InputFile = tokens[i+1]
			i++
		default:
			expanded := expandToken(tok)
			cur.Args = append(cur.Args, expanded...)
		}
	}
	if len(cur.Args) > 0 || cur.InputFile != "" || cur.OutputFile != "" {
		stages = append(stages, cur)
	}
	return stages, nil
}

func tokenize(line string) []string {
	var tokens []string
	var cur strings.Builder
	var quote rune

	for i := 0; i < len(line); i++ {
		ch := rune(line[i])
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				cur.WriteRune(ch)
			}
			continue
		}

		switch ch {
		case '\'', '"':
			quote = ch
		case ' ', '\t':
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		case '|', '<':
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			tokens = append(tokens, string(ch))
		case '>':
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			if i+1 < len(line) && line[i+1] == '>' {
				tokens = append(tokens, ">>")
				i++
			} else {
				tokens = append(tokens, ">")
			}
		default:
			cur.WriteRune(ch)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func expandToken(tok string) []string {
	tok = os.ExpandEnv(tok)
	if strings.ContainsAny(tok, "*?[") {
		if matches, err := filepath.Glob(tok); err == nil && len(matches) > 0 {
			return matches
		}
	}
	return []string{tok}
}
