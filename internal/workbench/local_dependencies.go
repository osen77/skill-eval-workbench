package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type localDependencies struct {
	LarkPath               string `json:"larkPath"`
	LarkVersion            string `json:"larkVersion"`
	LarkVerified           bool   `json:"larkVerified"`
	BunPath                string `json:"bunPath"`
	BunVersion             string `json:"bunVersion"`
	ImageSkill             string `json:"imageSkill"`
	ImageSkillHash         string `json:"imageSkillHash"`
	ImageScriptHash        string `json:"imageScriptHash"`
	ImageCredentialPresent bool   `json:"imageCredentialPresent"`
	CheckedAt              string `json:"checkedAt"`
}

func imageCredentialPresent(home string) bool {
	if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) != "" {
		return true
	}
	// 与 images-gen 的 HOME 环境文件来源一致，只输出存在性。
	data, err := os.ReadFile(filepath.Join(home, ".baoyu-skills", ".env"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "OPENAI_API_KEY" && strings.Trim(strings.TrimSpace(value), "\"'") != "" {
			return true
		}
	}
	return false
}
func checkLocalDependencies() (localDependencies, error) {
	d := localDependencies{CheckedAt: now()}
	home, err := os.UserHomeDir()
	if err != nil {
		return d, err
	}
	d.LarkPath, err = exec.LookPath("lark-cli")
	if err != nil {
		return d, errors.New("本机未找到 lark-cli")
	}
	d.BunPath, err = exec.LookPath("bun")
	if err != nil {
		return d, errors.New("本机未找到 bun，无法执行 images-gen")
	}
	d.ImageSkill, err = filepath.EvalSymlinks(filepath.Join(home, ".claude", "skills", "images-gen"))
	if err != nil {
		return d, errors.New("本机未安装 images-gen")
	}
	raw, err := os.ReadFile(filepath.Join(d.ImageSkill, "SKILL.md"))
	if err != nil {
		return d, err
	}
	d.ImageSkillHash = sum(raw)
	raw, err = os.ReadFile(filepath.Join(d.ImageSkill, "scripts", "main.ts"))
	if err != nil {
		return d, err
	}
	d.ImageScriptHash = sum(raw)
	d.ImageCredentialPresent = imageCredentialPresent(home)
	if !d.ImageCredentialPresent {
		return d, errors.New("images-gen 缺少 OpenAI 凭据，请使用现有生图配置，不复制凭据到运行目录")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err = exec.CommandContext(ctx, d.LarkPath, "auth", "status", "--json", "--verify").Output()
	var auth struct {
		Verified bool `json:"verified"`
	}
	if err != nil || json.Unmarshal(raw, &auth) != nil || !auth.Verified {
		return d, errors.New("lark-cli 登录验证未通过，请在本机完成授权；未启动模型")
	}
	d.LarkVerified = true
	raw, err = exec.CommandContext(ctx, d.LarkPath, "--version").Output()
	if err != nil {
		return d, errors.New("无法读取 lark-cli 版本")
	}
	d.LarkVersion = strings.TrimSpace(string(raw))
	raw, err = exec.CommandContext(ctx, d.BunPath, "--version").Output()
	if err != nil {
		return d, errors.New("无法读取 bun 版本")
	}
	d.BunVersion = strings.TrimSpace(string(raw))
	return d, nil
}
func attachLocalDependencies(dir string, d localDependencies, cfg map[string]any) error {
	target := filepath.Join(dir, ".claude", "skills", "images-gen")
	if err := os.Symlink(d.ImageSkill, target); err != nil {
		return err
	}
	skills := cfg["skills"].([]string)
	cfg["skills"] = append(skills, "images-gen")
	return writeJSON(filepath.Join(dir, "local-dependencies.json"), d)
}
func (s *Service) localPreflight(w http.ResponseWriter, r *http.Request) {
	d, err := checkLocalDependencies()
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, d)
}
func (s *Service) createCase(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name        string     `json:"name"`
		Prompt      string     `json:"prompt"`
		ProjectID   string     `json:"projectId"`
		Attachments []Artifact `json:"attachments"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	b.Name = strings.TrimSpace(b.Name)
	b.Prompt = strings.TrimSpace(b.Prompt)
	if b.Name == "" || b.Prompt == "" || len(b.Name) > 200 || len(b.Prompt) > 20000 {
		bad(w, errors.New("案例名称与提示词不能为空或超限"))
		return
	}
	for _, a := range b.Attachments {
		if _, err := safePath(filepath.Join(s.store.root, "uploads"), a.Path); err != nil {
			bad(w, err)
			return
		}
	}
	c := Case{ID: id("case"), Name: b.Name, Prompt: b.Prompt, Attachments: b.Attachments, CreatedAt: now(), Creator: creatorOf(r)}
	if projectID, err := resolveProjectID(s.store.snapshot(), b.ProjectID); err != nil {
		bad(w, err)
		return
	} else if err = s.requireProject(r, projectID); err != nil {
		bad(w, err)
		return
	}
	err := s.store.update(func(st *State) error {
		projectID, err := resolveProjectID(*st, b.ProjectID)
		if err != nil {
			return err
		}
		c.ProjectID = projectID
		for _, existing := range st.Cases {
			if existing.ProjectID == c.ProjectID && existing.Name == c.Name && existing.Prompt == c.Prompt {
				c = existing
				return nil
			}
		}
		st.Cases = append(st.Cases, c)
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, c)
}
