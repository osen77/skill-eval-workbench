import type { Run } from '../types';

// 对比页切换用例时，给左右两侧在新用例里找对应的运行。纯函数，不依赖 React，测试见 compareMatch.test.mjs。
//
// 两侧一起配对，按以下顺序比较候选组合：
// 1. 版本相关度：同快照同名 > 同快照同环境同模型 > 同快照 > 同名；完全不相关的不选。
// 2. 名称共有的词：「D02 A K03」配「D03 A K05」而不是「D03 B K06」。导入的同一批产物快照、环境都一样，只能靠名称区分。
// 3. 左右先后：原来左侧比右侧旧，新用例里也让左侧是较旧的那次，左右不换位。
// 4. 都一样时取较新的。
// 两侧不会落到同一次运行；某一侧找不到就返回 undefined，由调用方显示默认值。
type Tier = (r: Run, f: Run) => boolean;
const tiers: Tier[] = [
  (r, f) => r.revisionId === f.revisionId && r.label === f.label,
  (r, f) => r.revisionId === f.revisionId && r.environment === f.environment && r.model === f.model,
  (r, f) => r.revisionId === f.revisionId,
  (r, f) => r.label === f.label,
];
const tierScore = (r: Run, f: Run) => { const i = tiers.findIndex(t => t(r, f)); return i < 0 ? 0 : tiers.length - i; };
const words = (label: string) => new Set(label.toLowerCase().split(/[\s·|/_\-–—,，、:：()（）[\]【】]+/).filter(Boolean));
const shared = (a: string, b: string) => { const wb = words(b); let n = 0; for (const w of words(a)) if (wb.has(w)) n++; return n; };
const better = (a: number[], b: number[]) => { for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return a[i] > b[i]; return false; };

// runs：新用例里可选的运行；source：原用例的运行；两者都按新到旧排好（位置越大越旧）。from：原来左右两侧的运行。
export function matchSides(runs: Run[], source: Run[], from: [Run | undefined, Run | undefined]): [Run | undefined, Run | undefined] {
  const [fl, fr] = from;
  const index = new Map(runs.map((r, i) => [r.id, i]));
  const options = (f: Run | undefined) => f ? [undefined, ...runs.filter(r => tierScore(r, f) > 0)] : [undefined];
  // 原来左侧是否比右侧旧。
  const at = (id: string) => source.findIndex(r => r.id === id);
  const before = fl && fr && at(fl.id) >= 0 && at(fr.id) >= 0 ? at(fl.id) > at(fr.id) : undefined;
  let best: [Run | undefined, Run | undefined] = [undefined, undefined]; let bestScore: number[] = [];
  for (const l of options(fl)) for (const r of options(fr)) {
    if (l && r && l.id === r.id) continue;
    const tier = (l && fl ? tierScore(l, fl) : 0) + (r && fr ? tierScore(r, fr) : 0);
    const name = (l && fl ? shared(l.label, fl.label) : 0) + (r && fr ? shared(r.label, fr.label) : 0);
    const order = l && r && before !== undefined && (index.get(l.id)! > index.get(r.id)!) === before ? 1 : 0;
    const newer = -((l ? index.get(l.id)! : runs.length) + (r ? index.get(r.id)! : runs.length));
    const score = [tier, name, order, newer];
    if (!bestScore.length || better(score, bestScore)) { best = [l, r]; bestScore = score; }
  }
  return best;
}
