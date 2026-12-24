import json
import tempfile
import unittest
from argparse import Namespace
from pathlib import Path
from doubao_protocol import Protocol, digest, input_object, install_evidence, collection_prompt


class ProtocolTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.zip = self.root / 'skill.zip'
        self.zip.write_bytes(b'package')
        self.adapt = {'protocol': 2, 'expectedSkillName': 'ppt-version-abc', 'zipSha256': digest(self.zip)}
        self.info = {'adaptation': self.adapt, 'zipPath': str(self.zip), 'instructions': '用我 skills 目录里的 ppt-version-abc 版本。\n制作英语课件。', 'case': {}, 'run': {'status': 'prepared'}}
        self.calls, self.statuses, self.responses = [], [], []
        self.task_status = 'doing'
        self.catalog = [{'model_id': '9', 'name': '自动', 'selectable': True}, {'model_id': 'seed-lite-7b', 'name': '豆包 2.1 Lite', 'selectable': True}]
        self.client = Protocol(self.root, self.api, '/doubao.py', self.command)

    def api(self, path, method='GET', body=None):
        if path == '/state': return {'settings': {'generationEnabled': True}}
        if path.endswith('/status'):
            self.statuses.append(body.copy())
            return {}
        return self.info

    def command(self, argv):
        self.calls.append(argv)
        if 'models' in argv:
            return 0, {'id': 'models-task'}
        if argv[2:4] == ['wait', 'models-task']:
            return 0, {'state': 'models', 'data': {'bridge_result': {'items': self.catalog}}}
        if argv[:3] == ['ph-task', '--json', 'get']:
            return 0, {'tasks': [{'id': argv[3], 'status': self.task_status}]}
        if argv[0] == 'ph-task':
            path = Path(argv[-2])
            return 0, {'task': {'inputs': [{'originalName': path.name, 'size': path.stat().st_size, 'contentHash': 'sha256:' + digest(path), 'objectId': 'real-object'}]}}
        return self.responses.pop(0)

    def test_install_refuses_done_task(self):
        self.task_status = 'done'
        with self.assertRaisesRegex(RuntimeError, '新建一个 Task'):
            self.client.run(self.args('doubao-install'))
        self.assertFalse([c for c in self.calls if 'install-skill' in c])

    def args(self, action, **extra):
        values = dict(action=action, run='run-123', confirm=True, ph_task='t_123', model_id='', phase='install')
        values.update(extra)
        return Namespace(**values)

    def receipt(self, run='run-123'):
        return json.loads((self.root / '.data/dispatch' / (run + '.json')).read_text())

    def install(self):
        self.responses.append((0, {'id': 'install-task'}))
        self.client.run(self.args('doubao-install'))
        self.responses.append((0, {'state': 'installed', 'data': {'bridge_result': {'skill_name': 'ppt-version-abc', 'installed_path': '/Users/company/DoubaoWork/skills/ppt-version-abc', 'zip_hash': 'sha256:' + digest(self.zip)}}}))
        self.client.run(self.args('doubao-watch'))

    def generate(self):
        self.install()
        self.responses.append((0, {'id': 'generate-task'}))
        self.client.run(self.args('doubao-dispatch'))
        self.responses.append((0, {'state': 'completed', 'text': 'PPT 已生成', 'data': {'bridge_result': {'conversation_id': '123456'}}}))
        self.client.run(self.args('doubao-watch', phase='generate'))

    def test_install_identity_and_hash(self):
        self.install()
        self.assertEqual(self.receipt()['phases']['install']['status'], 'installed')
        response = self.receipt()['phases']['install']['watchResult']
        response['data']['bridge_result']['installed_path'] = '/Users/company/DoubaoWork/skills/wrong'
        with self.assertRaises(RuntimeError): install_evidence(response, self.adapt)
        response['data']['bridge_result']['installed_path'] = '/Users/company/DoubaoWork/skills/ppt-version-abc'
        response['data']['bridge_result']['zip_hash'] = 'wrong'
        with self.assertRaises(RuntimeError): install_evidence(response, self.adapt)

    def test_generation_and_collection_are_separate(self):
        self.generate()
        generation = self.receipt()['phases']['generate'].copy()
        prompt = self.receipt()['generationPrompt']
        for term in ['ph-task', 'submit', '上传', 'Run', 'execution-evidence']:
            self.assertNotIn(term, prompt)
        self.assertNotIn('--conversation-id', self.calls[-2])
        self.responses.append((0, {'id': 'collect-task'}))
        self.client.run(self.args('doubao-collect'))
        self.assertIn('--conversation-id', self.calls[-1])
        self.assertIn('123456', self.calls[-1])
        self.responses.append((1, {'state': 'failed', 'text': '上传失败'}))
        self.client.run(self.args('doubao-watch', phase='collect'))
        self.assertEqual(self.receipt()['phases']['generate'], generation)
        self.assertEqual(self.receipt()['phases']['collect']['status'], 'failed')
        self.assertEqual(self.statuses[-1]['phase'], 'collect')
        self.assertIn('不重新生成', collection_prompt('t_123'))
        self.assertIn('幻灯片链接', collection_prompt('t_123'))
        xlsx = collection_prompt('t_123', 'xlsx')
        self.assertIn('.xlsx', xlsx)
        self.assertNotIn('PPTX', xlsx)
        self.assertIn('collection-run-1', collection_prompt('t_123', 'xlsx', 'run-1'))

    def test_collect_requires_completed_generation_and_exact_conversation(self):
        self.install()
        with self.assertRaises(RuntimeError): self.client.run(self.args('doubao-collect'))
        self.responses.append((0, {'id': 'g'}))
        self.client.run(self.args('doubao-dispatch'))
        self.responses.append((0, {'state': 'completed', 'text': '完成', 'data': {'bridge_result': {'gateway_conversation_id': 'wrong'}}}))
        self.client.run(self.args('doubao-watch', phase='generate'))
        with self.assertRaises(RuntimeError): self.client.run(self.args('doubao-collect'))

    def test_unknown_submission_never_reposts(self):
        self.responses.append((1, {'state': 'outcome_unknown'}))
        self.client.run(self.args('doubao-install'))
        count = len(self.calls)
        self.client.run(self.args('doubao-install'))
        self.assertEqual(len(self.calls), count)
        self.assertEqual(self.receipt()['phases']['install']['status'], 'outcome_unknown')

    def test_interrupted_watch_does_not_fail_generation(self):
        self.install()
        self.responses.append((0, {'id': 'g'}))
        self.client.run(self.args('doubao-dispatch'))
        self.responses.append((1, {'state': 'watch_interrupted'}))
        self.client.run(self.args('doubao-watch', phase='generate'))
        self.assertEqual(self.receipt()['phases']['generate']['status'], 'watch_interrupted')
        self.assertNotIn('finishedAt', self.receipt()['phases']['generate'])

    def test_upload_requires_exact_object(self):
        with self.assertRaises(RuntimeError): input_object({'objectId': 'not-real'}, self.zip)

    def test_unsupported_case_attachment_blocks_dispatch(self):
        self.install()
        f = self.root / 'input.zip'
        f.write_bytes(b'not-supported')
        self.info['case'] = {'attachments': [{'id': 'a', 'name': f.name, 'path': str(f)}]}
        count = len(self.calls)
        with self.assertRaises(RuntimeError): self.client.run(self.args('doubao-dispatch'))
        self.assertEqual(len(self.calls), count)

    def test_model_resolved_from_settings_and_recorded(self):
        self.generate()
        dispatch = next(c for c in self.calls if 'submit' in c and '--file' in c)
        self.assertEqual(dispatch[dispatch.index('--model-id') + 1], 'seed-lite-7b')
        self.catalog = []
        self.responses.append((0, {'state': 'completed', 'text': '完成', 'data': {'bridge_result': {'conversation_id': '1', 'model_evidence': {'model_selection_confirmed': True, 'persisted_model_id': 'seed-lite-7b'}}}}))
        self.client.receipt['phases']['generate']['status'] = 'submitted'
        self.client.watch('generate')
        self.assertEqual(self.receipt()['phases']['generate']['model'], '豆包 2.1 Lite')

    def test_unresolved_model_falls_back_to_client_default(self):
        self.catalog = [{'model_id': 'seed-lite-7b', 'name': '豆包 2.1 Lite', 'selectable': False}]
        self.generate()
        dispatch = next(c for c in self.calls if 'submit' in c and '--file' in c)
        self.assertNotIn('--model-id', dispatch)
        self.assertIn('error', self.receipt()['modelCatalog'])

    def test_same_task_reuses_upload_and_verified_install(self):
        self.install()
        uploads = [c for c in self.calls if c[0] == 'ph-task' and 'upload' in c]
        self.assertEqual(self.client.run(self.args('doubao-install', run='run-456'))['action'][:7], '远端已装同名同')
        self.assertEqual(len([c for c in self.calls if c[0] == 'ph-task' and 'upload' in c]), len(uploads))
        other = self.receipt('run-456')['phases']['install']
        self.assertEqual((other['status'], other['reusedFrom']), ('installed', 'run-123'))
        # 强制重装时复用同 Task 已上传的同 hash ZIP，不再上传。
        self.responses.append((0, {'id': 'install-2'}))
        self.client.run(self.args('doubao-install', run='run-789', reinstall=True))
        self.assertEqual(len([c for c in self.calls if c[0] == 'ph-task' and 'upload' in c]), len(uploads))
        self.assertEqual(self.receipt('run-789')['uploads']['skill']['reusedFrom'], 'run-123')

    def test_install_not_reused_when_hash_differs(self):
        self.install()
        self.zip.write_bytes(b'other package')
        self.adapt['zipSha256'] = digest(self.zip)
        self.responses.append((0, {'id': 'install-2'}))
        result = self.client.run(self.args('doubao-install', run='run-456'))
        self.assertIn('next', result)
        self.assertEqual(self.receipt('run-456')['phases']['install']['status'], 'submitted')

    def test_collect_retry_only_after_confirmed_failure(self):
        self.generate()
        self.responses.append((0, {'id': 'collect-task', 'start_before': 1793784400.2}))
        self.client.run(self.args('doubao-collect'))
        with self.assertRaises(RuntimeError): self.client.run(self.args('doubao-collect', retry=True))
        self.responses.append((1, {'state': 'no_answer', 'data': {'code': 'read', 'lifecycle': {'final_at': '2026-11-04T09:26:46Z'}}}))
        self.client.run(self.args('doubao-watch', phase='collect'))
        collect = self.receipt()['phases']['collect']
        self.assertTrue(collect['notSent'])
        self.assertIn('没把消息发进豆包会话', collect['error'])
        self.responses.append((0, {'id': 'collect-2'}))
        self.client.run(self.args('doubao-collect', retry=True))
        receipt = self.receipt()
        self.assertEqual(receipt['attempts']['collect'][0]['key'], 'se-run-123-collect')
        self.assertRegex(receipt['phases']['collect']['key'], r'^se-run-123-collect-r\d{10}$')
        self.assertEqual(self.calls[-1][self.calls[-1].index('--key') + 1], receipt['phases']['collect']['key'])

    def test_quick_no_answer_needs_manual_confirmation(self):
        self.generate()
        self.responses.append((0, {'id': 'collect-task', 'start_before': 1793784400.2}))
        self.client.run(self.args('doubao-collect'))
        self.responses.append((1, {'state': 'no_answer', 'data': {'code': 'read', 'lifecycle': {'final_at': '2026-11-04T09:17:46Z'}}}))
        self.client.run(self.args('doubao-watch', phase='collect'))
        self.assertNotIn('notSent', self.receipt()['phases']['collect'])
        with self.assertRaises(RuntimeError): self.client.run(self.args('doubao-collect', retry=True))
        self.responses.append((0, {'id': 'collect-2'}))
        self.client.run(self.args('doubao-collect', retry=True, not_delivered=True))
        self.assertEqual(len(self.receipt()['attempts']['collect']), 1)

    def test_quarantined_conversation_reply_marks_not_sent(self):
        self.generate()
        self.responses.append((0, {'id': 'collect-task', 'start_before': 1793784400.2}))
        self.client.run(self.args('doubao-collect'))
        self.responses.append((1, {'state': 'failed', 'data': {'bridge_result': {'status': 'failed', 'error': 'conversation_quarantined', 'quarantine_reason': 'lease_lost', 'submitted': False}}}))
        self.client.run(self.args('doubao-watch', phase='collect'))
        collect = self.receipt()['phases']['collect']
        self.assertTrue(collect['notSent'])
        self.assertIn('lease_lost', collect['error'])

if __name__ == '__main__':
    unittest.main()
