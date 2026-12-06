package main

import (
	"ajay-terminal/pkg/config"
	"ajay-terminal/pkg/shell"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	cfg := config.Load()
	shell.PrintStartupBanner(cfg)
	editor := shell.NewLineEditor()
	lastOk := true

	for {
		cfg = config.Load()
		cwd, _ := os.Getwd()
		statusIcon := "\033[1;32m[OK]\033[0m"
		if !lastOk {
			statusIcon = "\033[1;31m[ERR]\033[0m"
		}
		prompt := fmt.Sprintf("%s \033[1;%sm%s\033[0m:\033[1;34m%s\033[0m$ ", statusIcon, cfg.PromptColor, cfg.ShellName, filepath.Base(cwd))

		line, err := editor.ReadLine(prompt, cfg.Aliases)
		if err != nil {
			if err == io.EOF {
				fmt.Println("\nexit")
				break
			}
			continue
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		shell.RecordOutput(prompt + line + "\n")

		if shell.IsNaturalChatOrTask(line, cfg.Aliases) {
			if err := shell.HandleConversationalAgent(line, &cfg); err != nil {
				lastOk = false
				fmt.Fprintf(os.Stderr, "%s: %v\n", cfg.ShellName, err)
			} else {
				lastOk = true
			}
			continue
		}

		if err := shell.Execute(line, &cfg); err != nil {
			lastOk = false
			errMsg := fmt.Sprintf("%s: %v\n", cfg.ShellName, err)
			fmt.Fprint(os.Stderr, errMsg)
			shell.RecordOutput(errMsg)
		} else {
			lastOk = true
		}
	}
}
