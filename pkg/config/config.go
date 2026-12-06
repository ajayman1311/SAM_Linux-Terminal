package config

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type ThemeConfig struct {
	ShellName   string            `json:"shell_name"`
	ThemePreset string            `json:"theme_preset"`
	FgColor     string            `json:"fg_color"`
	BgColor     string            `json:"bg_color"`
	CursorColor string            `json:"cursor_color"`
	CursorShape string            `json:"cursor_shape"` // "block", "underline", "beam"
	PromptColor string            `json:"prompt_color"`
	FontStyle   string            `json:"font_style"` // "classic", "bold", "retro"
	FontScale   int               `json:"font_scale"`
	ShowBanner  bool              `json:"show_banner"`
	Aliases     map[string]string `json:"aliases"`
	Snippets    map[string]string `json:"snippets"`
}

func DefaultConfig() ThemeConfig {
	return ThemeConfig{
		ShellName:   "sam_linux",
		ThemePreset: "Obsidian",
		FgColor:     "#E0E6F5",
		BgColor:     "#0F111A",
		CursorColor: "#00FFAA",
		CursorShape: "block",
		PromptColor: "32",
		FontStyle:   "classic",
		FontScale:   1,
		ShowBanner:  true,
		Aliases: map[string]string{
			"ll":  "ls -la",
			"gs":  "git status",
			"gp":  "git pull",
			"cls": "clear",
		},
		Snippets: map[string]string{
			"sysinfo":  "!sysinfo",
			"ports":    "!ports",
			"gitlog":   "!glog",
			"dockerps": "!dockps",
		},
	}
}

func ConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".sam_linux_config.json")
}

func Load() ThemeConfig {
	cfg := DefaultConfig()
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		_ = Save(cfg)
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.FontScale < 1 {
		cfg.FontScale = 1
	}
	if cfg.FontScale > 3 {
		cfg.FontScale = 3
	}
	if cfg.ShellName == "" {
		cfg.ShellName = "sam_linux"
	}
	if cfg.CursorShape == "" {
		cfg.CursorShape = "block"
	}
	if cfg.Aliases == nil {
		cfg.Aliases = DefaultConfig().Aliases
	}
	if cfg.Snippets == nil {
		cfg.Snippets = DefaultConfig().Snippets
	}
	return cfg
}

func Save(cfg ThemeConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ConfigPath(), data, 0644)
}

func ParseHexColor(hex string, fallback color.RGBA) color.RGBA {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return fallback
	}
	val, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return fallback
	}
	return color.RGBA{
		R: uint8((val >> 16) & 0xFF),
		G: uint8((val >> 8) & 0xFF),
		B: uint8(val & 0xFF),
		A: 0xFF,
	}
}
