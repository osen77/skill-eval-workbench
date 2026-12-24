"""团队服务的上传与外部裁判：打 zip、multipart 上传、领裁判材料包、交卷。

同事在自己的电脑上生成、用自己的 Agent（Claude Code / Codex / 豆包）当裁判，平台只收、存、算分。
只用标准库，团队 skill 包把这个文件和 skill_eval.py 一起分发。
"""
import io
import json
import os
import tempfile
import uuid
import zipfile
from pathlib import Path

SKIP_DIRS = {".git", "node_modules", "__pycache__"}
SKIP_FILES = {".DS_Store"}
LIMIT = 256 << 20


def zip_directory(directory):
    """把目录打成内存 zip；拒绝符号链接（平台快照也不收），跳过 .git、node_modules 等。"""
    root = Path(directory).expanduser().resolve()
    if not root.is_dir():
        raise RuntimeError(f"不是目录：{root}")
    buffer, total = io.BytesIO(), 0
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as archive:
        for current, dirs, files in os.walk(root):
            base = Path(current)
            for name in list(dirs):
                if name in SKIP_DIRS:
                    dirs.remove(name)
                elif (base / name).is_symlink():
                    raise RuntimeError(f"不接受符号链接：{base / name}")
            for name in sorted(files):
                path = base / name
                if name in SKIP_FILES:
                    continue
                if path.is_symlink() or not path.is_file():
                    raise RuntimeError(f"只接受普通文件：{path}")
                total += path.stat().st_size
                if total > LIMIT:
                    raise RuntimeError("目录超过 256 MB 上传上限")
                archive.write(path, path.relative_to(root).as_posix())
    return buffer.getvalue()


def multipart(fields, data):
    boundary = "skill-eval-" + uuid.uuid4().hex
    parts = []
    for key, value in fields.items():
        parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'.encode())
    parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="upload.zip"\r\nContent-Type: application/zip\r\n\r\n'.encode() + data + b"\r\n")
    parts.append(f"--{boundary}--\r\n".encode())
    return b"".join(parts), "multipart/form-data; boundary=" + boundary


def extract_pack(data, out):
    """安全展开材料包到空目录：拒绝绝对路径、.. 和符号链接。"""
    target = Path(out).expanduser().resolve()
    if target.exists() and any(target.iterdir()):
        raise RuntimeError(f"目标目录非空：{target}")
    target.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        for info in archive.infolist():
            name = info.filename
            dest = (target / name).resolve()
            if name.startswith("/") or "\\" in name or (dest != target and target not in dest.parents):
                raise RuntimeError(f"材料包里有不安全的路径：{name}")
            if (info.external_attr >> 16) & 0o170000 == 0o120000:
                raise RuntimeError(f"材料包里有符号链接：{name}")
            if name.endswith("/"):
                dest.mkdir(parents=True, exist_ok=True)
                continue
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(archive.read(info))
    return target


def default_pack_dir(evaluation_id):
    # 放系统临时目录：不在任何 CLAUDE.md 的祖先目录下，裁判会话不会加载个人规则。
    return Path(tempfile.gettempdir()) / "skill-eval-judge" / evaluation_id


AGENT_HINTS = {
    "claude-code": 'cd {dir} && claude -p "$(cat JUDGE.md)" --allowedTools "Read,Glob,Grep,WebSearch,WebFetch" > answer.txt',
    "codex": 'codex exec -C {dir} --sandbox read-only -o {dir}/answer.txt "$(cat {dir}/JUDGE.md)"',
    "doubao": "用 doubao skill 新建会话，把材料包 zip 作为附件发出，正文是 JUDGE.md 的内容；把豆包的最终答复保存为 {dir}/answer.txt",
    "other": "让你的 Agent 在 {dir} 里按 JUDGE.md 只读评价，把最终答复保存为 {dir}/answer.txt",
}


class TeamClient:
    def __init__(self, api, request):
        self.api, self.request = api, request

    def upload_revision(self, args):
        body, kind = multipart({"name": args.name, "projectId": args.project, "parentId": args.parent}, zip_directory(args.path))
        return self.request("/team/revisions", "POST", body, kind)

    def upload_run(self, args):
        meta = {"revisionId": args.revision, "caseId": args.case, "label": args.label, "model": args.model, "environment": args.environment,
                "createdAt": args.created_at, "durationMs": args.duration_ms, "cost": args.cost, "note": args.note}
        body, kind = multipart({"meta": json.dumps(meta, ensure_ascii=False)}, zip_directory(args.directory))
        return self.request("/team/runs", "POST", body, kind)

    def judge_start(self, args):
        evaluation = self.api("/team/evaluations", "POST", {"runId": args.run, "agent": args.agent, "model": args.model})
        return self._pack(evaluation["id"], args.agent, args.out, evaluation)

    def judge_pack(self, args):
        return self._pack(args.evaluation, args.agent, args.out, None)

    def _pack(self, evaluation_id, agent, out, evaluation):
        data = self.request(f"/team/evaluations/{evaluation_id}/pack", "GET", None, None, raw=True)
        target = extract_pack(data, out or default_pack_dir(evaluation_id))
        return {"evaluation": evaluation or {"id": evaluation_id}, "directory": str(target), "guide": str(target / "JUDGE.md"),
                "next": AGENT_HINTS.get(agent, AGENT_HINTS["other"]).format(dir=target),
                "submit": f"judge-submit {evaluation_id} {target / 'answer.txt'}"}

    def judge_submit(self, args):
        text = Path(args.file).expanduser().read_text(encoding="utf-8")
        return self.api(f"/team/evaluations/{args.evaluation}/submit", "POST", {"judgement": text, "model": args.model})
