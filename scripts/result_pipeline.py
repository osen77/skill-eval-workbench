"""只接收既有交付，截图在本机产生，不调用生成模型。"""
import fcntl
import json
import os
import re
import shutil
import subprocess
import tempfile
import time
from pathlib import Path
from doubao_protocol import execute, digest, clean_hash


def select_deliveries(task, producer):
    if not any(r['id'] == producer and r['status'] == 'submitted' for r in task.get('runs', [])):
        raise RuntimeError('目标产出 Run 未正式提交')
    selected = []
    for deliverable in task.get('deliverables', []):
        revisions = [r for r in deliverable.get('revisions', []) if r.get('runId') == producer]
        if len(revisions) > 1:
            raise RuntimeError('同一产出 Run 有多个 Revision，请先明确交付版本')
        if revisions:
            revision = revisions[0]
            selected.append({**revision, 'logicalName': deliverable['logicalName'], 'deliverableId': deliverable['id']})
    pptx = [v for v in selected if v['logicalName'].lower().endswith('.pptx')]
    if len(pptx) != 1:
        raise RuntimeError('需要唯一的正式 PPTX 单文件交付；bundle 或多个 PPTX 请先明确拆包和选择')
    return selected


DOUBAO = Path.home() / '.claude/skills/doubao/scripts/doubao_api.py'
SLIDES_URL = re.compile(r'https://[a-z0-9.-]+\.(?:larkoffice\.com|feishu\.cn)/(?:slides|wiki)/[A-Za-z0-9]+')


def slides_urls(*texts):
    return sorted({m for t in texts for m in SLIDES_URL.findall(t or '')})


def lark(argv, cwd):
    result = subprocess.run(['lark-cli', 'slides', *argv, '--as', 'user'], cwd=cwd, text=True, capture_output=True, timeout=300)
    try:
        value = json.loads(result.stdout)
    except ValueError:
        value = {}
    if result.returncode or not value.get('ok'):
        raise RuntimeError('lark-cli 失败：' + (result.stdout or result.stderr)[-1500:])
    return value['data']


def matching_receiver(root, task_id, selected):
    manifest_path = root / 'run.json'
    if not manifest_path.is_file():
        return None
    manifest = json.loads(manifest_path.read_text())
    if manifest.get('taskId') != task_id or manifest.get('complete') is not True:
        return None
    entries = []
    for wanted in selected:
        matches = [x for x in manifest.get('deliverables', []) if x.get('revisionId') == wanted['id'] and x.get('objectId') == wanted['objectId'] and clean_hash(x.get('contentHash')) == clean_hash(wanted.get('contentHash'))]
        if len(matches) != 1:
            return None
        item = matches[0]
        path = root / item['localPath']
        if path.is_symlink() or not path.resolve().is_relative_to(root.resolve()) or not path.is_file():
            raise RuntimeError('接收文件路径越界或缺失')
        if digest(path) != clean_hash(wanted['contentHash']):
            raise RuntimeError('下载文件与精确交付 Revision 的 hash 不一致')
        entries.append((wanted, path))
    return entries


def libreoffice_cmd():
    cmd = shutil.which('soffice')
    if cmd:
        return cmd
    mac_app = Path('/Applications/LibreOffice.app/Contents/MacOS/soffice')
    if mac_app.is_file():
        return str(mac_app)
    raise RuntimeError('系统未安装 LibreOffice (soffice)，无法渲染 xlsx')


LIBREOFFICE_FONT_SUBST = '''<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Common/Font/Substitution"><prop oor:name="Replacement" oor:op="fuse"><value>true</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Font/Substitution/FontPairs">
<node oor:name="_0" oor:op="replace"><prop oor:name="ReplaceFont" oor:op="fuse"><value>微软雅黑</value></prop><prop oor:name="SubstituteFont" oor:op="fuse"><value>PingFang SC</value></prop><prop oor:name="Always" oor:op="fuse"><value>true</value></prop><prop oor:name="OnScreenOnly" oor:op="fuse"><value>false</value></prop></node>
<node oor:name="_1" oor:op="replace"><prop oor:name="ReplaceFont" oor:op="fuse"><value>Microsoft YaHei</value></prop><prop oor:name="SubstituteFont" oor:op="fuse"><value>PingFang SC</value></prop><prop oor:name="Always" oor:op="fuse"><value>true</value></prop><prop oor:name="OnScreenOnly" oor:op="fuse"><value>false</value></prop></node>
<node oor:name="_2" oor:op="replace"><prop oor:name="ReplaceFont" oor:op="fuse"><value>SimSun</value></prop><prop oor:name="SubstituteFont" oor:op="fuse"><value>PingFang SC</value></prop><prop oor:name="Always" oor:op="fuse"><value>true</value></prop><prop oor:name="OnScreenOnly" oor:op="fuse"><value>false</value></prop></node>
<node oor:name="_3" oor:op="replace"><prop oor:name="ReplaceFont" oor:op="fuse"><value>宋体</value></prop><prop oor:name="SubstituteFont" oor:op="fuse"><value>PingFang SC</value></prop><prop oor:name="Always" oor:op="fuse"><value>true</value></prop><prop oor:name="OnScreenOnly" oor:op="fuse"><value>false</value></prop></node>
</oor:items>
'''


def is_dummy_cell(f_val, d_val):
    if f_val is None:
        return d_val is None or str(d_val).strip() == ''
    if isinstance(f_val, str) and f_val.startswith('='):
        if 'SUBTOTAL(' in f_val.upper():
            return False   # 表格合计行：没缓存值或为 0 也是表格的一部分，不能当预留行裁掉
        if d_val is None:
            return True
        if isinstance(d_val, (int, float)) and d_val == 0:
            return True
        if str(d_val).strip() in ('', '0'):
            return True
        return False
    return str(f_val).strip() == ''


def compute_effective_print_area(ws, ws_data):
    from openpyxl.utils.cell import range_boundaries, get_column_letter

    min_col, min_row, max_col, max_row = 1, 1, ws.max_column, ws.max_row
    pa = ws.print_area
    if pa:
        if isinstance(pa, list):
            pa = pa[0]
        if '!' in pa:
            pa = pa.split('!')[-1]
        pa = pa.replace('$', '')
        try:
            c1, r1, c2, r2 = range_boundaries(pa)
            min_col, min_row, max_col, max_row = c1, r1, c2, r2
        except Exception:
            pass

    # 从末行往上扫，若一行所有非空单元格都是公式、且缓存值都为 0 / "" / None，则视为预留行裁掉；遇到第一行含常量、非零结果或 SUBTOTAL 合计就停。
    eff_max_row = min_row
    for r in range(max_row, min_row - 1, -1):
        if ws.row_dimensions[r].hidden:
            continue   # 隐藏行截图里看不见，不撑开范围（长表把合计行藏起来、改在页头写摘要）
        is_row_dummy = True
        for c in range(min_col, max_col + 1):
            f_val = ws.cell(r, c).value
            d_val = ws_data.cell(r, c).value
            if not is_dummy_cell(f_val, d_val):
                is_row_dummy = False
                break
        if not is_row_dummy:
            eff_max_row = r
            break

    # 横向保留原打印范围；合并格只在左上角存值，右侧空列仍可能承载内容和布局。
    return f'{get_column_letter(min_col)}{min_row}:{get_column_letter(max_col)}{eff_max_row}'


def draw_truncation_banner(width, text, height=52):
    from PIL import Image, ImageDraw, ImageFont

    banner = Image.new('RGB', (width, height), '#f8fafc')
    draw = ImageDraw.Draw(banner)
    draw.line([(0, 0), (width, 0)], fill='#e2e8f0', width=1)
    font = None
    for font_path in [
        '/System/Library/Fonts/Hiragino Sans GB.ttc',
        '/System/Library/Fonts/STHeiti Light.ttc',
        '/System/Library/Fonts/PingFang.ttc',
        '/Library/Fonts/Arial Unicode.ttf',
        '/System/Library/Fonts/Supplemental/Arial Unicode.ttf',
    ]:
        if os.path.exists(font_path):
            try:
                font = ImageFont.truetype(font_path, 18)
                break
            except Exception:
                pass
    if font is None:
        try:
            font = ImageFont.load_default()
        except Exception:
            font = None
    if font:
        bbox = draw.textbbox((0, 0), text, font=font)
        text_w = bbox[2] - bbox[0]
        text_h = bbox[3] - bbox[1]
        x = (width - text_w) // 2 - bbox[0]
        y = (height - text_h) // 2 - bbox[1]
        draw.text((x, y), text, fill='#64748b', font=font)
    else:
        draw.text(((width - 150) // 2, (height - 18) // 2), text, fill='#64748b')
    return banner


def stitch_sheet_pages(page_imgs, max_h=8000, gap=24, banner_h=52, bottom_pad=24):
    """把一个 sheet 的多页 PDF 渲染结果竖向拼接为单张图片。

    保持宽度不缩（如 1404px 宽），按页顺序拼到接近 max_h (8000px) 就停；
    若有超出截断，在底部添加浅灰说明条「仅显示前 N 页，共 M 页」。
    分页是 LibreOffice 按纸张切的，不是表格本身的分段：页与页之间裁掉页边距直接相接，
    不留白缝（gap 只用在说明条之前）。
    """
    from PIL import Image, ImageChops

    if not page_imgs:
        raise ValueError('未提供任何页面图像')
    if len(page_imgs) == 1:
        img = page_imgs[0]
        if img.width > max_h or img.height > max_h:
            ratio = min(max_h / img.width, max_h / img.height)
            img = img.resize((max(1, int(img.width * ratio)), max(1, int(img.height * ratio))), Image.Resampling.LANCZOS)
        return img

    M = len(page_imgs)
    cropped = []
    for p_idx, p_img in enumerate(page_imgs):
        rgb = p_img.convert('RGB')
        bg = Image.new('RGB', rgb.size, (255, 255, 255))
        diff = ImageChops.difference(rgb, bg).convert('L').point(lambda v: 255 if v > 6 else 0)
        bbox = diff.getbbox()
        if not bbox:
            continue
        left, top, right, bottom = bbox
        # 分页处常有一两行只剩抗锯齿碎点的近白行，接起来会成一条白缝，裁掉。
        # 阈值只放过碎点（不到 1%）：卡片内的空白行靠两侧画布和边框也有约 5%，不能当成白行裁
        def sparse(y):
            return diff.crop((left, y, right, y + 1)).histogram()[255] < (right - left) * 0.01
        while bottom - top > 1 and sparse(bottom - 1):
            bottom -= 1
        while p_idx > 0 and bottom - top > 1 and sparse(top):
            top += 1
        crop_top = 0 if p_idx == 0 else top
        crop_bottom = bottom
        cropped.append(p_img.crop((0, crop_top, p_img.width, crop_bottom)))

    if not cropped:
        return page_imgs[0]
    if len(cropped) == 1 and M == 1:
        return cropped[0]

    accum_h = cropped[0].height
    chosen_n = 1
    for i in range(1, len(cropped)):
        next_h = accum_h + cropped[i].height
        needed = next_h + gap + banner_h if (i + 1 < M) else (next_h + bottom_pad)
        if needed <= max_h:
            accum_h = next_h
            chosen_n = i + 1
        else:
            break

    N = chosen_n
    pages_to_stitch = cropped[:N]
    max_w = max(p.width for p in pages_to_stitch)
    is_truncated = N < M

    if is_truncated:
        total_h = accum_h + gap + banner_h
    else:
        total_h = accum_h + bottom_pad

    stitched = Image.new('RGB', (max_w, total_h), (255, 255, 255))
    y = 0
    for p in pages_to_stitch:
        stitched.paste(p, (0, y))
        y += p.height

    if is_truncated:
        banner = draw_truncation_banner(max_w, f'仅显示前 {N} 页，共 {M} 页', height=banner_h)
        stitched.paste(banner, (0, y + gap))

    if stitched.width > max_h:
        ratio = max_h / stitched.width
        stitched = stitched.resize((max_h, max(1, int(stitched.height * ratio))), Image.Resampling.LANCZOS)

    return stitched


def render_xlsx_file(source_path, artifact_id, expected_hash, directory, first_sheet=None):
    soffice = libreoffice_cmd()
    ver_res = subprocess.run([soffice, '--version'], capture_output=True, text=True, timeout=10)
    version = ver_res.stdout.strip() or 'LibreOffice'

    import openpyxl
    from PIL import Image

    wb = openpyxl.load_workbook(source_path)
    visible_sheets = [s for s in wb.worksheets if s.sheet_state == 'visible']
    if not visible_sheets:
        raise RuntimeError('工作簿没有可见工作表')
    if first_sheet:
        lead = [s for s in visible_sheets if s.title == first_sheet]
        if not lead:
            raise RuntimeError(f'找不到可见工作表：{first_sheet}')
        visible_sheets = lead + [s for s in visible_sheets if s.title != first_sheet]

    with tempfile.TemporaryDirectory(prefix='se-xlsx-') as tmp_dir:
        tmppath = Path(tmp_dir)
        profile_user = tmppath / 'profile/user'
        profile_user.mkdir(parents=True, exist_ok=True)
        (profile_user / 'registrymodifications.xcu').write_text(LIBREOFFICE_FONT_SUBST)

        pages = []
        for sheet_idx, target_ws in enumerate(visible_sheets):
            sub_wb = openpyxl.load_workbook(source_path)
            sub_wb_data = openpyxl.load_workbook(source_path, data_only=True)
            for idx, ws in enumerate(sub_wb.worksheets):
                if ws.title == target_ws.title:
                    ws.sheet_state = 'visible'
                    if ws.views and ws.views.sheetView:
                        ws.views.sheetView[0].tabSelected = True
                    ws.print_options.horizontalCentered = True
                    if not ws.page_setup.orientation:
                        ws.page_setup.orientation = 'landscape'
                    if not ws.page_setup.paperSize:
                        ws.page_setup.paperSize = ws.PAPERSIZE_A4
                    ws.sheet_properties.pageSetUpPr.fitToPage = True
                    ws.page_setup.fitToWidth = 1
                    ws.page_setup.fitToHeight = 0
                    pa = compute_effective_print_area(ws, sub_wb_data[ws.title])
                    if pa:
                        ws.print_area = pa
                else:
                    ws.sheet_state = 'hidden'
                    if ws.views and ws.views.sheetView:
                        ws.views.sheetView[0].tabSelected = False
                    ws.print_area = None
                    ws.print_title_rows = None
                    ws.print_title_cols = None
            sub_wb.views = [openpyxl.workbook.views.BookView(activeTab=sheet_idx)]
            sub_wb.active = sheet_idx

            sheet_file = tmppath / f'sheet_{sheet_idx}.xlsx'
            sub_wb.save(sheet_file)

            outdir = tmppath / f'out_{sheet_idx}'
            outdir.mkdir(exist_ok=True)
            cmd = [
                soffice,
                f'-env:UserInstallation=file://{tmppath}/profile',
                '--norestore',
                '--nologo',
                '--invisible',
                '--convert-to', 'pdf',
                '--outdir', str(outdir),
                str(sheet_file)
            ]
            res = subprocess.run(cmd, capture_output=True, text=True, timeout=180)
            if res.returncode != 0:
                raise RuntimeError(f'LibreOffice 转换工作表 {target_ws.title} 失败：' + (res.stderr or res.stdout)[-1500:])
            pdf_files = list(outdir.glob('*.pdf'))
            if not pdf_files:
                raise RuntimeError(f'LibreOffice 未生成工作表 {target_ws.title} 的 PDF 文件')
            pdf_file = pdf_files[0]

            page_imgs = []
            try:
                import fitz
                doc = fitz.open(pdf_file)
                for p in doc:
                    pix = p.get_pixmap(dpi=120)
                    page_imgs.append(Image.frombytes('RGB', [pix.width, pix.height], pix.samples))
            except ImportError:
                pdftoppm = shutil.which('pdftoppm')
                mutool = shutil.which('mutool')
                if pdftoppm:
                    prefix = outdir / 'p'
                    subprocess.run([pdftoppm, '-png', '-r', '120', str(pdf_file), str(prefix)], check=True, capture_output=True)
                    for p_png in sorted(outdir.glob('p-*.png')):
                        page_imgs.append(Image.open(p_png))
                elif mutool:
                    subprocess.run([mutool, 'draw', '-r', '120', '-o', str(outdir / 'p%02d.png'), str(pdf_file)], check=True, capture_output=True)
                    for p_png in sorted(outdir.glob('p*.png')):
                        page_imgs.append(Image.open(p_png))
                else:
                    raise RuntimeError('系统未安装 PyMuPDF (fitz)、pdftoppm 或 mutool，无法渲染 PDF')

            if not page_imgs:
                raise RuntimeError(f'工作表 {target_ws.title} 未生成任何图像')

            final_img = stitch_sheet_pages(page_imgs)

            dest = directory / f'p{sheet_idx+1:02d}.png'
            final_img.save(str(dest), format='PNG')
            pages.append({
                'number': sheet_idx + 1,
                'path': dest.name,
                'sha256': digest(dest),
                'title': target_ws.title
            })

    manifest = {
        'sourceArtifactId': artifact_id,
        'sourceSha256': expected_hash,
        'renderer': 'libreoffice',
        'rendererVersion': version,
        'renderedAt': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()),
        'pages': pages,
    }
    manifest_path = directory / 'render-manifest.json'
    manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2))
    return manifest


class ResultPipeline:
    def __init__(self, root, api, runner=execute):
        self.root, self.api, self.runner = Path(root), api, runner
        self.data_dir = Path(os.environ.get('SKILL_EVAL_DATA', self.root / '.data'))
        self.receivers = Path.home() / '.protohub/runs'

    def save(self):
        temp = self.receipt_path.with_suffix('.tmp')
        temp.write_text(json.dumps(self.receipt, ensure_ascii=False, indent=2))
        temp.chmod(0o600)
        temp.replace(self.receipt_path)

    def checked(self, argv):
        code, response = self.runner(argv)
        if code:
            raise RuntimeError(json.dumps(response, ensure_ascii=False))
        return response

    def current(self, rid):
        return next(r for r in self.api('/state')['runs'] if r['id'] == rid)

    def render(self, rid, force=False, first_sheet=None):
        run = self.current(rid)
        candidates = [a for a in run.get('artifacts', []) if a['kind'] in ('pptx', 'xlsx')]
        if not candidates and run.get('pages') and all(p.get('artifactId') for p in run['pages']):
            return run  # PDF / 飞书幻灯片交付已带逐页图，没有 PPTX/XLSX 可渲染。
        if len(candidates) != 1 or not run.get('pages'):
            raise RuntimeError('先导入唯一 PPTX 或 XLSX 及页面信息')
        source = candidates[0]
        source_hash = digest(Path(source['path']))
        if not force:
            if run.get('render'):
                if run['render']['sourceSha256'] != source_hash:
                    raise RuntimeError('已渲染结果的源文件发生变化')
                return run
            if all(p.get('artifactId') for p in run['pages']):
                return run  # 已有完整原始截图，不覆盖。
        directory = Path(self.receipt.get('renderDirectory', '')).resolve() if (not force and self.receipt.get('renderDirectory')) else None
        if not directory or not (directory / 'render-manifest.json').is_file():
            directory = Path(tempfile.mkdtemp(prefix=rid + '-render-', dir=self.receipt_path.parent)).resolve()
            self.receipt['renderDirectory'] = str(directory)
            self.save()
            if source['kind'] == 'xlsx':
                render_xlsx_file(Path(source['path']).resolve(), source['id'], source_hash, directory, first_sheet=first_sheet)
            else:
                result = subprocess.run(['node', str(self.root / 'scripts/render_pptx.cjs'), source['id'], source_hash, str(len(run['pages'])), str(directory)], text=True, capture_output=True, timeout=300)
                if result.returncode:
                    raise RuntimeError('本机截图失败：' + result.stderr[-2500:])
        manifest = json.loads((directory / 'render-manifest.json').read_text())
        if manifest['sourceSha256'] != source_hash or manifest['sourceArtifactId'] != source['id']:
            raise RuntimeError('截图缓存来源不匹配')
        if digest(Path(source['path'])) != source_hash:
            raise RuntimeError('渲染期间源文件发生变化')
        req_body = {'directory': str(directory), 'manifest': manifest}
        if force:
            req_body['force'] = True
        run = self.api('/agent/runs/' + rid + '/screenshots', 'POST', req_body)
        self.receipt.update(rendered=True, sourceSha256=source_hash)
        self.save()
        return run

    def trace(self, rid):
        """导出原生成会话的 trace 并挂到运行上：只读，不重新生成。同一 key 重试会复用远端结果。"""
        run = self.current(rid)
        if any(c['name'] == 'Skill 调用' and c['status'] == 'pass' for c in run.get('checks', [])):
            return run
        dispatch = json.loads((self.data_dir / 'dispatch' / (rid + '.json')).read_text())
        generate = dispatch.get('phases', {}).get('generate', {})
        if not generate.get('taskId') or not generate.get('conversationId'):
            raise RuntimeError('缺少原生成 task 或会话，不能导出 trace')
        key = self.receipt.setdefault('traceKey', 'se-' + rid + '-trace')
        directory = Path(self.receipt.get('traceDirectory') or '.')
        if not self.receipt.get('traceDirectory') or not (directory / 'manifest.json').is_file():
            directory = Path(tempfile.mkdtemp(prefix=rid + '-trace-', dir=self.receipt_path.parent)).resolve()
            self.receipt['traceDirectory'] = str(directory)
            self.save()
            adaptation = dispatch['adaptation']
            result = subprocess.run(['python3', str(DOUBAO), 'trace', generate['taskId'], '--delivery-task', dispatch['phTaskId'], '--key', key,
                                     '--output', str(directory), '--wait', '--timeout', '1800',
                                     '--skill', adaptation['expectedSkillName'], '--hash', adaptation['skillMdSha256']],
                                    text=True, capture_output=True, timeout=2000)
            # 退出码 2 是 trace_partial（如缺逐条时间戳），文件已经下载。
            if result.returncode not in (0, 2) or not (directory / 'manifest.json').is_file():
                raise RuntimeError('trace 导出失败，可用同一 key 重试：' + (result.stdout + result.stderr)[-1500:])
        manifest = json.loads((directory / 'manifest.json').read_text())
        if manifest.get('completeness') == 'missing' and not manifest.get('file_hashes'):
            # 远端按规则拒绝导出（如原首轮边界不可证明），没有可挂的文件；同一 key 重试结果不变。
            raise RuntimeError('远端未导出轨迹（completeness=missing）：' + str(manifest.get('error') or '无原因'))
        run = self.api('/agent/runs/' + rid + '/evidence', 'POST', {'directory': str(directory), 'reviewed': False})
        self.receipt.pop('traceError', None)
        self.receipt['traceAttached'] = True
        self.save()
        return run

    def with_trace(self, rid, run):
        if not (self.data_dir / 'dispatch' / (rid + '.json')).is_file():
            return run  # 不是豆包运行。
        try:
            return self.trace(rid)
        except (RuntimeError, OSError, KeyError, subprocess.TimeoutExpired) as exc:
            self.receipt['traceError'] = str(exc)[-2000:]
            self.save()
            return run

    def receive(self, args):
        current = self.current(args.run)
        if current['status'] in ('completed', 'completed_unverified', 'imported'):
            return self.with_trace(args.run, self.render(args.run))
        dispatch_path = self.data_dir / 'dispatch' / (args.run + '.json')
        dispatch = json.loads(dispatch_path.read_text())
        collect = dispatch.get('phases', {}).get('collect', {})
        if collect.get('status') != 'collected':
            raise RuntimeError('收集阶段尚未完成，不猜测交付')
        task_id = dispatch['phTaskId']
        response = self.checked(['ph-task', '--json', 'get', task_id])
        task = next(t for t in response.get('tasks', []) if t['id'] == task_id)
        producer = args.ph_run or self.receipt.get('producerRunId')
        if not producer:
            reported = set(re.findall(r'\br_[a-f0-9]{32}\b', collect.get('watchResult', {}).get('text') or ''))
            candidates = [r['id'] for r in task.get('runs', []) if r['id'] in reported and r['status'] == 'submitted' and r.get('revisionIds')]
            if len(candidates) != 1:
                raise RuntimeError('无法唯一确定产出 Run，请显式传 --ph-run')
            producer = candidates[0]
        try:
            selected = select_deliveries(task, producer)
        except RuntimeError as missing:
            # 只有飞书幻灯片、没有 PPTX 时，用收集回复里的幻灯片链接在本机截图入库。
            if args.slides_url and not SLIDES_URL.fullmatch(args.slides_url):
                raise RuntimeError('--slides-url 不是飞书幻灯片链接') from missing
            urls = [args.slides_url] if args.slides_url else slides_urls(collect.get('watchResult', {}).get('text'), dispatch.get('phases', {}).get('generate', {}).get('watchResult', {}).get('text'))
            if len(urls) != 1:
                raise RuntimeError(f'{missing}；回复里找到 {len(urls)} 个飞书幻灯片链接，可用 --slides-url 指定') from missing
            return self.with_trace(args.run, self.receive_slides(args.run, urls[0], task_id, producer))
        if self.receipt.get('selected') and self.receipt['selected'] != selected:
            raise RuntimeError('已冻结的交付选择发生变化，请核对原 Revision')
        self.receipt.update(taskId=task_id, producerRunId=producer, selected=selected)
        self.save()
        receiver_id = args.receiver_run or self.receipt.get('receiverRunId')
        entries = None
        if receiver_id:
            if not re.fullmatch(r'r_[a-f0-9]{32}', receiver_id):
                raise RuntimeError('接收 Run ID 无效')
            entries = matching_receiver(self.receivers / receiver_id, task_id, selected)
        else:
            for root in sorted(self.receivers.glob('r_*')):
                entries = matching_receiver(root, task_id, selected)
                if entries:
                    receiver_id = root.name
                    break
        if not entries:
            # 当前 ph-task 仅下载 latest；不能让错误的最新版混入目标运行。
            for v in selected:
                d = next(d for d in task['deliverables'] if d['id'] == v['deliverableId'])
                if d['latestRevisionId'] != v['id']:
                    raise RuntimeError('目标 Revision 已非最新且无本机缓存；需 ph-task 精确版本下载能力，不能自动替换')
            if receiver_id:
                raise RuntimeError('现有接收 Run 的文件不完整或版本不符；先按其原 start operation 恢复下载，不另建 Run')
            else:
                if self.receipt.get('startAttempted'):
                    raise RuntimeError('接收 start 结果未知，先核对原 operation/Run，不重复 start')
                if not args.confirm:
                    raise RuntimeError('需要创建专用接收 Run，请在用户授权后传 --confirm')
                self.receipt['startAttempted'] = True
                self.save()
                started = self.checked(['ph-task', '--json', 'start', task_id, '--agent', 'skill-eval-receive-' + args.run])
                receiver_id = started['run']['id']
                self.receipt.update(receiverRunId=receiver_id, startedHere=True)
                self.save()
            entries = matching_receiver(self.receivers / receiver_id, task_id, selected)
        if not entries:
            raise RuntimeError('接收文件不完整或不是目标 Revision，停止导入')
        self.receipt['receiverRunId'] = receiver_id
        self.save()
        directory = Path(tempfile.mkdtemp(prefix=args.run + '-received-', dir=self.receipt_path.parent))
        names = set()
        for metadata, source in entries:
            name = metadata['logicalName']
            suffix = Path(name).suffix.lower()
            if suffix == '.pptx':
                name = 'final.pptx'
            elif name not in ('collection-manifest.json', 'execution-evidence.json') and not re.fullmatch(r'p\d+\.(png|jpg|jpeg|webp)', name, re.I):
                continue
            if name in names:
                raise RuntimeError('交付文件名冲突')
            names.add(name)
            target = directory / ('screens' if suffix in ('.png', '.jpg', '.jpeg', '.webp') else '') / name
            target.parent.mkdir(exist_ok=True)
            shutil.copyfile(source, target)
        # 不改写远端清单里的路径；若目录协议不符由导入校验明确拒绝。
        self.receipt['receivedDirectory'] = str(directory)
        self.save()
        self.api('/agent/runs/' + args.run + '/import', 'POST', {'directory': str(directory), 'model': '', 'phTaskId': task_id, 'phRunId': producer})
        self.receipt['imported'] = True
        self.save()
        return self.with_trace(args.run, self.render(args.run))

    def receive_slides(self, rid, url, task_id, producer):
        if self.receipt.get('slidesUrl', url) != url:
            raise RuntimeError('已记录的幻灯片链接与本次不同，请核对')
        if self.receipt.get('selected'):
            raise RuntimeError('该运行已按文件交付接收过，不改用幻灯片')
        self.receipt.update(taskId=task_id, producerRunId=producer, slidesUrl=url)
        self.save()
        directory = Path(tempfile.mkdtemp(prefix=rid + '-slides-', dir=self.receipt_path.parent))
        info = lark(['+xml-get', '--presentation', url], directory)
        count = len(re.findall(r'<slide[\s>]', info['xml_presentation']['content']))
        if not count:
            raise RuntimeError('幻灯片没有页面')
        shots = {}
        for attempt in range(3):
            missing = [n for n in range(1, count + 1) if n not in shots]
            for start in range(0, len(missing), 10):
                try:
                    data = lark(['+screenshot', '--presentation', url, '--slide-number', ','.join(map(str, missing[start:start + 10])), '--output-dir', 'raw'], directory)
                except RuntimeError:
                    continue  # 偶发空返回，下一轮只补缺页。
                for item in data.get('screenshots', []):
                    shots[item['slide_number']] = Path(item['path'])
            if len(shots) == count:
                break
            time.sleep(2)
        screens = directory / 'screens'
        screens.mkdir()
        for n, path in shots.items():
            if path.is_symlink() or not path.resolve().is_relative_to(directory.resolve()):
                raise RuntimeError('截图路径越界')
            shutil.copyfile(path, screens / f'p{n:02d}{path.suffix.lower()}')
        (directory / 'slides.json').write_text(json.dumps({'url': url, 'presentationId': info.get('xml_presentation_id'), 'revisionId': info.get('revision_id'), 'pageCount': count, 'capturedPages': sorted(shots), 'capturedAt': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), 'source': '收集后用本机 lark-cli 截取的飞书现状，不是原始交付文件'}, ensure_ascii=False, indent=2))
        shutil.rmtree(directory / 'raw')
        self.receipt.update(receivedDirectory=str(directory), slidesPages=count, slidesCaptured=len(shots))
        self.save()
        run = self.api('/agent/runs/' + rid + '/import', 'POST', {'directory': str(directory), 'model': '', 'phTaskId': task_id, 'phRunId': producer})
        self.receipt['imported'] = True
        self.save()
        return run

    def run(self, args):
        if not re.fullmatch(r'[a-zA-Z0-9-]+', args.run):
            raise RuntimeError('运行 ID 无效')
        folder = self.data_dir / 'receive'
        folder.mkdir(exist_ok=True)
        self.receipt_path = folder / (args.run + '.json')
        with self.receipt_path.with_suffix('.lock').open('a') as lock:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError as exc:
                raise RuntimeError('该运行正在接收或渲染') from exc
            self.receipt = json.loads(self.receipt_path.read_text()) if self.receipt_path.exists() else {'runId': args.run}
            if args.action == 'render-result':
                result = self.render(args.run, force=getattr(args, 'force', False), first_sheet=getattr(args, 'first_sheet', None))
            elif args.action == 'fetch-trace':
                result = self.trace(args.run)
            else:
                result = self.receive(args)
            self.receipt['completed'] = True
            self.save()
            return {'runId': args.run, 'status': result['status'], 'pages': len(result['pages']), 'images': sum(bool(p.get('artifactId')) for p in result['pages']), 'renderer': result.get('render'), 'skillInvocation': next((c['status'] for c in result.get('checks', []) if c['name'] == 'Skill 调用'), 'unknown'), 'traceError': self.receipt.get('traceError'), 'url': 'http://127.0.0.1:4783/', 'receipt': str(self.receipt_path)}
