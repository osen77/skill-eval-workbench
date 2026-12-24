import json
import tempfile
import unittest
from pathlib import Path
from result_pipeline import select_deliveries, matching_receiver, slides_urls
from doubao_protocol import digest


class ResultPipelineTest(unittest.TestCase):
    def test_exact_revision_and_hash(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            file = root / 'final.pptx'
            file.write_bytes(b'existing artifact')
            revision = {'id': 'rev-original', 'runId': 'producer', 'objectId': 'obj-original', 'contentHash': 'sha256:' + digest(file)}
            task = {'runs': [{'id': 'producer', 'status': 'submitted'}], 'deliverables': [{'id': 'd-one', 'logicalName': 'final.pptx', 'revisions': [revision]}]}
            selected = select_deliveries(task, 'producer')
            manifest = {'taskId': 'task', 'complete': True, 'deliverables': [{'revisionId': revision['id'], 'objectId': revision['objectId'], 'contentHash': revision['contentHash'], 'localPath': 'final.pptx'}]}
            (root / 'run.json').write_text(json.dumps(manifest))
            self.assertEqual(matching_receiver(root, 'task', selected)[0][1], file)
            self.assertIsNone(matching_receiver(root, 'other-task', selected))
            manifest['deliverables'][0]['revisionId'] = 'rev-latest'
            (root / 'run.json').write_text(json.dumps(manifest))
            self.assertIsNone(matching_receiver(root, 'task', selected))
            manifest['deliverables'][0]['revisionId'] = revision['id']
            (root / 'run.json').write_text(json.dumps(manifest))
            file.write_bytes(b'changed')
            with self.assertRaises(RuntimeError):
                matching_receiver(root, 'task', selected)

    def test_requires_submitted_unique_pptx(self):
        with self.assertRaises(RuntimeError):
            select_deliveries({'runs': [{'id': 'producer', 'status': 'active'}]}, 'producer')
        with self.assertRaises(RuntimeError):
            select_deliveries({'runs': [{'id': 'producer', 'status': 'submitted'}]}, 'producer')

    def test_slides_urls_from_reply(self):
        text = '课件链接：https://example.larkoffice.com/slides/AbCdEfGh12345678）。另见 https://example.larkoffice.com/docx/abc'
        self.assertEqual(slides_urls(text, None, text), ['https://example.larkoffice.com/slides/AbCdEfGh12345678'])
        self.assertEqual(slides_urls('https://example.com/slides/x'), [])

    def test_compute_effective_print_area_trim_trailing_zero_formulas(self):
        import openpyxl
        from result_pipeline import compute_effective_print_area

        wb = openpyxl.Workbook()
        ws = wb.active
        ws.cell(1, 1).value, ws.cell(1, 2).value = 'Item', 'Value'
        ws.cell(2, 1).value, ws.cell(2, 2).value = 'A', '=10'
        # 中间 0 值公式行（需保留）
        ws.cell(3, 1).value, ws.cell(3, 2).value = '=IF(1, "", "")', '=0'
        ws.cell(4, 1).value, ws.cell(4, 2).value = 'C', '=30'
        # 尾部预留 0 值公式行（需裁掉）
        for r in range(5, 11):
            ws.cell(r, 1).value, ws.cell(r, 2).value = '=IF(1, "", "")', '=0'

        wb_data = openpyxl.Workbook()
        ws_data = wb_data.active
        ws_data.cell(1, 1).value, ws_data.cell(1, 2).value = 'Item', 'Value'
        ws_data.cell(2, 1).value, ws_data.cell(2, 2).value = 'A', 10
        ws_data.cell(3, 1).value, ws_data.cell(3, 2).value = '', 0
        ws_data.cell(4, 1).value, ws_data.cell(4, 2).value = 'C', 30
        for r in range(5, 11):
            ws_data.cell(r, 1).value, ws_data.cell(r, 2).value = '', 0

        area = compute_effective_print_area(ws, ws_data)
        self.assertEqual(area, 'A1:B4')

    def test_compute_effective_print_area_keeps_bottom_total_skips_hidden(self):
        import openpyxl
        from result_pipeline import compute_effective_print_area

        ws = openpyxl.Workbook().active
        ws['A1'], ws['B1'] = '名称', '金额'
        ws['A2'], ws['B2'] = '甲', 10
        for r in range(3, 8):
            ws[f'B{r}'] = f'=IF(A{r}="","",B{r - 1})'
        ws['A8'], ws['B8'] = '="合计 · "&SUBTOTAL(103,A2:A7)', '=SUBTOTAL(109,B2:B7)'
        ws_data = openpyxl.Workbook().active
        self.assertEqual(compute_effective_print_area(ws, ws_data), 'A1:B8')
        ws.row_dimensions[8].hidden = True
        self.assertEqual(compute_effective_print_area(ws, ws_data), 'A1:B2')

    def test_compute_effective_print_area_preserves_right_edge(self):
        import openpyxl
        from result_pipeline import compute_effective_print_area

        for explicit_area in (None, 'A1:G10'):
            with self.subTest(explicit_area=explicit_area):
                ws = openpyxl.Workbook().active
                ws.merge_cells('D2:F2')
                ws['D2'] = '右对齐的日期'
                if explicit_area:
                    ws.print_area = explicit_area
                for row in range(3, 11):
                    ws[f'A{row}'] = '=0'
                ws_data = openpyxl.Workbook().active
                expected = 'A1:G2' if explicit_area else 'A1:F2'
                self.assertEqual(compute_effective_print_area(ws, ws_data), expected)

    def test_stitch_sheet_pages_truncation_with_banner(self):
        from PIL import Image, ImageDraw
        from result_pipeline import stitch_sheet_pages

        pages = []
        for i in range(10):
            im = Image.new('RGB', (1404, 1000), (255, 255, 255))
            d = ImageDraw.Draw(im)
            d.rectangle([50, 50, 1354, 950], fill=(200, 220, 240))
            pages.append(im)

        res = stitch_sheet_pages(pages, max_h=8000)
        self.assertEqual(res.width, 1404)
        self.assertLessEqual(res.height, 8000)
        self.assertGreater(res.height, 7000)

        # 验证未超限时不截断、无说明条
        pages_fit = []
        for i in range(2):
            im = Image.new('RGB', (1404, 500), (255, 255, 255))
            d = ImageDraw.Draw(im)
            d.rectangle([50, 50, 1354, 450], fill=(200, 220, 240))
            pages_fit.append(im)

        res_fit = stitch_sheet_pages(pages_fit, max_h=8000)
        self.assertEqual(res_fit.width, 1404)
        self.assertLess(res_fit.height, 2000)

    def test_stitch_sheet_pages_no_white_seam(self):
        from PIL import Image, ImageDraw
        from result_pipeline import stitch_sheet_pages

        pages = []
        for _ in range(2):
            im = Image.new('RGB', (600, 400), (255, 255, 255))
            ImageDraw.Draw(im).rectangle([50, 50, 549, 349], fill=(243, 244, 246))
            pages.append(im)
        res = stitch_sheet_pages(pages, max_h=8000)
        # 同一张表的分页接缝处不留白：第一页内容底部紧接第二页内容顶部
        seam = [res.getpixel((300, y)) for y in range(340, 360)]
        self.assertNotIn((255, 255, 255), seam)

        # 白卡片铺在灰画布上、两侧只露窄边：卡片内的空白行是内容，接缝处不能被裁掉
        pages = []
        for _ in range(2):
            im = Image.new('RGB', (1000, 400), (255, 255, 255))
            d = ImageDraw.Draw(im)
            d.rectangle([50, 50, 949, 349], fill=(243, 244, 246))
            d.rectangle([70, 50, 929, 349], fill=(255, 255, 255))
            pages.append(im)
        res = stitch_sheet_pages(pages, max_h=8000)
        self.assertEqual(res.height, 350 + 300 + 24)
