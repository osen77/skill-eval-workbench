package workbench

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackPlatformSkill(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "skill", platformSkill)
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	skill := "---\nname: skill-eval\n---\n\n平台目录：`/old/place`\n\n正文里提到 `平台目录：` 不改。\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "references", "a.md"), []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 目录外的文件经软链也不能被打进包。
	outside := filepath.Join(root, "secret.txt")
	_ = os.WriteFile(outside, []byte("secret"), 0o644)
	_ = os.Symlink(outside, filepath.Join(dir, "leak.txt"))

	data, err := packPlatformSkill(root, "")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
	}
	if len(files) != 2 || files["skill-eval/references/a.md"] != "ref" {
		t.Fatalf("unexpected files: %v", files)
	}
	md := files["skill-eval/SKILL.md"]
	if !strings.Contains(md, "平台目录：`"+root+"`") || strings.Contains(md, "/old/place") || !strings.Contains(md, "正文里提到 `平台目录：` 不改。") {
		t.Fatalf("platform dir not rewritten:\n%s", md)
	}
}

func TestEmptyPlatformWithoutSeed(t *testing.T) {
	svc, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	st := svc.store.snapshot()
	if len(st.Cases) != 0 || len(st.Runs) != 0 || len(st.Revisions) != 0 || st.BaselineID != "" {
		t.Fatalf("expected empty platform, got %d cases %d runs %d revisions", len(st.Cases), len(st.Runs), len(st.Revisions))
	}
}

func TestPackTeamSkill(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "skill", platformSkill)
	os.MkdirAll(dir, 0o755)
	os.MkdirAll(filepath.Join(root, "scripts"), 0o755)
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("个人版\n平台目录：`/old`\n"), 0o644)
	os.WriteFile(filepath.Join(dir, teamSkillDoc), []byte("团队版\n平台目录：`/old`\n"), 0o644)
	for _, name := range teamCLI {
		os.WriteFile(filepath.Join(root, "scripts", name), []byte("# "+name), 0o644)
	}
	data, err := packPlatformSkill(root, "https://eval.corp.example")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	files := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
	}
	md := files["skill-eval/SKILL.md"]
	if !strings.HasPrefix(md, "团队版") || !strings.Contains(md, "平台目录：`~/.claude/skills/skill-eval`") {
		t.Fatalf("团队包 SKILL.md 不对：%s", md)
	}
	if _, ok := files["skill-eval/"+teamSkillDoc]; ok {
		t.Fatal("团队包不该再带 TEAM.md")
	}
	if !strings.Contains(files["skill-eval/platform.json"], "https://eval.corp.example") || files["skill-eval/scripts/team_client.py"] == "" {
		t.Fatalf("团队包缺地址或 CLI：%v", files)
	}
	// 个人包不带 TEAM.md
	data, _ = packPlatformSkill(root, "")
	zr, _ = zip.NewReader(bytes.NewReader(data), int64(len(data)))
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, teamSkillDoc) || strings.HasSuffix(f.Name, "platform.json") {
			t.Fatalf("个人包混入团队文件：%s", f.Name)
		}
	}
}
