package workbench

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func validateAgentPhase(run Run, next, previous agentReceipt) error {
	if next.Phase == "" {
		return nil
	}
	if previous.Status == "installed" || previous.Status == "generated" || previous.Status == "collected" {
		return errors.New("阶段已完成，不允许回退或再次派发")
	}
	if next.Phase == "generate" && run.Phases["install"].Status != "installed" {
		return errors.New("安装尚未核验")
	}
	if next.Phase == "collect" {
		generated := run.Phases["generate"]
		if generated.Status != "generated" || generated.ConversationID == "" {
			return errors.New("生成未完成或缺少真实会话 ID")
		}
		if next.ConversationID != generated.ConversationID {
			return errors.New("收集必须使用本次生成会话")
		}
	}
	if next.DurationMS < 0 {
		return errors.New("阶段耗时不能为负")
	}
	if next.StartedAt != "" {
		if _, err := time.Parse(time.RFC3339Nano, next.StartedAt); err != nil {
			return err
		}
	}
	if next.FinishedAt != "" {
		start, err := time.Parse(time.RFC3339Nano, next.StartedAt)
		if err != nil {
			return err
		}
		end, err := time.Parse(time.RFC3339Nano, next.FinishedAt)
		if err != nil || end.Before(start) {
			return errors.New("阶段完成时间无效")
		}
	}
	return nil
}

// 豆包客户端默认使用的模型。派发不指定 model-id、桥接也不回报时按它记录，
// 并标明是兜底，不当作桥接证实的路由。
const defaultDoubaoModel = "doubao-2.1-lite"

func doubaoFallbackModel(settings Settings) string {
	if settings.DoubaoModel != "" {
		return settings.DoubaoModel
	}
	return defaultDoubaoModel
}

// 生成已完成但模型仍未知的豆包运行，按兜底模型记录。
func backfillDoubaoModel(run *Run, settings Settings) {
	if run.Kind != "doubao" || (run.Model != "" && run.Model != "未知") {
		return
	}
	if gen, ok := run.Phases["generate"]; ok && gen.Status == "generated" && gen.Model == "" {
		run.Model = doubaoFallbackModel(settings) + "（默认兜底）"
	}
}

func applyAgentPhase(run *Run, receipt agentReceipt) {
	if receipt.Phase == "" {
		return
	}
	if run.Phases == nil {
		run.Phases = map[string]agentReceipt{}
	}
	run.Phases[receipt.Phase] = receipt
	switch receipt.Status {
	case "installed":
		run.Status = "installed"
	case "generated":
		run.Status = "generated"
	case "collected":
		run.Status = "collected"
	default:
		run.Status = receipt.Phase + "_" + receipt.Status
	}
	if receipt.Phase == "generate" {
		if receipt.Status == "generated" {
			duration := receipt.DurationMS
			run.DurationMS = duration
		}
		if receipt.Model != "" {
			run.Model = receipt.Model + "（客户端选择）"
		}
	}
}

// 清单只证明与收集时声明的 hash 一致，不证明模型生成结束前后没有改动。
func agentIntegrityCheck(dir string, artifacts []Artifact) (Check, error) {
	check := Check{Name: "产物收集完整性", Status: "unknown", Detail: "缺少 collection-manifest.json，未核验收集前后内容"}
	raw, err := os.ReadFile(filepath.Join(dir, "collection-manifest.json"))
	if errors.Is(err, os.ErrNotExist) {
		return check, nil
	}
	if err != nil {
		return check, err
	}
	var manifest struct {
		Files []struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	}
	if json.Unmarshal(raw, &manifest) != nil || len(manifest.Files) == 0 {
		return check, errors.New("收集清单无效")
	}
	hashes := map[string]string{}
	for _, f := range manifest.Files {
		if f.Path == "" || filepath.IsAbs(f.Path) || filepath.Clean(f.Path) != f.Path || strings.Contains(f.Path, "\\") || !inside(dir, filepath.Join(dir, f.Path)) || hashes[f.Path] != "" {
			return check, errors.New("收集清单路径无效或重复")
		}
		path, err := safePath(dir, filepath.Join(dir, f.Path))
		if err != nil {
			return check, err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return check, err
		}
		hash := strings.TrimPrefix(strings.ToLower(f.SHA256), "sha256:")
		if sum(b) != hash {
			return check, fmt.Errorf("%s 与收集清单 hash 不一致，停止导入", f.Path)
		}
		hashes[f.Path] = hash
	}
	for _, a := range artifacts {
		if a.Kind != "pptx" && a.Kind != "xlsx" && a.Kind != "image" {
			continue
		}
		rel, err := filepath.Rel(dir, a.Path)
		if err != nil || hashes[rel] == "" {
			return check, errors.New("收集清单未覆盖全部主产物和页图")
		}
	}
	check.Status = "recorded"
	check.Detail = "本机文件与收集清单 SHA-256 一致；清单为收集方声明，不证明生成后未修改"
	return check, nil
}
