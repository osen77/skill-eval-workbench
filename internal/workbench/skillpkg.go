package workbench

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// 平台自带的操作 skill：项目内 skill/skill-eval 是唯一源，工作区 .claude/skills 软链到这里。
const platformSkill = "skill-eval"

var platformDirLine = regexp.MustCompile("(?m)^平台目录：`[^`]*`")

// teamSkillDoc 是团队服务分发给同事的 SKILL.md（源在同目录，个人包不带它）。
const teamSkillDoc = "TEAM.md"

// 团队包随 skill 带上 CLI，同事不需要平台源码；platform.json 记服务地址。
var teamCLI = []string{"skill_eval.py", "team_client.py", "doubao_protocol.py", "result_pipeline.py"}

// packPlatformSkill 把平台操作 skill 打成 zip，SKILL.md 里的平台目录改成当前服务所在目录，
// 这样别人在自己机器上部署后下载到的 skill 直接指向他的安装位置。
// publicURL 不为空时打团队包：SKILL.md 换成 TEAM.md，平台目录指向 skill 自己的安装位置，并带上 CLI。
func packPlatformSkill(root, publicURL string) ([]byte, error) {
	dir, err := os.OpenRoot(filepath.Join(root, "skill", platformSkill))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	team := publicURL != ""
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(rel string, data []byte, modified time.Time) error {
		w, e := zw.CreateHeader(&zip.FileHeader{Name: path.Join(platformSkill, filepath.ToSlash(rel)), Method: zip.Deflate, Modified: modified})
		if e != nil {
			return e
		}
		_, e = w.Write(data)
		return e
	}
	err = fs.WalkDir(dir.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !d.Type().IsRegular() {
			return walkErr
		}
		if rel == teamSkillDoc || (team && rel == "SKILL.md") {
			return nil
		}
		data, e := fs.ReadFile(dir.FS(), rel)
		if e != nil {
			return e
		}
		if rel == "SKILL.md" {
			data = platformDirLine.ReplaceAll(data, []byte("平台目录：`"+root+"`"))
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		return add(rel, data, info.ModTime())
	})
	if err == nil && team {
		err = addTeamFiles(root, publicURL, dir, add)
	}
	if err != nil {
		return nil, err
	}
	if err = zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func addTeamFiles(root, publicURL string, dir *os.Root, add func(string, []byte, time.Time) error) error {
	doc, err := fs.ReadFile(dir.FS(), teamSkillDoc)
	if err != nil {
		return errors.New("缺少团队版 skill 文档 " + teamSkillDoc)
	}
	doc = platformDirLine.ReplaceAll(doc, []byte("平台目录：`~/.claude/skills/"+platformSkill+"`"))
	if err = add("SKILL.md", doc, time.Now()); err != nil {
		return err
	}
	for _, name := range teamCLI {
		b, e := os.ReadFile(filepath.Join(root, "scripts", name))
		if e != nil {
			return e
		}
		if e = add(path.Join("scripts", name), b, time.Now()); e != nil {
			return e
		}
	}
	meta, _ := json.MarshalIndent(map[string]string{"url": publicURL}, "", "  ")
	return add("platform.json", meta, time.Now())
}

func (s *Service) skillPackage(w http.ResponseWriter, r *http.Request) {
	publicURL := ""
	if s.team() {
		publicURL = strings.TrimRight(s.auth.env["PUBLIC_URL"], "/")
		if prefix := forwardedPrefix(r); prefix != "" && !strings.HasSuffix(publicURL, prefix) {
			publicURL += prefix
		}
	}
	data, err := packPlatformSkill(s.root, publicURL)
	if err != nil {
		reply(w, 500, map[string]string{"error": "打包平台 skill 失败：" + err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="skill-eval.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
