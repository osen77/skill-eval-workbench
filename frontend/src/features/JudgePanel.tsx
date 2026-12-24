import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button } from '@protohub/ui';
import { Sparkles, ExternalLink } from 'lucide-react';
import { useApi, formatCreatedAt } from '../api';
import { ErrorMessage, Modal, useAction } from '../components';
import type { Evaluation, Run, State } from '../types';
import { statusLabel } from '../types';
import { durationLabel } from './RunArtifactDialog';

// ProtoHub 按 /files/<ux-workspace 起的路径> 打开文件；report 字段已是 /ux-workspace/ 开头。
const protoHub = import.meta.env.VITE_PROTOHUB_FILES_URL || '/files';

type Item = { dim?: string; pages?: number[]; sev?: string; tag?: string; text: string };
type Detail = { judgement?: { decks?: { issues?: Item[]; highlights?: Item[] }[] }; steps: { tool: string; target: string }[]; durationMs?: number; inputTokens?: number; outputTokens?: number };

const agentLabel: Record<string, string> = { 'claude-code': 'Claude Code', codex: 'Codex', doubao: '豆包', other: '外部 Agent' };
const toolLabel: Record<string, string> = { Read: '读取', WebSearch: '搜索', WebFetch: '打开网页', Glob: '查找文件', Grep: '搜索文件', Skill: '加载 skill', Bash: '执行' };
const sevOrder: Record<string, number> = { 高: 0, 中: 1, 低: 2 };
/** 平台约定的裁判按 4 分制显示，其他裁判按 100 分制。 */
export const judgeScore = (e: Evaluation) => e.score == null ? '' : e.report || e.reason?.startsWith('表达 ') ? `${(e.score * 4).toFixed(2)} / 4` : `${Math.round(e.score * 100)} / 100`;
const tokens = (n?: number) => n == null ? '' : n >= 10000 ? `${(n / 10000).toFixed(1)} 万` : String(n);

/** 一次运行的裁判评价：发起评价、结论、问题与亮点、执行过程。对比页和运行详情共用。 */
export function JudgePanel({ state, run, onPage }: { state: State; run: Run; onPage?: (page: number) => void }) {
  const api = useApi(); const { busy, error, act } = useAction(); const [confirm, setConfirm] = useState(false);
  const evaluations = state.evaluations.filter(e => e.runId === run.id).slice().reverse();
  return <>
    {evaluations.length === 0 ? <div className="quiet-empty"><Sparkles size={23}/><p>{state.settings.judgeId ? '裁判还未运行' : '请先在设置中选择裁判 skill'}</p><span>按裁判 skill 检查已有产物，<br/>不会重新生成 PPT。</span></div>
      : evaluations.map((e, i) => <JudgeResult key={e.id} collapsible evaluation={e} judgeName={state.judges.find(j => j.id === e.judgeId)?.name} latest={i === 0} onPage={onPage}/>)}
    <Button className="owner-only server-model judge-run" variant="ghost" disabled={!state.settings.judgeId} onClick={() => setConfirm(true)}><Sparkles size={15}/>{evaluations.length ? '再评一次' : '发起裁判评价'}</Button>
    {confirm && <Modal title="评价已有产物" onClose={() => setConfirm(false)}><p>裁判会读取 <strong>{run.label}</strong> 的 PPTX 和页图，使用已选裁判 skill。</p><div className="notice">会消耗模型额度，单次模型预算 ${state.settings.budget}。不重新生成或修改 PPT，也不改 skill。</div><ErrorMessage error={error}/><div className="modal-actions"><Button variant="ghost" onClick={() => setConfirm(false)}>取消</Button><Button loading={busy} onClick={() => act(() => api('/evaluations', 'POST', {runId: run.id, confirmed: true}), () => setConfirm(false))}>确认并评价</Button></div></Modal>}
  </>;
}

export function JudgeResult({ evaluation: e, judgeName, latest, collapsible, onPage }: { evaluation: Evaluation; judgeName?: string; latest: boolean; collapsible?: boolean; onPage?: (page: number) => void }) {
  const api = useApi(); const { busy, act } = useAction();
  const running = e.status === 'running';
  const detail = useQuery({ queryKey: ['evaluation-detail', e.id, e.status], queryFn: () => api<Detail>(`/evaluations/${e.id}/detail`), refetchInterval: running ? 5000 : false });
  const deck = detail.data?.judgement?.decks?.[0];
  const issues = (deck?.issues ?? []).slice().sort((a, b) => (sevOrder[a.sev ?? ''] ?? 3) - (sevOrder[b.sev ?? ''] ?? 3));
  const highlights = deck?.highlights ?? [];
  const steps = detail.data?.steps ?? [];
  const score = judgeScore(e);
  const usage = [steps.length ? `${steps.length} 步` : '', detail.data?.durationMs ? durationLabel(detail.data.durationMs) : '', detail.data?.inputTokens ? `${tokens(detail.data.inputTokens)} / ${tokens(detail.data.outputTokens)} token` : ''].filter(Boolean).join(' · ');
  const pages = (item: Item) => item.pages?.length ? <span className="judge-pages">{item.pages.map(p => onPage ? <button key={p} onClick={() => onPage(p)} aria-label={`查看第 ${p} 页`}>p{p}</button> : <span key={p}>p{p}</span>)}</span> : null;
  const head = <><strong>{judgeName ?? statusLabel[e.status] ?? e.status}</strong>{collapsible && <time dateTime={e.createdAt} title={new Date(e.createdAt).toLocaleString('zh-CN')}>{formatCreatedAt(e.createdAt)}</time>}<span>{score || (judgeName ? statusLabel[e.status] ?? e.status : '暂无分数')}</span></>;
  const body = <>
    <p>{e.reason || e.error || (e.status === 'awaiting' ? `等待${e.createdBy ?? ''}用自己的 Agent 评完交卷` : '正在检查产物…')}</p>
    {running && <Button className="owner-only" variant="ghost" loading={busy} onClick={() => act(() => api(`/jobs/${e.id}/cancel`, 'POST', {}))}>取消评价</Button>}
    {(issues.length > 0 || highlights.length > 0) && <details className="judge-section" open={latest}><summary>问题 {issues.length} · 亮点 {highlights.length}</summary>
      <ul className="judge-items">{issues.map((it, k) => <li key={k}><div className="judge-item-head"><span className={`judge-sev sev-${sevOrder[it.sev ?? ''] ?? 3}`}>{it.sev}</span><strong>{it.tag}</strong>{pages(it)}</div><p>{it.text}</p></li>)}</ul>
      {highlights.length > 0 && <ul className="judge-items">{highlights.map((it, k) => <li key={k}><div className="judge-item-head"><span className="judge-sev sev-good">亮点</span>{pages(it)}</div><p>{it.text}</p></li>)}</ul>}
    </details>}
    {steps.length > 0 && <details className="judge-section"><summary>执行过程{usage && <span>{usage}</span>}</summary>
      <ol className="judge-steps">{steps.map((s, k) => <li key={k}><div><span>{toolLabel[s.tool] ?? s.tool}</span><code title={s.target}>{s.target}</code></div></li>)}</ol>
    </details>}
    <div className="judge-meta"><small>{[e.agent && agentLabel[e.agent], e.model, e.createdBy].filter(Boolean).join(' · ')}{e.judgeHash && ` · 快照 ${e.judgeHash.slice(0, 8)}`}</small>{e.report && <a href={protoHub + e.report} target="_blank" rel="noreferrer">报告<ExternalLink size={13}/></a>}</div>
  </>;
  return collapsible ? <details className="judge-result collapsible" open={latest}><summary>{head}</summary>{body}</details> : <article className="judge-result"><div>{head}</div>{body}</article>;
}
