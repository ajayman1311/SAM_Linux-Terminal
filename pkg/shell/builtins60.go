package shell

import (
	"ajay-terminal/pkg/config"
	"fmt"
	"os"
	"strings"
)

type BuiltinBangCmd struct {
	Name      string
	Category  string
	Desc      string
	Template  string
	NeedsSudo bool
	CustomFn  func(args []string, cfg *config.ThemeConfig) error
}

var Builtin60Registry = []BuiltinBangCmd{
	// 1. System Info & Hardware (10)
	{Name: "!sysinfo", Category: "System", Desc: "OS version, kernel, hostname, and uptime", Template: "uname -a && uptime"},
	{Name: "!cpu", Category: "System", Desc: "CPU model, cores, and current load", Template: "lscpu | grep -E 'Model name|CPU\\(s\\)' && uptime"},
	{Name: "!ram", Category: "System", Desc: "Total, used, and free RAM + swap usage", Template: "free -h"},
	{Name: "!disk", Category: "System", Desc: "Disk partitions and free storage space", Template: "df -h"},
	{Name: "!temp", Category: "System", Desc: "CPU and hardware thermal sensors", Template: "cat /sys/class/thermal/thermal_zone*/temp 2>/dev/null || sensors"},
	{Name: "!battery", Category: "System", Desc: "Laptop battery percentage and charging status", Template: "upower -i $(upower -e | grep BAT) 2>/dev/null || acpi -b"},
	{Name: "!usb", Category: "System", Desc: "List connected USB devices", Template: "lsusb"},
	{Name: "!pci", Category: "System", Desc: "List GPU, Wi-Fi chip, and PCI hardware", Template: "lspci"},
	{Name: "!topcpu", Category: "System", Desc: "Top 10 processes consuming highest CPU", Template: "ps aux --sort=-%cpu | head -n 11"},
	{Name: "!topram", Category: "System", Desc: "Top 10 processes consuming highest RAM", Template: "ps aux --sort=-%mem | head -n 11"},

	// 2. Networking, Wi-Fi & Security (12)
	{Name: "!myip", Category: "Network", Desc: "Show Local LAN IP and Public IP address", Template: "ip -br a && echo -n 'Public IP: ' && curl -s --max-time 4 ifconfig.me; echo"},
	{Name: "!ports", Category: "Network", Desc: "Show all open and listening TCP/UDP ports", Template: "ss -tulnp", NeedsSudo: true},
	{Name: "!killport", Category: "Network", Desc: "Kill process running on port (usage: !killport 8080)", Template: "fuser -k $1/tcp", NeedsSudo: true},
	{Name: "!wifi", Category: "Network", Desc: "Scan and list nearby Wi-Fi networks", Template: "nmcli dev wifi list"},
	{Name: "!wifipass", Category: "Network", Desc: "Show saved password of current Wi-Fi", Template: "nmcli dev wifi show-password"},
	{Name: "!netstat", Category: "Network", Desc: "Show active established network connections", Template: "ss -tun state established"},
	{Name: "!speed", Category: "Network", Desc: "Test internet latency and ping to 8.8.8.8", Template: "ping -c 4 8.8.8.8"},
	{Name: "!dns", Category: "Network", Desc: "DNS lookup for a domain (usage: !dns google.com)", Template: "nslookup ${1:-google.com}"},
	{Name: "!mac", Category: "Network", Desc: "Show MAC addresses of all network interfaces", Template: "ip link show | grep -E '^[0-9]+:|link/ether'"},
	{Name: "!firewall", Category: "Network", Desc: "Check UFW / iptables firewall status", Template: "ufw status verbose 2>/dev/null || iptables -L -n", NeedsSudo: true},
	{Name: "!arp", Category: "Network", Desc: "Scan devices connected on local LAN/Wi-Fi", Template: "ip neigh show"},
	{Name: "!serve", Category: "Network", Desc: "Start instant HTTP file server (usage: !serve 8080)", CustomFn: func(args []string, cfg *config.ThemeConfig) error {
		port := "8080"
		if len(args) > 0 {
			port = args[0]
		}
		return startHTTPServer(port)
	}},

	// 3. File, Folder & Search Utilities (12)
	{Name: "!bigfiles", Category: "Files", Desc: "Find top 15 largest files/folders in current dir", Template: "du -ah . 2>/dev/null | sort -rh | head -n 15"},
	{Name: "!findpy", Category: "Files", Desc: "Recursively find all Python (.py) files", Template: "find . -maxdepth 4 -name '*.py'"},
	{Name: "!findrecent", Category: "Files", Desc: "Find files modified in the last 24 hours", Template: "find . -maxdepth 3 -type f -mtime -1"},
	{Name: "!empty", Category: "Files", Desc: "Find empty files and empty directories", Template: "find . -maxdepth 3 -empty"},
	{Name: "!dups", Category: "Files", Desc: "Find duplicate files by MD5 checksum", Template: "find . -maxdepth 2 -type f -exec md5sum {} + | sort | uniq -w32 -dD"},
	{Name: "!zip", Category: "Files", Desc: "Compress file/folder to zip (usage: !zip folder)", Template: "zip -r \"${1:-archive}.zip\" \"${1:-.}\""},
	{Name: "!unzip", Category: "Files", Desc: "Extract .zip or .tar.gz archive (usage: !unzip file)", Template: "unzip \"$1\" 2>/dev/null || tar -xvf \"$1\""},
	{Name: "!tree", Category: "Files", Desc: "Display directory tree structure (3 levels)", Template: "tree -L 3 2>/dev/null || find . -maxdepth 3 -print | sed -e 's;[^/]*/;|____;g'"},
	{Name: "!count", Category: "Files", Desc: "Count total files and folders in current dir", Template: "echo \"Files: $(find . -type f | wc -l) | Dirs: $(find . -type d | wc -l)\""},
	{Name: "!chmodx", Category: "Files", Desc: "Make script/binary executable (usage: !chmodx app.sh)", Template: "chmod +x \"$1\" && ls -l \"$1\""},
	{Name: "!backup", Category: "Files", Desc: "Create timestamped .bak copy (usage: !backup file)", Template: "cp -r \"$1\" \"${1}.$(date +%Y%m%d_%H%M%S).bak\""},
	{Name: "!trash", Category: "Files", Desc: "Move file safely to ~/.local/share/Trash", Template: "mkdir -p ~/.local/share/Trash/files && mv \"$1\" ~/.local/share/Trash/files/"},

	// 4. Developer, Git & Docker Shortcuts (12)
	{Name: "!gs", Category: "Dev", Desc: "Short Git repository status", Template: "git status -s"},
	{Name: "!glog", Category: "Dev", Desc: "Show last 15 Git commits with graph", Template: "git log --oneline --graph --decorate -n 15"},
	{Name: "!gundo", Category: "Dev", Desc: "Undo last Git commit keeping changes staged", Template: "git reset --soft HEAD~1"},
	{Name: "!gpush", Category: "Dev", Desc: "Stage all, commit, and push to origin", Template: "git add . && git commit -m \"${1:-update}\" && git push"},
	{Name: "!pyvenv", Category: "Dev", Desc: "Create Python virtual environment in ./venv", Template: "python3 -m venv venv && echo 'Run: source venv/bin/activate'"},
	{Name: "!pyreq", Category: "Dev", Desc: "Generate requirements.txt from pip freeze", Template: "pip freeze > requirements.txt && cat requirements.txt"},
	{Name: "!dockps", Category: "Dev", Desc: "Show running Docker containers in clean table", Template: "docker ps --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'"},
	{Name: "!dockclean", Category: "Dev", Desc: "Remove stopped Docker containers & unused images", Template: "docker system prune -f"},
	{Name: "!jsonfmt", Category: "Dev", Desc: "Pretty-print & validate JSON file (usage: !jsonfmt data.json)", Template: "python3 -m json.tool \"$1\""},
	{Name: "!sam-db", Category: "Dev", Desc: "Interactive CSV/JSON/SQLite viewer (usage: !sam-db file)", CustomFn: func(args []string, cfg *config.ThemeConfig) error {
		if len(args) == 0 {
			return fmt.Errorf("usage: !sam-db <file.csv | file.json | file.db>")
		}
		return RenderDBTable(args[0])
	}},
	{Name: "!genpass", Category: "Dev", Desc: "Generate a strong 20-character random password", Template: "openssl rand -base64 16"},
	{Name: "!hash", Category: "Dev", Desc: "Calculate SHA256 & MD5 checksum (usage: !hash file)", Template: "sha256sum \"$1\" && md5sum \"$1\""},

	// 5. Maintenance, Logs & Desktop Controls (14)
	{Name: "!update", Category: "Admin", Desc: "Update and upgrade all apt system packages", Template: "apt update && apt upgrade -y", NeedsSudo: true},
	{Name: "!clean", Category: "Admin", Desc: "Clean unused apt packages and system cache", Template: "apt autoremove -y && apt autoclean", NeedsSudo: true},
	{Name: "!services", Category: "Admin", Desc: "List all running systemd services", Template: "systemctl list-units --type=service --state=running"},
	{Name: "!failed", Category: "Admin", Desc: "Check failed systemd services", Template: "systemctl --failed"},
	{Name: "!logs", Category: "Admin", Desc: "Show last 20 critical system error logs", Template: "journalctl -p 3 -n 20 --no-pager"},
	{Name: "!boot", Category: "Admin", Desc: "Analyze system boot time per service", Template: "systemd-analyze blame | head -n 15"},
	{Name: "!vol", Category: "Desktop", Desc: "Set or check audio volume (usage: !vol 80)", Template: "pactl set-sink-volume @DEFAULT_SINK@ \"${1:-75}%\" 2>/dev/null || amixer sset Master \"${1:-75}%\""},
	{Name: "!mute", Category: "Desktop", Desc: "Toggle system audio mute/unmute", Template: "pactl set-sink-mute @DEFAULT_SINK@ toggle 2>/dev/null || amixer sset Master toggle"},
	{Name: "!bright", Category: "Desktop", Desc: "Set screen brightness (usage: !bright 0.8)", Template: "xrandr --output $(xrandr | grep ' connected' | awk '{print $1}' | head -n1) --brightness \"${1:-0.9}\""},
	{Name: "!clip", Category: "Desktop", Desc: "Copy file contents to clipboard (usage: !clip file)", Template: "xclip -selection clipboard < \"$1\" 2>/dev/null || xsel --clipboard < \"$1\""},
	{Name: "!weather", Category: "Desktop", Desc: "Show live terminal weather forecast", Template: "curl -s 'wttr.in?format=3'"},
	{Name: "!calc", Category: "Desktop", Desc: "Quick math calculator (usage: !calc 45*12/3)", Template: "python3 -c \"print($1)\""},
	{Name: "!rec", Category: "Session", Desc: "Record terminal session (usage: !rec demo.rec | stop)", CustomFn: func(args []string, cfg *config.ThemeConfig) error {
		if len(args) == 0 {
			return fmt.Errorf("usage: !rec <file.rec | stop>")
		}
		return handleRecord(args[0])
	}},
	{Name: "!replay", Category: "Session", Desc: "Replay recorded session (usage: !replay demo.rec)", CustomFn: func(args []string, cfg *config.ThemeConfig) error {
		if len(args) == 0 {
			return fmt.Errorf("usage: !replay <file.rec>")
		}
		return handleReplay(args[0])
	}},
}

func IsBangCommand(cmd string) bool {
	return strings.HasPrefix(cmd, "!")
}

func ExecuteBangCommand(line string, cfg *config.ThemeConfig) error {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		return nil
	}
	cmdName := strings.ToLower(fields[0])
	args := fields[1:]

	// If user typed just "!" or "!help", show all 60 commands categorized
	if cmdName == "!" || cmdName == "!help" || cmdName == "!list" {
		PrintAllBangCommands("")
		return nil
	}

	for _, entry := range Builtin60Registry {
		if entry.Name == cmdName {
			if entry.CustomFn != nil {
				return entry.CustomFn(args, cfg)
			}
			// Build bash command passing positional args $1, $2...
			bashArgs := append([]string{"-c", entry.Template, "sam_bang"}, args...)
			if entry.NeedsSudo {
				fmt.Printf("\033[1;33m[Privilege Required]:\033[0m %s (%s)\n", entry.Name, entry.Desc)
				pass, ok := promptSystemPassword()
				if !ok {
					return fmt.Errorf("password verification failed or cancelled")
				}
				// Run via sudo -S bash -c ...
				fullCmd := entry.Template
				for idx, a := range args {
					fullCmd = strings.ReplaceAll(fullCmd, fmt.Sprintf("$%d", idx+1), a)
				}
				return runWithSudoPassword(fullCmd, pass)
			}
			return Execute("bash "+quoteShellArgs(bashArgs), cfg)
		}
	}

	// Partial filter match if user typed e.g. "!git" or "!net"
	filter := strings.TrimPrefix(cmdName, "!")
	PrintAllBangCommands(filter)
	return nil
}

func quoteShellArgs(args []string) string {
	var out []string
	for _, a := range args {
		escaped := strings.ReplaceAll(a, "'", "'\\''")
		out = append(out, "'"+escaped+"'")
	}
	return strings.Join(out, " ")
}

func PrintAllBangCommands(filter string) {
	fmt.Printf("\r\n\033[1;36m=== SAM_LINUX 60 BUILT-IN COMMANDS (!) ===\033[0m\r\n")
	count := 0
	for _, c := range Builtin60Registry {
		if filter != "" && !strings.Contains(strings.ToLower(c.Name), filter) && !strings.Contains(strings.ToLower(c.Desc), filter) && !strings.Contains(strings.ToLower(c.Category), filter) {
			continue
		}
		sudoTag := ""
		if c.NeedsSudo {
			sudoTag = " \033[1;31m[sudo]\033[0m"
		}
		fmt.Printf("  \033[1;32m%-13s\033[0m \033[1;34m[%-7s]\033[0m %s%s\r\n", c.Name, c.Category, c.Desc, sudoTag)
		count++
	}
	if count == 0 {
		fmt.Printf("  No built-in command matched '!%s'. Type '!' to see all 60 commands.\r\n", filter)
	}
	fmt.Printf("\033[1;33mTip: Type '!' anytime for interactive selector menu.\033[0m\r\n")
}

// InteractiveBangSelector opens when user presses '!' on an empty prompt
func InteractiveBangSelector() string {
	fd := os.Stdin.Fd()
	orig, err := enableRawMode(fd)
	if err != nil {
		PrintAllBangCommands("")
		return ""
	}
	defer restoreMode(fd, orig)

	var query []rune
	selectedIdx := 0
	b := make([]byte, 1)

	filterMatches := func(q string) []BuiltinBangCmd {
		ql := strings.ToLower(strings.TrimSpace(q))
		var res []BuiltinBangCmd
		for _, c := range Builtin60Registry {
			if ql == "" || strings.Contains(strings.ToLower(c.Name), ql) || strings.Contains(strings.ToLower(c.Desc), ql) || strings.Contains(strings.ToLower(c.Category), ql) {
				res = append(res, c)
			}
		}
		return res
	}

	for {
		matches := filterMatches(string(query))
		if selectedIdx >= len(matches) {
			selectedIdx = len(matches) - 1
		}
		if selectedIdx < 0 {
			selectedIdx = 0
		}

		fmt.Print("\x1b[2J\x1b[H")
		fmt.Printf("\033[1;36m[!] BUILT-IN COMMAND PALETTE (60 Commands) - Filter: !%s\033[0m\r\n", string(query))
		fmt.Printf("\033[1;33m[Up/Down: Navigate | Enter: Select | Esc: Cancel | Type to search]\033[0m\r\n\r\n")

		start := 0
		maxShow := 16
		if selectedIdx >= maxShow {
			start = selectedIdx - maxShow + 1
		}
		end := start + maxShow
		if end > len(matches) {
			end = len(matches)
		}

		for i := start; i < end; i++ {
			c := matches[i]
			if i == selectedIdx {
				fmt.Printf("\033[1;42;30m > %-13s [%-7s] %-52s \033[0m\r\n", c.Name, c.Category, c.Desc)
			} else {
				fmt.Printf("   \033[1;32m%-13s\033[0m \033[1;34m[%-7s]\033[0m %s\r\n", c.Name, c.Category, c.Desc)
			}
		}

		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			return ""
		}
		ch := b[0]
		switch ch {
		case '\r', '\n':
			fmt.Print("\x1b[2J\x1b[H")
			if len(matches) > 0 {
				return matches[selectedIdx].Name
			}
			return ""
		case 0x03: // Ctrl+C
			fmt.Print("\x1b[2J\x1b[H")
			return ""
		case 0x7f, 0x08: // Backspace
			if len(query) > 0 {
				query = query[:len(query)-1]
			} else {
				fmt.Print("\x1b[2J\x1b[H")
				return ""
			}
		case 0x1b: // Arrow keys or Esc
			seq := make([]byte, 2)
			_, _ = os.Stdin.Read(seq)
			if seq[0] == '[' {
				if seq[1] == 'A' && selectedIdx > 0 {
					selectedIdx--
				} else if seq[1] == 'B' && selectedIdx < len(matches)-1 {
					selectedIdx++
				}
			} else {
				fmt.Print("\x1b[2J\x1b[H")
				return ""
			}
		default:
			if ch >= 32 {
				query = append(query, rune(ch))
			}
		}
	}
}
