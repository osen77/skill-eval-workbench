package workbench

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCPAExecution(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: store}
	settings := Settings{Executor: "local_cpa", Model: "claude-opus-5-5", Budget: 5}
	if _, err := svc.execution(settings); err == nil {
		t.Fatal("缺少 CPA Key 应拒绝执行")
	}
	if err := os.WriteFile(filepath.Join(store.root, "cpa.json"), []byte(`{"apiKey":"test-cpa-secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tier := range []string{"opus", "sonnet", "haiku"} {
		settings.Model = "claude-" + tier + "-5-5"
		cfg, err := svc.execution(settings)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Model != "claude-"+tier+"-5-6" || cfg.Mode != "local_cpa" || cfg.environment() != "本机 Agent SDK · CPA" {
			t.Fatal("CPA 身份或模型映射错误")
		}
		for _, readOnly := range []bool{false, true} {
			provider := cfg.provider(t.TempDir(), 5, "test-skill", readOnly)
			data, _ := json.Marshal(provider)
			if strings.Contains(string(data), "test-cpa-secret") || provider["apiKeyRequired"] != true || provider["model"] != cfg.Model {
				t.Fatal("provider 认证或模型配置错误")
			}
			if readOnly && provider["permission_mode"] != "dontAsk" {
				t.Fatal("裁判权限被扩大")
			}
		}
		settings.Model = cfg.Model
		alias, err := svc.execution(settings)
		if err != nil || alias.Model != cfg.Model {
			t.Fatal("不能使用 CPA 别名")
		}
	}
	settings.Model = "unsupported"
	if _, err := svc.execution(settings); err == nil {
		t.Fatal("未知模型不应静默切换")
	}
	for _, mode := range []string{"", "local", "doubao"} {
		cfg, err := svc.execution(Settings{Executor: mode, Model: "unchanged"})
		if err != nil || cfg.Mode != "local" || cfg.Model != "unchanged" {
			t.Fatal("原本机路径被改变")
		}
	}
	if executor("local_cpa") != "local_cpa" {
		t.Fatal("CPA 被归一为本机")
	}
}

func TestCPAProcessEnvironment(t *testing.T) {
	parent := []string{"HOME=/home/test", "PATH=/bin", "OPENAI_API_KEY=image-key", "ANTHROPIC_AUTH_TOKEN=old-token", "ANTHROPIC_API_KEY=old-key", "ANTHROPIC_BASE_URL=https://old.invalid", "ANTHROPIC_DEFAULT_OPUS_MODEL=old-model", "CLAUDE_CODE_USE_BEDROCK=1", "CLAUDE_CODE_USE_VERTEX=1", "CLAUDE_CODE_OAUTH_TOKEN=old-oauth", "CLAUDE_CODE_SUBAGENT_MODEL=old-model"}
	original := append([]string(nil), parent...)
	cfg := executionConfig{Mode: "local_cpa", apiKey: "new-key"}
	got := cfg.processEnv(parent)
	want := []string{"HOME=/home/test", "PATH=/bin", "OPENAI_API_KEY=image-key", "ANTHROPIC_BASE_URL=http://127.0.0.1:8317", "ANTHROPIC_API_KEY=new-key"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("子进程环境未正确隔离：%v", got)
	}
	if !reflect.DeepEqual(parent, original) {
		t.Fatal("污染父进程环境")
	}
	if !reflect.DeepEqual((executionConfig{Mode: "local"}).processEnv(parent), parent) {
		t.Fatal("原本机环境被修改")
	}
}

func TestCPASettings(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error { migrateProjects(st); return nil })
	svc := &Service{store: store}
	if err := os.WriteFile(filepath.Join(store.root, "cpa.json"), []byte(`{"apiKey":"test-cpa-secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode   string
		status int
	}{{"unknown", 400}, {"local_cpa", 200}, {"local", 200}, {"doubao", 200}} {
		data, _ := json.Marshal(Settings{Executor: tc.mode, Model: "claude-opus-5-5", Budget: 5})
		res := httptest.NewRecorder()
		svc.saveSettings(res, httptest.NewRequest("PUT", "/api/settings", bytes.NewReader(data)))
		if res.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.mode, res.Code, res.Body.String())
		}
		if strings.Contains(res.Body.String(), "test-cpa-secret") {
			t.Fatal("响应泄露 Key")
		}
	}
}

func TestOutputKindSettings(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error { migrateProjects(st); return nil })
	svc := &Service{store: store}
	for _, tc := range []struct {
		kind   string
		status int
	}{{"", 200}, {"pptx", 200}, {"xlsx", 200}, {"image", 200}, {"markdown", 200}, {"html", 200}, {"pdf", 400}} {
		data, _ := json.Marshal(Settings{OutputKind: tc.kind, Model: "claude-opus-5-5", Budget: 5})
		res := httptest.NewRecorder()
		svc.saveSettings(res, httptest.NewRequest("PUT", "/api/settings", bytes.NewReader(data)))
		if res.Code != tc.status {
			t.Fatalf("%q: %d %s", tc.kind, res.Code, res.Body.String())
		}
	}
	if got := store.snapshot().Projects[0].OutputKind; got != "html" {
		t.Fatalf("保存后的产物类型为 %q", got)
	}
}

func TestEffortProcessEnvironment(t *testing.T) {
	parent := []string{"HOME=/home/test", "CLAUDE_CODE_EFFORT_LEVEL=low"}
	cfg := executionConfig{Mode: "local", Effort: "high"}
	want := []string{"HOME=/home/test", "CLAUDE_CODE_EFFORT_LEVEL=high"}
	if got := cfg.processEnv(parent); !reflect.DeepEqual(got, want) {
		t.Fatalf("思考深度未覆盖父进程设置：%v", got)
	}
	if cfg.environment() != "本机 Claude Code / Promptfoo · effort high" {
		t.Fatalf("环境说明缺思考深度：%s", cfg.environment())
	}
	if !reflect.DeepEqual((executionConfig{Mode: "local"}).processEnv(parent), parent) {
		t.Fatal("未设思考深度时不应改动父进程环境")
	}
	if validEffort("extreme") || !validEffort("") || !validEffort("max") {
		t.Fatal("思考深度取值校验不对")
	}
}
