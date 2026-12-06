package shell

import (
	"ajay-terminal/pkg/config"
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

type AgentAction struct {
	Reply     string
	Command   string
	NeedsSudo bool
}

func IsNaturalChatOrTask(line string, aliases map[string]string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "!") {
		return false
	}
	if strings.ContainsAny(trimmed, "|><;&") {
		return false
	}
	fields := strings.Fields(trimmed)
	first := fields[0]

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "sam ") || strings.HasPrefix(lower, "sam,") || strings.HasPrefix(lower, "ai ") {
		return true
	}

	chatWords := map[string]bool{
		"in": true, "my": true, "the": true, "all": true, "for": true, "me": true,
		"please": true, "system": true, "files": true, "file": true, "folder": true,
		"hai": true, "karo": true, "dikhao": true, "dhundho": true, "banao": true,
		"kaise": true, "kya": true, "are": true, "you": true, "is": true, "what": true,
	}
	hasChatWord := false
	for _, w := range fields[1:] {
		if chatWords[strings.ToLower(w)] {
			hasChatWord = true
			break
		}
	}

	if !hasChatWord && isCommandValid(first, aliases) {
		return false
	}

	if len(fields) >= 2 {
		return true
	}

	greetings := map[string]bool{
		"hi": true, "hello": true, "hey": true, "namaste": true, "kaise": true,
		"hii": true, "helo": true, "thanks": true, "shukriya": true,
	}
	return greetings[strings.ToLower(first)]
}

func HandleConversationalAgent(input string, cfg *config.ThemeConfig) error {
	clean := strings.TrimSpace(input)
	lower := strings.ToLower(clean)
	for _, prefix := range []string{"sam,", "sam ", "ai "} {
		if strings.HasPrefix(lower, prefix) {
			clean = strings.TrimSpace(clean[len(prefix):])
			lower = strings.ToLower(clean)
			break
		}
	}

	action := planSystemAction(clean, lower)

	fmt.Printf("\r\n\033[1;36m[Sam Assistant]:\033[0m %s\r\n", action.Reply)
	if action.Command == "" {
		return nil
	}

	fmt.Printf("\033[1;33mProposed Command:\033[0m \033[1;32m%s\033[0m\r\n", action.Command)

	pass, ok := promptSystemPassword()
	if !ok {
		fmt.Println("\033[1;31m[Cancelled]:\033[0m System password verification failed or aborted.")
		return nil
	}

	fmt.Println("\033[1;32m[Authorized]:\033[0m Executing task...")
	if action.NeedsSudo {
		return runWithSudoPassword(action.Command, pass)
	}
	return Execute(action.Command, cfg)
}

func promptSystemPassword() (string, bool) {
	user := os.Getenv("USER")
	if user == "" {
		user = "user"
	}
	fmt.Printf("\033[1;35m[sudo] password for %s to execute:\033[0m ", user)

	fd := os.Stdin.Fd()
	orig, err := enableRawMode(fd)
	if err != nil {
		reader := bufio.NewReader(os.Stdin)
		p, _ := reader.ReadString('\n')
		p = strings.TrimSpace(p)
		if p == "" {
			return "", false
		}
		return p, verifyLinuxPassword(p)
	}

	var pass []rune
	b := make([]byte, 1)
	for {
		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			restoreMode(fd, orig)
			fmt.Print("\r\n")
			return "", false
		}
		ch := b[0]
		if ch == '\r' || ch == '\n' {
			restoreMode(fd, orig)
			fmt.Print("\r\n")
			break
		}
		if ch == 0x03 || ch == 0x1b {
			restoreMode(fd, orig)
			fmt.Print("\r\n")
			return "", false
		}
		if ch == 0x7f || ch == 0x08 {
			if len(pass) > 0 {
				pass = pass[:len(pass)-1]
			}
			continue
		}
		if ch >= 32 {
			pass = append(pass, rune(ch))
		}
	}

	pwdStr := string(pass)
	if pwdStr == "" {
		return "", false
	}
	return pwdStr, verifyLinuxPassword(pwdStr)
}

func verifyLinuxPassword(password string) bool {
	cmd := exec.Command("sudo", "-k", "-S", "-v")
	cmd.Stdin = strings.NewReader(password + "\n")
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run() == nil
}

func runWithSudoPassword(commandStr, password string) error {
	cmd := exec.Command("sudo", "-S", "bash", "-c", commandStr)
	cmd.Stdin = strings.NewReader(password + "\n")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func planSystemAction(raw, q string) AgentAction {
	// 1. Conversational Greetings
	if q == "hi" || q == "hello" || q == "hey" || q == "namaste" || q == "hii" || strings.Contains(q, "kaise ho") || strings.Contains(q, "how are you") {
		return AgentAction{
			Reply: "Namaste Ajay! Main bilkul badhiya hoon. Batao system mein kya kaam karna hai—ya '!' type karke 60 built-in commands dekhein!",
		}
	}
	if strings.Contains(q, "who are you") || strings.Contains(q, "tum kaun ho") || strings.Contains(q, "kya kar sakte") {
		return AgentAction{
			Reply: "Main Sam Terminal ka built-in assistant hoon. Aap mujhse normal Hinglish/English mein task bol sakte hain, '!' se 60 built-in commands use kar sakte hain.",
		}
	}
	if strings.Contains(q, "thank") || strings.Contains(q, "shukriya") {
		return AgentAction{
			Reply: "Welcome! Koi aur kaam ho toh zaroor batana.",
		}
	}

	// 2. Package Management
	if strings.Contains(q, "update") && (strings.Contains(q, "system") || strings.Contains(q, "apt") || strings.Contains(q, "package") || strings.Contains(q, "kali")) {
		return AgentAction{
			Reply:     "System packages update karne ja raha hoon.",
			Command:   "apt update && apt upgrade -y",
			NeedsSudo: true,
		}
	}
	if m := regexp.MustCompile(`(?:install|setup)\s+([a-zA-Z0-9._+-]+)`).FindStringSubmatch(q); len(m) == 2 {
		pkg := m[1]
		return AgentAction{
			Reply:     fmt.Sprintf("'%s' package install karne ke liye command taiyar hai.", pkg),
			Command:   fmt.Sprintf("apt update && apt install -y %s", pkg),
			NeedsSudo: true,
		}
	}
	if m := regexp.MustCompile(`(?:remove|uninstall|delete package)\s+([a-zA-Z0-9._+-]+)`).FindStringSubmatch(q); len(m) == 2 {
		pkg := m[1]
		return AgentAction{
			Reply:     fmt.Sprintf("'%s' package remove karne ja raha hoon.", pkg),
			Command:   fmt.Sprintf("apt remove -y %s", pkg),
			NeedsSudo: true,
		}
	}

	// 3. Service Management
	if m := regexp.MustCompile(`(?:restart|start|stop|status)\s+(?:service\s+)?([a-zA-Z0-9._-]+)`).FindStringSubmatch(q); len(m) == 2 {
		svc := m[1]
		act := "status"
		if strings.Contains(q, "restart") {
			act = "restart"
		} else if strings.Contains(q, "start") {
			act = "start"
		} else if strings.Contains(q, "stop") {
			act = "stop"
		}
		return AgentAction{
			Reply:     fmt.Sprintf("'%s' service par '%s' action chalaunga.", svc, act),
			Command:   fmt.Sprintf("systemctl %s %s", act, svc),
			NeedsSudo: act != "status",
		}
	}

	// 4. Kill Port
	if m := regexp.MustCompile(`(?:kill|stop|close)\s+port\s+(\d+)`).FindStringSubmatch(q); len(m) == 2 {
		port := m[1]
		return AgentAction{
			Reply:     fmt.Sprintf("Port %s par chalne wale process ko band karne ja raha hoon.", port),
			Command:   fmt.Sprintf("fuser -k %s/tcp", port),
			NeedsSudo: true,
		}
	}

	// 5. Files & Folders
	if m := regexp.MustCompile(`(?:create|make|banao)\s+(?:a\s+)?(?:folder|directory|dir)\s+(?:named\s+)?([a-zA-Z0-9._/-]+)`).FindStringSubmatch(q); len(m) == 2 {
		dir := m[1]
		return AgentAction{
			Reply:     fmt.Sprintf("'%s' naam ka naya folder banaunga.", dir),
			Command:   fmt.Sprintf("mkdir -p %s && ls -ld %s", dir, dir),
			NeedsSudo: false,
		}
	}
	if strings.Contains(q, "python") && (strings.Contains(q, "find") || strings.Contains(q, "search") || strings.Contains(q, "dhund") || strings.Contains(q, "list") || strings.Contains(q, "dikha")) {
		return AgentAction{
			Reply:     "System mein sabhi Python (.py) files dhundh raha hoon.",
			Command:   "find . -maxdepth 4 -name '*.py'",
			NeedsSudo: false,
		}
	}
	if strings.Contains(q, "large") || strings.Contains(q, "biggest") || strings.Contains(q, "badi file") || strings.Contains(q, "size") {
		return AgentAction{
			Reply:     "Sabse badi files aur folders ka size check kar raha hoon.",
			Command:   "du -ah . 2>/dev/null | sort -rh | head -n 15",
			NeedsSudo: false,
		}
	}

	// 6. Diagnostics
	if strings.Contains(q, "port") || strings.Contains(q, "listening") {
		return AgentAction{
			Reply:     "Open aur listening network ports check kar raha hoon.",
			Command:   "ss -tulnp",
			NeedsSudo: true,
		}
	}
	if strings.Contains(q, "ip") || strings.Contains(q, "network") || strings.Contains(q, "wifi") {
		return AgentAction{
			Reply:     "Network interfaces aur IP address details nikal raha hoon.",
			Command:   "ip -br a",
			NeedsSudo: false,
		}
	}
	if strings.Contains(q, "disk") || strings.Contains(q, "storage") || strings.Contains(q, "space") {
		return AgentAction{
			Reply:     "Disk partitions aur free storage check kar raha hoon.",
			Command:   "df -h",
			NeedsSudo: false,
		}
	}
	if strings.Contains(q, "ram") || strings.Contains(q, "memory") {
		return AgentAction{
			Reply:     "RAM aur swap memory usage dikha raha hoon.",
			Command:   "free -h",
			NeedsSudo: false,
		}
	}
	if strings.Contains(q, "cpu") || strings.Contains(q, "process") || strings.Contains(q, "hang") || strings.Contains(q, "slow") {
		return AgentAction{
			Reply:     "Top CPU consume karne wale processes list kar raha hoon.",
			Command:   "ps aux --sort=-%cpu | head -n 12",
			NeedsSudo: false,
		}
	}
	if strings.Contains(q, "usb") || strings.Contains(q, "device") {
		return AgentAction{
			Reply:     "Connected USB devices list kar raha hoon.",
			Command:   "lsusb",
			NeedsSudo: false,
		}
	}
	if strings.Contains(q, "clean") || strings.Contains(q, "cache") || strings.Contains(q, "junk") {
		return AgentAction{
			Reply:     "Unused apt packages aur cache clean karne ja raha hoon.",
			Command:   "apt autoremove -y && apt autoclean",
			NeedsSudo: true,
		}
	}

	return AgentAction{
		Reply:     fmt.Sprintf("Request '%s' ke liye directory context check kar raha hoon.", raw),
		Command:   "ls -lh",
		NeedsSudo: false,
	}
}
