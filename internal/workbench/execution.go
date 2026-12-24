package workbench

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type executionConfig struct {
	Mode      string
	Model     string
	Effort    string
	apiKey    string
	configDir string
}

func (s *Service) execution(settings Settings) (executionConfig, error) {
	mode := executor(settings.Executor)
	if mode == "doubao" {
		mode = "local"
	}
	cfg := executionConfig{Mode: mode, Model: settings.Model, Effort: settings.Effort}
	if mode != "local_cpa" {
		return cfg, nil
	}
	var secret struct {
		APIKey string `json:"apiKey"`
	}
	data, err := os.ReadFile(filepath.Join(s.store.root, "cpa.json"))
	if err != nil {
		return cfg, errors.New("CPA 未配置：请在服务数据目录 cpa.json 中配置 apiKey")
	}
	if json.Unmarshal(data, &secret) != nil || strings.TrimSpace(secret.APIKey) == "" {
		return cfg, errors.New("CPA 配置无效：apiKey 不能为空")
	}
	cfg.apiKey = secret.APIKey
	if s.workRoot != "" {
		cfg.configDir = filepath.Join(s.workRoot, ".claude-cfg")
	}
	// 平台统一显示 5.5 名称；CPA 代理按 5.6 别名路由，两者是同一模型。
	switch cfg.Model {
	case "claude-opus-5-5":
		cfg.Model = "claude-opus-5-6"
	case "claude-sonnet-5-5":
		cfg.Model = "claude-sonnet-5-6"
	case "claude-haiku-5-5":
		cfg.Model = "claude-haiku-5-6"
	case "claude-opus-5-6", "claude-sonnet-5-6", "claude-haiku-5-6":
	default:
		return cfg, errors.New("CPA 模式请使用已配置的 Opus、Sonnet 或 Haiku 5.6 别名（也接受对应 5.5 原名）")
	}
	return cfg, nil
}

func (c executionConfig) environment() string {
	env := "本机 Claude Code / Promptfoo"
	if c.Mode == "local_cpa" {
		env = "本机 Agent SDK · CPA"
	}
	if c.Effort != "" {
		env += " · effort " + c.Effort
	}
	return env
}

// validEffort 与 Claude Code 的 --effort 取值一致；空值表示用模型默认。
func validEffort(effort string) bool {
	switch effort {
	case "", "low", "medium", "high", "xhigh", "max":
		return true
	}
	return false
}

func (c executionConfig) provider(dir string, budget float64, skill string, readOnly bool) map[string]any {
	cfg := providerConfig(dir, c.Model, budget, skill, readOnly)
	if c.Mode == "local_cpa" {
		cfg["apiKeyRequired"] = true
	}
	return cfg
}

func (c executionConfig) processEnv(parent []string) []string {
	env := make([]string, 0, len(parent)+2)
	for _, value := range parent {
		name, _, _ := strings.Cut(value, "=")
		if c.configDir != "" && name == "CLAUDE_CONFIG_DIR" {
			continue
		}
		if c.Effort != "" && name == "CLAUDE_CODE_EFFORT_LEVEL" {
			continue
		}
		if c.Mode == "local_cpa" && (strings.HasPrefix(name, "ANTHROPIC_") || strings.HasPrefix(name, "CLAUDE_CODE_USE_") || strings.HasPrefix(name, "CLAUDE_CODE_OAUTH_TOKEN") || name == "CLAUDE_CODE_API_KEY_HELPER_TTL_MS" || name == "CLAUDE_CODE_SUBAGENT_MODEL") {
			continue
		}
		env = append(env, value)
	}
	if c.Mode == "local_cpa" {
		env = append(env, "ANTHROPIC_BASE_URL=http://127.0.0.1:8317", "ANTHROPIC_API_KEY="+c.apiKey)
		if c.configDir != "" {
			env = append(env, "CLAUDE_CONFIG_DIR="+c.configDir)
		}
	}
	if c.Effort != "" {
		env = append(env, "CLAUDE_CODE_EFFORT_LEVEL="+c.Effort)
	}
	return env
}
