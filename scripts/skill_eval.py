#!/usr/bin/env python3
"""Claude Code 使用的本机评测 CLI；外部派发只调用现有 doubao / ph-task。"""
import argparse
import json
import os
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from doubao_protocol import Protocol
from result_pipeline import ResultPipeline
from team_client import TeamClient

ROOT = Path(__file__).resolve().parents[1]
# 团队 skill 包里有 platform.json（团队服务地址）；个人平台目录里没有，默认连本机。
try: TEAM_URL = json.loads((ROOT / "platform.json").read_text())["url"].rstrip("/")
except (OSError, ValueError, KeyError): TEAM_URL = ""
BASE = os.environ.get("SKILL_EVAL_URL", TEAM_URL or "http://127.0.0.1:4783").rstrip("/")
# 给人看的链接走外部域名；接口调用仍走本机 BASE。
PUBLIC = os.environ.get("SKILL_EVAL_PUBLIC_URL", TEAM_URL or BASE).rstrip("/")
TOKEN_FILE = Path.home() / ".config/skill-eval/token"
DOUBAO = Path.home() / ".claude/skills/doubao/scripts/doubao_api.py"

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None

def token():
    value = os.environ.get("SKILL_EVAL_TOKEN", "")
    if not value and TOKEN_FILE.exists(): value = TOKEN_FILE.read_text().strip()
    return value

def api(path, method="GET", body=None):
    raw = None if body is None else json.dumps(body, ensure_ascii=False).encode()
    return request(path, method, raw, "application/json")

def upload_file(path):
    boundary = "skill-eval-" + os.urandom(12).hex()
    name = path.name.replace('"', "_")
    data = (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{name}"\r\nContent-Type: application/octet-stream\r\n\r\n').encode() + path.read_bytes() + f"\r\n--{boundary}--\r\n".encode()
    return request("/upload", "POST", data, "multipart/form-data; boundary=" + boundary)

def request(path, method="GET", data=None, content_type=None, raw=False):
    headers = {"X-Skill-Eval": "1"}
    if content_type: headers["Content-Type"] = content_type
    if token(): headers["Authorization"] = "Bearer " + token()
    req = urllib.request.Request(BASE + "/api" + path, data=data, method=method, headers=headers)
    local = urllib.parse.urlparse(BASE).hostname in ("127.0.0.1", "localhost", "::1")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({} if local else None), NoRedirect)
    try:
        with opener.open(req, timeout=300) as response:
            return response.read() if raw else json.load(response)
    except urllib.error.HTTPError as error:
        try:
            detail = json.load(error).get("error", str(error))
        except (ValueError, AttributeError):
            detail = str(error)
        if error.code == 401: detail += "；团队服务先在网页「账号 → CLI Token」生成 Token，再运行 set-token <Token>"
        raise RuntimeError(detail) from error

def command(argv):
    env = dict(os.environ, PH_TASK_NO_AUTO_UPDATE="1")
    result = subprocess.run(argv, text=True, capture_output=True, env=env)
    try:
        value = json.loads(result.stdout)
    except json.JSONDecodeError:
        value = {"text": result.stdout.strip()}
    if result.returncode:
        raise RuntimeError(json.dumps({"command": argv[0], "exit": result.returncode, "result": value, "stderr": result.stderr[-2000:]}, ensure_ascii=False))
    return value

def required_confirm(args):
    if not args.confirm:
        raise RuntimeError("外部上传、派发或模型调用需用户授权后传 --confirm；不能自行推断授权")

def main():
    parser = argparse.ArgumentParser(description="Skill 评测工作台的 Agent 入口，默认只操作本机")
    sub = parser.add_subparsers(dest="action", required=True)
    for name in ["state", "inbox", "health"]: sub.add_parser(name)
    sub.add_parser("local-preflight")
    p = sub.add_parser("create-project", help="创建新项目"); p.add_argument("--name", required=True); p.add_argument("--kind", choices=["pptx", "image", "markdown", "html", "xlsx"], default="pptx", help="产物类型")
    p = sub.add_parser("create-case"); p.add_argument("--name", required=True); p.add_argument("--prompt", required=True); p.add_argument("--project", default="", help="项目 ID；平台只有一个项目时可省略"); p.add_argument("--attach", action="append", default=None, help="上传为用例附件，可重复")
    p = sub.add_parser("run-local"); p.add_argument("revision"); p.add_argument("case"); p.add_argument("--confirm", action="store_true"); p.add_argument("--executor", choices=["local", "local_cpa"], default="", help="本次运行的环境，默认沿用设置"); p.add_argument("--model", default="", help="本次运行的模型，默认沿用设置"); p.add_argument("--effort", choices=["low", "medium", "high", "xhigh", "max"], default="", help="本次运行的思考深度，默认沿用设置"); p.add_argument("--budget", type=float, default=0, help="本次运行的预算上限（美元），默认沿用设置")
    p = sub.add_parser("register"); p.add_argument("path"); p.add_argument("--name", required=True); p.add_argument("--judge", action="store_true"); p.add_argument("--project", default="", help="项目 ID；裁判不属于项目；只有一个项目时可省略")
    p = sub.add_parser("diff"); p.add_argument("left"); p.add_argument("right")
    p = sub.add_parser("compare"); p.add_argument("left"); p.add_argument("right")
    p = sub.add_parser("prepare-doubao"); p.add_argument("revision"); p.add_argument("case")
    for name in ["doubao-install", "doubao-dispatch", "doubao-collect"]:
        p = sub.add_parser(name); p.add_argument("run"); p.add_argument("--confirm", action="store_true")
        if name != "doubao-collect": p.add_argument("--ph-task", required=name == "doubao-install")
        if name == "doubao-install": p.add_argument("--reinstall", action="store_true", help="远端已装同 hash 也重新上传安装")
        if name == "doubao-dispatch":
            p.add_argument("--model-id", default="", help="仅使用用户指定且 models 返回可选的精确 ID；不传时按设置 doubaoModel 从模型目录解析")
            p.add_argument("--client-default", action="store_true", help="不指定模型，沿用豆包客户端默认（平台只能兜底记录模型）")
        if name == "doubao-collect":
            p.add_argument("--retry", action="store_true", help="上次收集已确认失败且消息未进会话时，换新 key 重发")
            p.add_argument("--not-delivered", action="store_true", help="已在豆包会话里确认没有上次的收集消息")
    p = sub.add_parser("doubao-watch"); p.add_argument("run"); p.add_argument("--phase", choices=["install", "generate", "collect"], required=True)
    p = sub.add_parser("doubao-wait"); p.add_argument("run"); p.add_argument("--timeout", type=int, default=1200); p.add_argument("--phase", choices=["install", "generate", "collect"], default="generate")
    p = sub.add_parser("import-result"); p.add_argument("run"); p.add_argument("directory"); p.add_argument("--model", default="未知"); p.add_argument("--ph-task", default=""); p.add_argument("--ph-run", default="")
    p = sub.add_parser("import-local", help="把本机已跑完的运行目录（PPTX/XLSX + screens/pNN 截图）导入为历史运行"); p.add_argument("revision"); p.add_argument("case"); p.add_argument("directory"); p.add_argument("--label", required=True); p.add_argument("--model", default="未知"); p.add_argument("--environment", default=""); p.add_argument("--created-at", default=""); p.add_argument("--duration-ms", type=int, default=0); p.add_argument("--cost", type=float); p.add_argument("--note", default="")
    p = sub.add_parser("set-run-meta", help="修正导入运行的模型名、标签或所属版本"); p.add_argument("run"); p.add_argument("--model", default=""); p.add_argument("--label", default=""); p.add_argument("--revision", default=""); p.add_argument("--note", default=""); p.add_argument("--created-at", default="")
    p = sub.add_parser("rename-revision", help="修改版本或裁判的显示名"); p.add_argument("revision"); p.add_argument("name")
    p = sub.add_parser("set-revision-time", help="修改版本创建时间（RFC3339）"); p.add_argument("revision"); p.add_argument("created_at")
    p = sub.add_parser("placeholder-revision", help="登记文件未保留的历史版本，只能挂导入"); p.add_argument("--name", required=True); p.add_argument("--source", required=True); p.add_argument("--created-at", default=""); p.add_argument("--skill-name", default="ppt"); p.add_argument("--project", default="")
    p = sub.add_parser("recollect", help="收集失败的生成运行从已有文件重新收集，不重新生成"); p.add_argument("run")
    p = sub.add_parser("delete-import", help="删除未被引用的历史导入运行，或失败、已取消的生成运行，需 --confirm；--with-evaluations 连同它的裁判结果一起删"); p.add_argument("run"); p.add_argument("--confirm", action="store_true"); p.add_argument("--with-evaluations", action="store_true")
    p = sub.add_parser("edit-case", help="修改用例名称或 prompt；--prompt-file 读文件"); p.add_argument("case"); p.add_argument("--name", default=""); p.add_argument("--prompt-file", default=""); p.add_argument("--attach", action="append", default=None, help="上传为用例附件，可重复；传了就整体替换原有附件")
    p = sub.add_parser("move-case", help="把用例连同运行移到另一个项目；跨项目的版本在目标项目登记同一快照的记录，需 --confirm"); p.add_argument("case"); p.add_argument("--project", required=True); p.add_argument("--confirm", action="store_true")
    p = sub.add_parser("delete-revision", help="删除未被引用的版本及其快照，需 --confirm"); p.add_argument("revision"); p.add_argument("--confirm", action="store_true")
    p = sub.add_parser("redact-revision", help="从冻结快照删除文件并记录前后 hash，需 --confirm"); p.add_argument("revision"); p.add_argument("paths", nargs="+"); p.add_argument("--reason", required=True); p.add_argument("--confirm", action="store_true")
    p = sub.add_parser("attach-evidence"); p.add_argument("run"); p.add_argument("directory"); p.add_argument("--reviewed", action="store_true", help="已审阅原 turn 绑定、实际工具返回及缺失项")
    p = sub.add_parser("render-result"); p.add_argument("run"); p.add_argument("--force", action="store_true", help="强制重新渲染，不复用已有页图"); p.add_argument("--first-sheet", help="XLSX 把指定工作表排到第一页（只改展示顺序，不改原文件）")
    p = sub.add_parser("fetch-trace", help="导出豆包原生成会话 trace 并自动核验挂到运行（只读）"); p.add_argument("run")
    p = sub.add_parser("receive-result"); p.add_argument("run"); p.add_argument("--ph-run", default=""); p.add_argument("--receiver-run", default=""); p.add_argument("--slides-url", default=""); p.add_argument("--confirm", action="store_true")
    p = sub.add_parser("proposal"); p.add_argument("--file", required=True, help="parentId/runId/caseId/intent/allowedFiles JSON 文件")
    p = sub.add_parser("ack-feedback"); p.add_argument("id"); p.add_argument("--confirm", action="store_true")
    p = sub.add_parser("evaluate"); p.add_argument("run"); p.add_argument("--confirm", action="store_true")
    p = sub.add_parser("refinish-eval", help="用已有结果重新收卷失败的评价，不调用模型"); p.add_argument("evaluation")
    # 团队服务：上传在自己电脑上生成的版本和产物，用自己的 Agent 当裁判
    p = sub.add_parser("set-token", help="保存团队服务的个人 Token（网页「账号 → CLI Token」生成）"); p.add_argument("token")
    p = sub.add_parser("upload-revision", help="把 skill 目录打 zip 上传为项目里的冻结快照；同内容重传复用已有版本"); p.add_argument("path"); p.add_argument("--name", required=True); p.add_argument("--project", default=""); p.add_argument("--parent", default="", help="父版本 ID，用于 diff")
    p = sub.add_parser("upload-run", help="把自己跑完的产物目录（PPTX/XLSX/PDF + screens/pNN 截图 + run-log.md）上传为一次运行"); p.add_argument("revision"); p.add_argument("case"); p.add_argument("directory"); p.add_argument("--label", required=True); p.add_argument("--model", default="未知"); p.add_argument("--environment", default=""); p.add_argument("--created-at", default=""); p.add_argument("--duration-ms", type=int, default=0); p.add_argument("--cost", type=float); p.add_argument("--note", default="")
    agents = ["claude-code", "codex", "doubao", "other"]
    p = sub.add_parser("judge-start", help="发起一次外部裁判并下载材料包：平台准备材料，你的 Agent 只读评价"); p.add_argument("run"); p.add_argument("--agent", choices=agents, required=True); p.add_argument("--model", default=""); p.add_argument("--out", default="")
    p = sub.add_parser("judge-pack", help="重新下载外部裁判的材料包"); p.add_argument("evaluation"); p.add_argument("--agent", choices=agents, default="other"); p.add_argument("--out", default="")
    p = sub.add_parser("judge-submit", help="交卷：提交 Agent 的最终答复（judgement JSON），平台算分出报告"); p.add_argument("evaluation"); p.add_argument("file"); p.add_argument("--model", default="")
    args = parser.parse_args()
    team = TeamClient(api, request)
    if args.action in ["state", "health"]: result = api("/" + args.action)
    elif args.action == "local-preflight": result = api("/agent/local/preflight")
    elif args.action == "create-project": result = api("/projects", "POST", {"name": args.name, "outputKind": args.kind})
    elif args.action == "create-case":
        body = {"name": args.name, "prompt": args.prompt, "projectId": args.project}
        if args.attach: body["attachments"] = [upload_file(Path(f)) for f in args.attach]
        result = api("/cases", "POST", body)
    elif args.action == "run-local": required_confirm(args); result = api("/runs", "POST", {"revisionId": args.revision, "caseId": args.case, "confirmed": True, "executor": args.executor, "model": args.model, "effort": args.effort, "budget": args.budget})
    elif args.action == "inbox": result = api("/agent/inbox")
    elif args.action == "register": result = api("/revisions", "POST", {"path": str(Path(args.path).expanduser().resolve()), "name": args.name, "kind": "judge" if args.judge else "skill", "projectId": "" if args.judge else args.project})
    elif args.action == "diff": result = api("/revisions/diff?" + urllib.parse.urlencode({"left":args.left,"right":args.right}))
    elif args.action == "compare":
        state = api("/state"); left = next(r for r in state["runs"] if r["id"] == args.left); right = next(r for r in state["runs"] if r["id"] == args.right)
        if left["caseId"] != right["caseId"]: raise RuntimeError("只能比较同一案例")
        result = {"url": PUBLIC + "/compare?" + urllib.parse.urlencode({"case": left["caseId"], "left": args.left, "right": args.right})}
    elif args.action == "prepare-doubao": result = api("/agent/doubao/prepare", "POST", {"revisionId": args.revision, "caseId": args.case})
    elif args.action in ["doubao-install", "doubao-dispatch", "doubao-collect", "doubao-watch", "doubao-wait"]: result = Protocol(ROOT, api, DOUBAO).run(args)
    elif args.action == "import-result": result = api("/agent/runs/" + args.run + "/import", "POST", {"directory": str(Path(args.directory).expanduser().resolve()), "model": args.model, "phTaskId": args.ph_task, "phRunId": args.ph_run})
    elif args.action == "import-local": result = api("/agent/import-local", "POST", {"revisionId": args.revision, "caseId": args.case, "directory": str(Path(args.directory).expanduser().resolve()), "label": args.label, "model": args.model, "environment": args.environment, "createdAt": args.created_at, "durationMs": args.duration_ms, "cost": args.cost, "note": args.note})
    elif args.action == "set-run-meta": result = api("/agent/runs/" + args.run + "/meta", "POST", {"model": args.model, "label": args.label, "revisionId": args.revision, "note": args.note, "createdAt": args.created_at})
    elif args.action == "set-revision-time": result = api("/agent/revisions/" + args.revision + "/meta", "POST", {"createdAt": args.created_at})
    elif args.action == "placeholder-revision": result = api("/agent/revisions-placeholder", "POST", {"name": args.name, "source": args.source, "createdAt": args.created_at, "skillName": args.skill_name, "projectId": args.project})
    elif args.action == "recollect": result = api("/agent/runs/" + args.run + "/recollect", "POST", {})
    elif args.action == "delete-import": required_confirm(args); result = api("/agent/runs/" + args.run + "/delete" + ("?evaluations=1" if args.with_evaluations else ""), "POST", {})
    elif args.action == "rename-revision": result = api("/agent/revisions/" + args.revision + "/meta", "POST", {"name": args.name})
    elif args.action == "edit-case":
        body = {"name": args.name, "prompt": Path(args.prompt_file).read_text() if args.prompt_file else ""}
        if args.attach is not None: body["attachments"] = [upload_file(Path(f)) for f in args.attach]
        result = api("/agent/cases/" + args.case + "/meta", "POST", body)
    elif args.action == "move-case": required_confirm(args); result = api("/agent/cases/" + args.case + "/move", "POST", {"projectId": args.project, "confirmed": True})
    elif args.action == "delete-revision": required_confirm(args); result = api("/agent/revisions/" + args.revision + "/delete", "POST", {})
    elif args.action == "redact-revision": required_confirm(args); result = api("/agent/revisions/" + args.revision + "/redact", "POST", {"paths": args.paths, "reason": args.reason})
    elif args.action == "attach-evidence": result = api("/agent/runs/" + args.run + "/evidence", "POST", {"directory": str(Path(args.directory).expanduser().resolve()), "reviewed": args.reviewed})
    elif args.action in ("render-result", "receive-result", "fetch-trace"): result = ResultPipeline(ROOT, api).run(args)
    elif args.action == "proposal": result = api("/proposals", "POST", json.loads(Path(args.file).read_text()))
    elif args.action == "ack-feedback": required_confirm(args); result = api("/agent/feedback/" + args.id + "/ack", "POST", {"confirmed": True})
    elif args.action == "refinish-eval": result = api("/evaluations/" + args.evaluation + "/refinish", "POST", {})
    elif args.action == "evaluate": required_confirm(args); result = api("/evaluations", "POST", {"runId": args.run, "confirmed": True})
    elif args.action == "set-token":
        TOKEN_FILE.parent.mkdir(parents=True, exist_ok=True); TOKEN_FILE.write_text(args.token.strip() + "\n"); TOKEN_FILE.chmod(0o600)
        result = {"saved": str(TOKEN_FILE), "me": api("/me")}
    elif args.action == "upload-revision": result = team.upload_revision(args)
    elif args.action == "upload-run": result = team.upload_run(args)
    elif args.action == "judge-start": result = team.judge_start(args)
    elif args.action == "judge-pack": result = team.judge_pack(args)
    elif args.action == "judge-submit": result = team.judge_submit(args)
    print(json.dumps(result, ensure_ascii=False, indent=2))

if __name__ == "__main__":
    try: main()
    except (RuntimeError, OSError, ValueError, StopIteration, urllib.error.URLError) as exc:
        print(json.dumps({"error": str(exc) or "找不到指定记录"}, ensure_ascii=False), file=sys.stderr)
        sys.exit(1)
