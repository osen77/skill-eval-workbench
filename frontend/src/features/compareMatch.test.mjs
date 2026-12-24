// 对比页切换用例时左右配对的回归测试：node --test（Node 22 直接加载 .ts）。
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { matchSides } from './compareMatch.ts';

const run = (id, label, extra = {}) => ({ id, caseId: id.split('-')[0], label, revisionId: 'v1', environment: 'env', model: 'm', createdAt: '2026-11-13T08:15:06Z', ...extra });
const labels = ([l, r]) => [l?.label, r?.label];

// PPT 裁判校准：每个用例两次导入，快照、环境、模型、时间都相同，只有名称不同。
const d02 = [run('d02-b', 'D02 B K04'), run('d02-a', 'D02 A K03')];
const d03 = [run('d03-b', 'D03 B K06'), run('d03-a', 'D03 A K05')];

test('同一批导入只靠名称区分时，左 A 右 B 切换后仍是左 A 右 B', () => {
  assert.deepEqual(labels(matchSides(d03, d02, [d02[1], d02[0]])), ['D03 A K05', 'D03 B K06']);
});
test('左 B 右 A 也不换位', () => {
  assert.deepEqual(labels(matchSides(d03, d02, [d02[0], d02[1]])), ['D03 B K06', 'D03 A K05']);
});
test('名称也区分不了时，保持原来的新旧先后', () => {
  const src = [run('x-new', '新'), run('x-old', '旧')]; const dst = [run('y-1', '甲'), run('y-2', '乙')];
  assert.deepEqual(labels(matchSides(dst, src, [src[1], src[0]])), ['乙', '甲']);
  assert.deepEqual(labels(matchSides(dst, src, [src[0], src[1]])), ['甲', '乙']);
});
test('同快照的本机运行和豆包回填，按名称精确对上', () => {
  const v5 = run('a-v5', 'bold 收敛版 5', { revisionId: 'v5' }); const raw = run('a-raw', '1.0.48 原版', { revisionId: 'v0' });
  const dst = [run('b-dou', '豆包 lite · 1.0.48', { revisionId: 'v0', environment: 'doubao' }), run('b-v5', 'bold 收敛版 5', { revisionId: 'v5' }), run('b-raw', '1.0.48 原版', { revisionId: 'v0' })];
  assert.deepEqual(labels(matchSides(dst, [v5, raw], [v5, raw])), ['bold 收敛版 5', '1.0.48 原版']);
  assert.deepEqual(labels(matchSides(dst, [v5, raw], [raw, v5])), ['1.0.48 原版', 'bold 收敛版 5']);
});
test('一侧在新用例里没有对应版本时返回空，另一侧照常对上，两侧不重复', () => {
  const only = run('a-x', 'minimal', { revisionId: 'vx' }); const v5 = run('a-v5', 'bold 收敛版 5', { revisionId: 'v5' });
  const dst = [run('b-v5', 'bold 收敛版 5', { revisionId: 'v5' })];
  assert.deepEqual(labels(matchSides(dst, [v5, only], [only, v5])), [undefined, 'bold 收敛版 5']);
});
