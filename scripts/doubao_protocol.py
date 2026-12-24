"""安装、生成、收集分别提交；本模块不下载交付文件或自动重投。"""
import fcntl
import hashlib
import json
import os
import shutil
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path

PHASES = ('install', 'generate', 'collect')

def now():
    return datetime.now(timezone.utc).isoformat().replace('+00:00', 'Z')

def digest(path):
    with open(path, 'rb') as stream:
        h = hashlib.sha256()
        for block in iter(lambda: stream.read(1024 * 1024), b''):
            h.update(block)
        return h.hexdigest()

def clean_hash(value):
    return str(value or '').lower().removeprefix('sha256:')

def execute(argv):
    result = subprocess.run(argv, text=True, capture_output=True,
                            env=dict(os.environ, PH_TASK_NO_AUTO_UPDATE='1'))
    try:
        value = json.loads(result.stdout)
    except ValueError:
        value = {'state': 'outcome_unknown', 'text': result.stdout[-2000:], 'error': result.stderr[-2000:]}
    return result.returncode, value

def input_object(response, path):
    task = response.get('task')
    if not isinstance(task, dict):
        raise RuntimeError('上传响应缺少 task，先核对 ph-task 返回，不能猜 objectId')
    matches = [item for item in task.get('inputs', [])
               if item.get('originalName') == path.name
               and clean_hash(item.get('contentHash')) == digest(path)
               and item.get('size') == path.stat().st_size and item.get('objectId')]
    if len(matches) != 1:
        raise RuntimeError('无法唯一定位本次上传的 objectId，请核对 Task inputs')
    return matches[0]['objectId']

def install_evidence(result, adaptation):
    evidence = result.get('data', {}).get('bridge_result', {})
    name = adaptation['expectedSkillName']
    path = evidence.get('installed_path', '')
    expected = '/DoubaoWork/skills/' + name
    if (result.get('state') != 'installed' or evidence.get('skill_name') != name
            or not path.startswith('/') or str(Path(path)) != path or not path.endswith(expected)
            or clean_hash(evidence.get('zip_hash')) != adaptation['zipSha256']):
        raise RuntimeError('安装回执的名称、目录或 ZIP hash 与准备包不一致')
    return evidence

def model_token(value):
    """「doubao-2.1-lite」和目录里的「豆包 2.1 Lite」归一成同一个比较串。"""
    return ''.join(c for c in str(value or '').lower().replace('豆包', 'doubao') if c.isalnum() or c == '.')

def resolve_model(items, wanted):
    """按精确 ID 或归一后的名称在模型目录里找唯一可选项；找不到返回 None，不猜相近项。"""
    token = model_token(wanted)
    matches = [i for i in items if i.get('selectable') is True and (str(i.get('model_id')) == str(wanted) or model_token(i.get('name')) == token)]
    return matches[0] if len(matches) == 1 else None

def not_sent_reason(response, submitted):
    """桥接只回 code=read、没有 bridge_result，且到启动期限才结束：远端在期限内没把消息发进豆包会话。"""
    data = response.get('data') or {}
    result = data.get('bridge_result') or {}
    if result.get('error') == 'conversation_quarantined' and result.get('submitted') is False:
        return '远端已隔离该会话（原因：' + str(result.get('quarantine_reason') or '未知') + '），消息没有发出；远端解除隔离后可用 --retry 换 key 重发'
    if result or data.get('code') != 'read':
        return ''
    final = (data.get('lifecycle') or {}).get('final_at') or data.get('finished_at') or ''
    try:
        final_ts = datetime.fromisoformat(final.replace('Z', '+00:00')).timestamp()
        deadline = float(submitted.get('start_before'))
    except (TypeError, ValueError):
        return ''
    if final_ts + 5 < deadline:
        return ''
    return '远端在启动期限内没把消息发进豆包会话（只回 read、无桥接结果），常见原因是该会话在远端被锁或被隔离；消息未进入会话，确认后可用 --retry 换 key 重发'

def collection_prompt(task, kind='pptx', run=''):
    if kind == 'xlsx':
        return f'''不修改、不重新生成、不重新导出、不补截图。只收集刚才生成的现有 Excel（.xlsx）文件；缺少的文件如实报告，不补做。
将现有文件发布到 ProtoHub Task {task}。先用 ph-task start 为收集创建你自己的 Run，不接管其他 Run，不读取其他产物来改写本次结果。
搬运前计算原文件的 SHA-256，写 collection-manifest.json：{{"files":[{{"path":"交付文件名.xlsx","sha256":"真实哈希"}}]}}，path 为交付目录内相对路径。交付目录根只放这一个 .xlsx（保留原文件名）和清单，不放脚本、截图或其他文件；仅复制，不改内容。复制后再次核对 hash，不一致就停止。
用 ph-task submit 的 --file 发布该产物目录并提交自己的 Run，Deliverable 逻辑名用 collection-{run or 'xlsx'}，不和别的交付共用。不创建分享、不自动验收。不把仅 upload 当正式交付。
只报告 Task ID、自己的 Run ID、Deliverable Revision、已有原文件路径及上传结果；生成过飞书在线表格的，附上表格链接。上传失败只报告失败，不改动产物。'''
    return f'''不修改、不重新生成、不重新导出、不补截图。只收集刚才生成的现有 PPTX 和预览文件；缺少的文件如实报告，不补做。
将现有文件发布到 ProtoHub Task {task}。先用 ph-task start 为收集创建你自己的 Run，不接管其他 Run，不读取其他产物来改写本次结果。
搬运前计算每个原文件的 SHA-256，写 collection-manifest.json：{{"files":[{{"path":"final.pptx","sha256":"真实哈希"}}]}}，path 为交付目录内相对路径。PPTX 放根目录，已有页图放 screens/p01.png 等对应页码名称，仅复制和改文件名，不改内容。复制后再次核对 hash，不一致就停止。
用 ph-task submit 的 --file 发布该产物目录并提交自己的 Run，不创建分享、不自动验收。不把仅 upload 当正式交付。
只报告 Task ID、自己的 Run ID、Deliverable Revision、已有原文件路径及上传结果；生成过飞书幻灯片的，附上幻灯片链接。上传失败只报告失败，不改动产物。'''

class Protocol:
    def __init__(self, root, api, doubao, runner=execute):
        self.root, self.api, self.doubao, self.runner = Path(root), api, str(doubao), runner

    def save(self):
        temp = self.path.with_suffix('.tmp')
        temp.write_text(json.dumps(self.receipt, ensure_ascii=False, indent=2))
        temp.chmod(0o600)
        temp.replace(self.path)

    def checked(self, argv):
        code, value = self.runner(argv)
        if code:
            raise RuntimeError(json.dumps(value, ensure_ascii=False))
        return value

    def others(self):
        """同目录其他运行的回执，用于复用同一 Task 的上传和已核验安装；读不了的跳过。"""
        for path in sorted(self.path.parent.glob('*.json')):
            if path == self.path:
                continue
            try:
                other = json.loads(path.read_text())
            except ValueError:
                continue
            if isinstance(other, dict) and other.get('protocol') == 2 and isinstance(other.get('phases'), dict):
                yield other

    def require_open_task(self):
        """远端不从已完成 / 已取消的 Task 下载附件，安装会在十几秒内以 no_answer 失败（2026-11-18 实测）。"""
        task = self.checked(['ph-task', '--json', 'get', self.receipt['phTaskId']])['tasks'][0]
        if task.get('status') in ('done', 'cancelled', 'canceled', 'archived'):
            raise RuntimeError(f"ProtoHub Task {task['id']} 状态为 {task['status']}，远端不会从中下载 ZIP；新建一个 Task（ph-task create --project doubao）后用新 run 重新安装")

    def upload(self, path, key):
        uploads = self.receipt.setdefault('uploads', {})
        if key in uploads:
            if uploads[key]['sha256'] != digest(path):
                raise RuntimeError('待上传文件已改变，请重新准备运行')
            return uploads[key]['objectId']
        sha = digest(path)
        for other in self.others():
            if other.get('phTaskId') != self.receipt['phTaskId']:
                continue
            for item in (other.get('uploads') or {}).values():
                if item.get('sha256') == sha and item.get('objectId'):
                    # 同一 Task 已有内容相同的输入，直接复用 objectId，不再上传一份。
                    uploads[key] = {'objectId': item['objectId'], 'sha256': sha, 'reusedFrom': other['runId']}
                    self.save()
                    return item['objectId']
        response = self.checked(['ph-task', '--json', 'upload', self.receipt['phTaskId'], str(path), '--input'])
        # 原始回执先落盘，即使 objectId 解析失败也保留恢复证据。
        self.receipt.setdefault('uploadResponses', {})[key] = response
        self.save()
        object_id = input_object(response, path)
        uploads[key] = {'objectId': object_id, 'sha256': digest(path)}
        self.save()
        return object_id

    def sync(self, phase):
        p = self.receipt['phases'][phase]
        body = {k: p[k] for k in ('status', 'taskId', 'key', 'conversationId', 'startedAt', 'finishedAt', 'durationMs', 'error', 'model') if k in p}
        body.update(phase=phase, phTaskId=self.receipt['phTaskId'])
        return self.api('/agent/runs/' + self.receipt['runId'] + '/status', 'POST', body)

    def reuse_install(self):
        """远端同名 skill 最近一次核验安装的 ZIP hash 与本次一致时，复用安装回执，不再上传和安装。"""
        a = self.receipt['adaptation']
        latest = None
        for other in self.others():
            p = other['phases'].get('install')
            if p and (other.get('adaptation') or {}).get('expectedSkillName') == a['expectedSkillName']:
                if latest is None or p.get('startedAt', '') > latest[1].get('startedAt', ''):
                    latest = (other, p)
        # 最近一次同名安装还没核验（在途或未知）时不复用，避免它随后用别的内容覆盖。
        if not latest or latest[1].get('status') != 'installed':
            return None
        other, p = latest
        if clean_hash((p.get('installation') or {}).get('zip_hash')) != a['zipSha256']:
            return None
        stamp = now()
        self.receipt['phases']['install'] = {'key': p['key'], 'status': 'installed', 'taskId': p.get('taskId', ''), 'installation': p['installation'],
                                             'reusedFrom': other['runId'], 'startedAt': stamp, 'finishedAt': stamp, 'durationMs': 0}
        self.save()
        self.sync('install')
        return {'receipt': self.receipt, 'action': '远端已装同名同 hash 的 skill（来自 ' + other['runId'] + '），跳过上传和安装', 'next': f'doubao-dispatch {self.receipt["runId"]} --confirm'}

    def catalog_model(self, wanted):
        """新建前读模型目录，把设置里的模型名解析成精确 model_id；读不到或不唯一时不指定，保持客户端默认。"""
        key = 'se-' + self.receipt['runId'] + '-models'
        code, response = self.runner([sys.executable, self.doubao, 'models', '--key', key])
        task_id = str(response.get('task_id') or response.get('id') or '')
        record = {'key': key, 'wanted': wanted}
        if task_id:
            code, response = self.runner([sys.executable, self.doubao, 'wait', task_id, '--timeout', '180'])
            items = (response.get('data') or {}).get('bridge_result', {}).get('items') or []
            hit = resolve_model(items, wanted) if response.get('state') == 'models' else None
            record.update(taskId=task_id, items=items)
            if hit:
                record.update(modelId=str(hit['model_id']), name=hit.get('name', ''))
        if not record.get('modelId'):
            record['error'] = '模型目录里找不到唯一可选的「' + wanted + '」，本次不指定模型'
        self.receipt['modelCatalog'] = record
        self.save()
        return record.get('modelId', '')

    def submit(self, phase, argv, conversation='', suffix=''):
        phases = self.receipt['phases']
        if phase in phases:
            self.sync(phase)
            return {'receipt': self.receipt, 'action': '阶段已经提交或结果未知；只 watch 原 taskId，不重新派发'}
        key = 'se-' + self.receipt['runId'] + '-' + phase + suffix
        phases[phase] = {'key': key, 'status': 'outcome_unknown', 'startedAt': now()}
        if conversation:
            phases[phase]['conversationId'] = conversation
        self.save()
        self.sync(phase)
        code, response = self.runner([sys.executable, self.doubao] + argv + ['--key', key])
        p = phases[phase]
        p['response'], p['exitCode'] = response, code
        task_id = str(response.get('task_id') or response.get('id') or '')
        if task_id:
            p.update(taskId=task_id, status='submitted')
        self.save()
        self.sync(phase)
        return {'receipt': self.receipt, 'next': f'doubao-watch {self.receipt["runId"]} --phase {phase}' if task_id else '结果未知，核对原 key；不能重投'}

    def watch(self, phase, timeout=None):
        p = self.receipt['phases'].get(phase)
        if not p or not p.get('taskId'):
            raise RuntimeError('没有该阶段已核实的 taskId，不能猜测或重投')
        if p['status'] in ('installed', 'generated', 'collected'):
            self.sync(phase)
            return self.receipt
        argv = [sys.executable, self.doubao, 'watch' if timeout is None else 'wait', p['taskId']]
        if timeout is not None:
            argv += ['--timeout', str(timeout)]
        code, response = self.runner(argv)
        p['watchResult'], p['watchExitCode'] = response, code
        self.save()  # failed 等非零退出也必须保留原响应。
        state = response.get('state', '')
        result = response.get('data', {}).get('bridge_result', {})
        if result.get('state') in ('failed', 'cancelled', 'expired', 'stopped') or result.get('status') in ('failed', 'cancelled', 'expired', 'stopped'):
            state = result.get('state') if result.get('state') in ('failed', 'cancelled', 'expired', 'stopped') else result['status']
        if state == 'installed' and phase == 'install':
            try:
                p['installation'] = install_evidence(response, self.receipt['adaptation'])
                p['status'] = 'installed'
            except RuntimeError as exc:
                p.update(status='failed', error=str(exc))
        elif state == 'completed' and phase != 'install' and str(response.get('text') or '').strip():
            p['status'] = 'generated' if phase == 'generate' else 'collected'
            if phase == 'generate':
                cid = result.get('conversation_id')
                if isinstance(cid, (str, int)) and str(cid).isdigit():
                    p['conversationId'] = str(cid)
                evidence = result.get('model_evidence') or {}
                p['modelEvidence'] = evidence
                if evidence.get('model_selection_confirmed') is True and evidence.get('persisted_model_id'):
                    persisted = str(evidence['persisted_model_id'])
                    names = {str(i.get('model_id')): i.get('name') for i in (self.receipt.get('modelCatalog') or {}).get('items', [])}
                    p['model'] = names.get(persisted) or persisted
        elif state in ('needs_input', 'questions'):
            p['status'] = 'needs_input'
        elif state in ('failed', 'cancelled', 'expired', 'no_answer', 'stopped') or state == 'completed':
            reason = not_sent_reason(response, p.get('response') or {})
            code = result.get('error_code') or result.get('error')
            p.update(status='failed', error='桥接阶段终止：' + state + ('：' + reason if reason else '（' + str(code) + '）' if isinstance(code, str) and code else ''))
            if reason:
                p['notSent'] = True
        else:
            p.update(status='watch_interrupted', error='观察未完成：' + state + '；保留原 taskId，不重投')
        if p['status'] in ('installed', 'generated', 'collected', 'failed'):
            p['finishedAt'] = now()
            p['durationMs'] = max(0, round((datetime.fromisoformat(p['finishedAt'].replace('Z', '+00:00')) - datetime.fromisoformat(p['startedAt'].replace('Z', '+00:00'))).total_seconds() * 1000))
        if p['status'] in ('installed', 'generated', 'collected'):
            p.pop('error', None)
        self.save()
        self.sync(phase)
        return {'receipt': self.receipt, 'result': response}

    def run(self, args):
        if not args.run or any(c not in 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-' for c in args.run):
            raise RuntimeError('无效运行 ID')
        self.path = self.root / '.data' / 'dispatch' / (args.run + '.json')
        self.path.parent.mkdir(parents=True, exist_ok=True)
        with self.path.with_suffix('.lock').open('a') as lock:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError as exc:
                raise RuntimeError('本次运行已有命令或 watch 执行中，不启动重复监听') from exc
            self.receipt = json.loads(self.path.read_text()) if self.path.exists() else {}
            if self.receipt and self.receipt.get('protocol') != 2:
                raise RuntimeError('旧派发回执不能转为新协议，请保留旧记录并重新准备')
            if args.action in ('doubao-watch', 'doubao-wait'):
                if not self.receipt:
                    raise RuntimeError('缺少运行回执')
                return self.watch(args.phase, args.timeout if args.action == 'doubao-wait' else None)
            if not args.confirm:
                raise RuntimeError('外部操作需用户授权后传 --confirm')
            state = self.api('/state')  # 豆包运行不受本机生成开关约束（CLAUDE.md、SKILL.md 约定），这里只读模型设置。
            info = self.api('/agent/runs/' + args.run)
            if info['adaptation'].get('protocol') != 2:
                raise RuntimeError('旧准备包的目录与新安装器不兼容，请重新准备')
            if info['run']['status'].startswith('completed'):
                raise RuntimeError('已完成运行不允许重新派发')
            task = getattr(args, 'ph_task', None)
            if self.receipt and task and self.receipt['phTaskId'] != task:
                raise RuntimeError('不能更换运行关联的 ProtoHub Task')
            if not self.receipt:
                if args.action != 'doubao-install' or not task:
                    raise RuntimeError('先执行 doubao-install 并绑定授权 Task')
                self.receipt = {'protocol': 2, 'runId': args.run, 'phTaskId': task, 'adaptation': info['adaptation'], 'phases': {}}
                self.save()
            phases = self.receipt['phases']
            phase = {'doubao-install': 'install', 'doubao-dispatch': 'generate', 'doubao-collect': 'collect'}[args.action]
            suffix = ''
            if phase == 'collect' and getattr(args, 'retry', False):
                old = phases.get('collect')
                if not old or old.get('status') != 'failed':
                    raise RuntimeError('只有已确认失败的收集才能重试；结果未知或仍在进行时只 watch 原 taskId')
                if not old.get('notSent') and not getattr(args, 'not_delivered', False):
                    raise RuntimeError('回执不能证明消息没进会话；先在豆包会话里确认没有这条收集消息，再加 --not-delivered')
                # 旧尝试原样留档；新 key 带时间，不会撞上手工重发用过的 key。
                self.receipt.setdefault('attempts', {}).setdefault('collect', []).append(phases.pop('collect'))
                suffix = '-r' + datetime.now(timezone.utc).strftime('%m%d%H%M%S')
            if phase in phases:
                self.sync(phase)
                return {'receipt': self.receipt, 'action': '保留原 key/taskId，执行 watch；不重复提交'}
            if phase == 'install' and not getattr(args, 'reinstall', False):
                reused = self.reuse_install()
                if reused:
                    return reused
            if phase == 'install':
                self.require_open_task()
                package = Path(info['zipPath'])
                if digest(package) != info['adaptation']['zipSha256'] or package.stat().st_size > 20 * 1024 * 1024:
                    raise RuntimeError('ZIP hash 变化或超过安装器 20 MiB 限制')
                unique = self.path.with_name(args.run + '-skill.zip')
                shutil.copyfile(package, unique)
                obj = self.upload(unique, 'skill')
                return self.submit(phase, ['install-skill', '--task-id', self.receipt['phTaskId'], '--object-id', obj])
            if phases.get('install', {}).get('status') != 'installed':
                raise RuntimeError('安装尚未核验，不能生成')
            if phase == 'generate':
                text = info['instructions']
                argv = ['submit']
                object_ids = []
                attachments = info.get('case', {}).get('attachments', [])
                for a in attachments:
                    path = Path(a['path'])
                    if path.suffix.lower() not in ('.png', '.jpg', '.jpeg', '.txt', '.pdf') or not 0 < path.stat().st_size <= 10 * 1024 * 1024:
                        raise RuntimeError('案例含不支持的输入附件，停止派发：' + a['name'])
                if len(attachments) > 10:
                    raise RuntimeError('案例输入附件超过 10 个，不自动拆分')
                for a in attachments:
                    source = Path(a['path'])
                    copy = self.path.with_name(args.run + '-' + hashlib.sha256(a['id'].encode()).hexdigest()[:12] + source.suffix.lower())
                    shutil.copyfile(source, copy)
                    object_ids.append(self.upload(copy, a['id']))
                if object_ids:
                    argv += ['--task-id', self.receipt['phTaskId']]
                    for object_id in object_ids:
                        argv += ['--object-id', object_id]
                model_id = args.model_id
                wanted = (state['settings'].get('doubaoModel') or 'doubao-2.1-lite').strip()
                if not model_id and not getattr(args, 'client_default', False):
                    # 不显式指定时桥接不回报模型，平台只能兜底猜；按设置的模型名解析出精确 ID 再新建。
                    model_id = self.catalog_model(wanted)
                if model_id:
                    argv += ['--model-id', model_id]
                self.receipt['generationPrompt'] = text
                self.receipt['requestedModelId'] = model_id
            else:
                generation = phases.get('generate', {})
                if generation.get('status') != 'generated' or not generation.get('conversationId'):
                    raise RuntimeError('生成未完成或缺少真实 conversation_id，不能收集')
                project = info.get('case', {}).get('projectId', '')
                kind = next((p.get('outputKind') for p in state.get('projects', []) if p.get('id') == project), '') or 'pptx'
                text = collection_prompt(self.receipt['phTaskId'], kind, args.run)
                argv = ['submit', '--conversation-id', generation['conversationId']]
                self.receipt['collectionPrompt'] = text
            if len(text) > 3600:
                raise RuntimeError('提示词超过桥接预留上限，不截断或拆分')
            prompt = self.path.with_name(args.run + '-' + phase + '.txt')
            prompt.write_text(text)
            prompt.chmod(0o600)
            self.save()
            return self.submit(phase, argv + ['--file', str(prompt)], phases.get('generate', {}).get('conversationId', '') if phase == 'collect' else '', suffix)
