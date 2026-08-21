package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type AITool struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Icon    string `json:"icon"`
	Desc    string `json:"desc"`
}

var DefaultAITools = []AITool{
	{
		Name:    "Claude Code",
		Command: "claude --dangerously-skip-permissions",
		Icon:    "🟣",
		Desc:    "Anthropic Claude Code CLI",
	},
	{
		Name:    "Codex",
		Command: "codex --dangerously-bypass-approvals-and-sandbox",
		Icon:    "🟢",
		Desc:    "OpenAI Codex CLI",
	},
	{
		Name:    "Antigravity (AGY)",
		Command: "agy --dangerously-skip-permissions",
		Icon:    "🔵",
		Desc:    "Google DeepMind Antigravity CLI",
	},
}

func LoadAITools() []AITool {
	home, err := os.UserHomeDir()
	if err != nil {
		return DefaultAITools
	}

	configFile := filepath.Join(home, ".config", "h", "ai_tools.json")
	data, err := os.ReadFile(configFile)
	if err != nil {
		SaveAITools(DefaultAITools)
		return DefaultAITools
	}

	var tools []AITool
	if err := json.Unmarshal(data, &tools); err != nil || len(tools) == 0 {
		return DefaultAITools
	}
	return tools
}

func SaveAITools(tools []AITool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}

	configDir := filepath.Join(home, ".config", "h")
	_ = os.MkdirAll(configDir, 0755)

	data, err := json.MarshalIndent(tools, "", "  ")
	if err == nil {
		_ = os.WriteFile(filepath.Join(configDir, "ai_tools.json"), data, 0644)
	}
}
