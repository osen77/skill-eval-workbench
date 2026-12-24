import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router';
import { Button, Input, Textarea, Select } from '@protohub/ui';
import { Check, GitBranch, Sparkles, ArrowRight, MessageSquare, Scale, ChevronDown } from 'lucide-react';
import type { Run, State, Feedback, Proposal } from '../types';
import { statusLabel } from '../types';
import { markTallImage, newestFirst, useApi, useArtifactUrl, useMediaQuery } from '../api';
import { Modal, ErrorMessage, useAction } from '../components';
import { viewerFor } from './viewers';
import { JudgeResult, judgeScore } from './JudgePanel';
import { RunArtifactDialog } from './RunArtifactDialog';
import { BottomSheet } from './BottomSheet';

export function ProposalDialog({ state, run, close }: { state: State; run?: Run; close: () => void }) {
  const api = useApi(); const {busy, error, act} = useAction(); const [parent, setParent] = useState(state.baselineId); const [intent, setIntent] = useState(''); const [paths, setPaths] = useState<string[]>(['SKILL.md']); const [ai, setAi] = useState(false);
  const mobile = useMediaQuery('(max-width: 900px)');
  const files = useQuery({queryKey: ['revision-files', parent], queryFn: () => api<string[]>(`/revisions/${parent}/files`)});
  const caseId = run?.caseId ?? state.cases[0]?.id;
  const body = <>
    <p className="muted">这里只整理意图，不修改 skill。你批准后才会创建候选并重跑同一个案例。</p>
    <label className="field">在这个版本上修改<Select ariaLabel="修改的父版本" value={parent} onValueChange={v => {setParent(v); setPaths(['SKILL.md']);}} options={newestFirst(state.revisions).filter(v => v.hash).map(v => ({value: v.id, label: v.name}))}/></label>
    <label className="field">修改意图<Textarea value={intent} onChange={e => setIntent(e.target.value)} rows={4} placeholder="说明要解决的问题、保留什么，以及怎样判断改善。"/></label>
    <details className="file-scope"><summary>允许修改的文档（已选 {paths.length} 个）</summary><div>{files.data?.map(path => <label key={path}><input type="checkbox" checked={paths.includes(path)} onChange={e => setPaths(e.target.checked ? [...paths, path] : paths.filter(p => p !== path))}/>{path}</label>)}</div></details>
    <p className="field-note">重测范围：{state.cases.find(c => c.id === caseId)?.name}，1 次。原始目录不会被覆盖。</p>
    <ErrorMessage error={error}/><div className="modal-actions spread"><Button variant="ghost" onClick={() => setAi(true)}><Sparkles size={16}/>根据反馈起草</Button><Button disabled={!intent.trim() || !paths.length} loading={busy} onClick={() => act(() => api('/proposals', 'POST', {parentId: parent, runId: run?.id ?? '', caseId, intent, allowedFiles: paths}), close)}>保存待确认提案</Button></div>
    {ai && <div className="inline-confirm"><p>分析当前案例已记录的反馈和裁判评价，会消耗模型额度（上限 ${state.settings.budget}）。只读分析，不修改或生成 PPT。</p><Button loading={busy} onClick={() => act(() => api('/proposals/analyze', 'POST', {parentId: parent, runId: run?.id ?? '', caseId, confirmed: true}), close)}>确认并起草</Button><Button variant="ghost" onClick={() => setAi(false)}>取消</Button></div>}
  </>;
  return mobile ? <BottomSheet open title="准备下一轮修改" initialDetent="full" onClose={close}><div className="ios-sheet-scroll">{body}</div></BottomSheet> : <Modal title="准备下一轮修改" onClose={close}>{body}</Modal>;
}
export function IterationPage({ state, projectName, onSwitchProject }: { state: State; projectName?: string; onSwitchProject?: () => void }) {
  const [create, setCreate] = useState(false); const [approve, setApprove] = useState<Proposal | null>(null); const [convert, setConvert] = useState<Feedback | null>(null);
  const api = useApi(); const url = useArtifactUrl(); const {busy, error, act} = useAction(); const navigate = useNavigate();
  const [opened, setOpened] = useState<{runId: string; page: number} | null>(null); const openRun = (runId?: string, page = 1) => { if (!runId) return; setShowDetail(false); setOpened({runId, page}); };
  const runById = useMemo(() => new Map(state.runs.map(r => [r.id, r])), [state.runs]);
  const caseById = useMemo(() => new Map(state.cases.map(c => [c.id, c])), [state.cases]);
  const revisionById = useMemo(() => new Map(state.revisions.map(v => [v.id, v])), [state.revisions]);
  const judgeById = useMemo(() => new Map(state.judges.map(j => [j.id, j])), [state.judges]);
  const evaluations = useMemo(() => state.evaluations.slice().sort((a, b) => b.createdAt.localeCompare(a.createdAt)), [state.evaluations]);
  const issues = useMemo(() => state.feedback.filter(f => f.kind === 'issue').sort((a,b) => Number(a.status === 'converted') - Number(b.status === 'converted') || b.createdAt.localeCompare(a.createdAt)), [state.feedback]);
  const proposals = useMemo(() => state.proposals.slice().sort((a,b) => Number(b.status === 'pending') - Number(a.status === 'pending') || b.createdAt.localeCompare(a.createdAt)), [state.proposals]);
  const [tab, setTab] = useState<'proposals' | 'issues' | 'judge'>(() => state.proposals.length ? 'proposals' : state.feedback.some(f => f.kind === 'issue') ? 'issues' : state.evaluations.length ? 'judge' : 'proposals');
  const [selected, setSelected] = useState(''); const [showDetail, setShowDetail] = useState(false);
  const compact = useMediaQuery('(max-width: 900px)');
  const p = proposals.find(p => p.id === selected) ?? proposals[0]; const f = issues.find(f => f.id === selected) ?? issues[0]; const ev = evaluations.find(e => e.id === selected) ?? evaluations[0];
  const runLabel = (runId?: string) => (runId && runById.get(runId)?.label) || '运行未记录';
  const rows = useMemo(
    () =>
      tab === 'judge'
        ? evaluations.map(e => { const run = runById.get(e.runId); return { id: e.id, title: run?.label ?? '运行未记录', status: judgeScore(e) || (statusLabel[e.status] ?? e.status), context: [run ? caseById.get(run.caseId)?.name : undefined, e.model].filter(Boolean).join(' · '), date: e.createdAt }; })
        : tab === 'proposals'
        ? proposals.map(p => ({ id: p.id, title: p.intent || '正在整理修改提案…', status: statusLabel[p.status] ?? p.status, context: revisionById.get(p.parentId)?.name || '版本未记录', date: p.createdAt }))
        : issues.map(f => ({ id: f.id, title: f.text, status: f.status === 'converted' ? '已加入用例' : '待复现', context: [f.author, caseById.get(f.caseId)?.name || '案例未记录'].filter(Boolean).join(' · '), date: f.createdAt })),
    [tab, evaluations, proposals, issues, runById, caseById, revisionById],
  );
  const activeId = tab === 'judge' ? ev?.id : tab === 'proposals' ? p?.id : f?.id;
  const detail = tab === 'judge' ? ev && (<article className="issue-card judge-card" key={ev.id}><Evidence state={state} runId={ev.runId} label="评价对象"/><JudgeResult evaluation={ev} judgeName={judgeById.get(ev.judgeId)?.name} latest onPage={n => openRun(ev.runId, n)}/><Button variant="outline" onClick={() => openRun(ev.runId)}>在 PPT 详情中查看</Button></article>) : tab === 'proposals' ? p && (<article className="proposal-card" key={p.id}><div className="proposal-top"><span className={`badge ${p.status === 'pending' ? 'pending' : ''}`}>{statusLabel[p.status] ?? p.status}</span><span>{revisionById.get(p.parentId)?.name}</span><time>{new Date(p.createdAt).toLocaleDateString('zh-CN')}</time></div><h3>{p.intent || '正在读取反馈和版本文档…'}</h3>{p.error && <ErrorMessage error={p.error}/>}<Evidence state={state} runId={p.runId || latestRun(state, p.parentId, p.caseId)} label="修改前"/><Evidence state={state} runId={p.candidateId && latestRun(state, p.candidateId, p.caseId)} label="修改后"/>{!!p.basis?.length && <section className="proposal-basis"><h4>依据</h4><ul>{p.basis.map((b, k) => <li key={k}><div><span className="badge">{b.source === 'judge' ? '裁判' : '人工反馈'}</span><span>{runLabel(b.runId)}</span>{b.pages?.map(n => <button key={n} onClick={() => openRun(b.runId, n)} aria-label={`查看第 ${n} 页`}>p{n}</button>)}</div><p>{b.text}</p></li>)}</ul></section>}<details><summary>评价条件与修改范围</summary><p>文件：{p.allowedFiles.join('、') || '等待分析结果'}</p><p>案例：{caseById.get(p.caseId)?.name}</p><p className="prewrap">{p.criteria}</p><p>父版本：{p.parentHash.slice(0, 16)}<br/>模型：{p.model}</p></details>{p.changes?.map(c => <details key={c.path}><summary>{c.path} · 查看修改前后</summary><div className="diff-grid"><div><span>原版本</span><pre>{c.before ?? '原内容未记录'}</pre></div><div><span>候选版本</span><pre>{c.content}</pre></div></div></details>)}<div className="proposal-actions">{['analyzing', 'applying'].includes(p.status) && <Button className="owner-only" variant="ghost" loading={busy} onClick={() => act(() => api(`/jobs/${p.id}/cancel`, 'POST', {}))}>取消任务</Button>}{p.status === 'pending' && <><Button className="owner-only" variant="ghost" loading={busy} onClick={() => act(() => api(`/proposals/${p.id}/reject`, 'POST', {}))}>暂不修改</Button><Button className="owner-only" onClick={() => setApprove(p)}>批准并重跑<ArrowRight size={15}/></Button></>}{p.candidateId && <Button className="owner-only" variant="outline" loading={busy} onClick={() => act(() => api('/baseline', 'POST', {revisionId: p.candidateId}))}><Check size={16}/>{state.baselineId === p.candidateId ? '当前基准' : '采用为平台基准'}</Button>}</div></article>) : f && (<article className="issue-card" key={f.id}><div className="proposal-top"><span className="badge">{f.status === 'converted' ? '已加入用例' : '待复现'}</span>{f.author && <span>{f.author}</span>}<time>{new Date(f.createdAt).toLocaleDateString('zh-CN')}</time></div><h3>{f.text}</h3><Evidence state={state} runId={f.rightId} page={f.rightPage} label="关联产物"/><details><summary>期望与附件</summary><p>{f.expected || '尚未补充期望'}</p>{f.attachments.map(a => <a className="attachment-link" key={a.id} href={url(a.id, true)}>{a.name}</a>)}</details>{f.status !== 'converted' && <Button className="owner-only" variant="outline" onClick={() => setConvert(f)}>补充输入并加入用例</Button>}</article>);
  const iterTabs = [{id:'proposals',name:'修改提案',short:'提案',count:proposals.length},{id:'issues',name:'待复现问题',short:'问题',count:issues.length},{id:'judge',name:'裁判评价',short:'裁判',count:evaluations.length}] as const;
  return <div className="iteration-workspace">
    <header className="lt-bar page-header-bar">
      <div className="page-header-top">
        <div className="page-title-stack">
          {projectName && <button type="button" className="mobile-page-project" onClick={onSwitchProject}>{projectName}<ChevronDown size={12}/></button>}
          <h1>改进</h1>
        </div>
        <div className="page-segmented desktop-seg" role="tablist" aria-label="反馈类型">
          {iterTabs.map(item=><button key={item.id} type="button" role="tab" id={`tab-${item.id}`} aria-controls="iteration-records" aria-selected={tab===item.id} onClick={()=>{setTab(item.id);setSelected('');setShowDetail(false);}}><span>{item.name}</span><em>{item.count}</em></button>)}
        </div>
        <div className="page-header-actions">
          <Button className="owner-only page-action-primary" onClick={() => setCreate(true)}><Sparkles size={15}/><span className="desktop-label">准备修改提案</span><span className="mobile-label">新提案</span></Button>
        </div>
      </div>
      <div className="page-segmented mobile-seg" role="tablist" aria-label="反馈类型">
        {iterTabs.map(item=><button key={item.id} type="button" role="tab" aria-controls="iteration-records" aria-selected={tab===item.id} onClick={()=>{setTab(item.id);setSelected('');setShowDetail(false);}}><span>{item.short}</span><em>{item.count}</em></button>)}
      </div>
    </header>
    <ErrorMessage error={error}/>
    <div id="iteration-records" role="tabpanel" aria-labelledby={`tab-${tab}`}>
      {rows.length ? <div className="iteration-split"><nav className="iteration-record-list" aria-label={tab==='judge'?'裁判评价记录':tab==='proposals'?'修改提案记录':'待复现问题记录'}>{rows.map(row=><button key={row.id} className={`iteration-record ${activeId===row.id?'active':''}`} aria-current={activeId===row.id?'true':undefined} onClick={()=>{setSelected(row.id);setShowDetail(true);}}><span className="iteration-record-status">{row.status}<time>{new Date(row.date).toLocaleDateString('zh-CN')}</time></span><strong>{row.title}</strong><span className="iteration-record-context">{row.context}</span></button>)}</nav>{!compact&&<div className="iteration-detail">{detail}</div>}</div> : <div className="iteration-empty">{tab==='judge'?<Scale size={28}/>:tab==='proposals'?<GitBranch size={28}/>:<MessageSquare size={28}/>}<h2>{tab==='judge'?'裁判还没评过 PPT':tab==='proposals'?'还没有修改提案':'没有待复现的问题'}</h2><p>{tab==='judge'?'在 PPT 详情顶部点「裁判」发起评价。':tab==='proposals'?'在对比中留下评价，再整理下一轮修改。':'从产物评价中记录问题，在这里补充输入。'}</p></div>}
    </div>
    {compact&&showDetail&&detail&&<BottomSheet open title={tab==='judge'?'裁判评价':tab==='proposals'?'修改提案':'问题详情'} initialDetent="full" onClose={()=>setShowDetail(false)}><div className="ios-sheet-scroll"><div className="iteration-detail">{detail}</div></div></BottomSheet>}
    {create && <ProposalDialog state={state} close={() => setCreate(false)}/>}
    {approve && (() => { const approveBody = <><p className="prewrap">{approve.intent}</p><div className="notice">{approve.executor === 'doubao' ? '将调用本机模型创建候选并准备豆包版本包。完成后让 Claude Code 通过 /skill-eval 派发，上传范围与豆包费用在派发时确认。此按钮不直接向豆包发送。' : `将创建候选、重新生成飞书 PPT，并自动评价。修改、生成、评价分别消耗模型额度，每步上限 $${state.settings.budget}，另可能产生生图费用。`} 原 skill 不覆盖。</div>{!state.settings.generationEnabled && <p className="pause-note">真实生成和 skill 修改仍暂停，请先到「设置」明确恢复。</p>}<ErrorMessage error={error}/><div className="modal-actions"><Button variant="ghost" onClick={() => setApprove(null)}>取消</Button><Button loading={busy} disabled={!state.settings.generationEnabled} onClick={() => act(() => api(`/proposals/${approve.id}/approve`, 'POST', {confirmed: true}), () => setApprove(null))}>确认费用，批准并重跑</Button></div></>; return compact ? <BottomSheet open title="批准修改并重跑" initialDetent="tall" onClose={() => setApprove(null)}><div className="ios-sheet-scroll">{approveBody}</div></BottomSheet> : <Modal title="批准修改并重跑" onClose={() => setApprove(null)}>{approveBody}</Modal>; })()}
    {convert && <ConvertIssue issue={convert} close={() => setConvert(null)}/>}
    {opened && (() => {const run = runById.get(opened.runId); return run && <RunArtifactDialog key={run.id + opened.page} run={run} state={state} initialIndex={Math.max(0, Math.min((run.pages?.length ?? 1) - 1, opened.page - 1))} initialJudge close={() => setOpened(null)} compare={(l, r) => navigate('/compare?' + new URLSearchParams({ case: l.caseId, left: l.id, right: r.id }))}/>;})()}
  </div>;
}

const latestRun = (state: State, revisionId: string, caseId: string) => state.runs.filter(r => r.revisionId === revisionId && r.caseId === caseId && r.pages?.length).at(-1)?.id;
// 提案和问题都先摆出相关产物，文字说明退后。
function Evidence({ state, runId, page, label }: { state: State; runId?: string; page?: number; label: string }) {
  const url = useArtifactUrl(); const navigate = useNavigate(); const viewer = viewerFor(state);
  const run = runId ? state.runs.find(r => r.id === runId) : undefined;
  const all = run && viewer ? viewer.units(run) : [];
  const units = page ? all.filter(u => u.number === page) : all.slice(0, 4);
  if (!run || !units.length) return null;
  return <button className={`evidence ${page ? 'single' : ''}`} onClick={() => navigate(`/?case=${encodeURIComponent(run.caseId)}`)} title="在看片台查看">
    <span>{label} · {run.label}{page ? ` · 第 ${page} ${viewer!.unit}` : ''}</span>
    <div>{units.map(u => u.artifactId ? <img key={u.number} src={url(u.artifactId)} alt="" loading="lazy" decoding="async" onLoad={markTallImage}/> : <span key={u.number} className="lt-missing">无截图</span>)}</div>
  </button>;
}

function ConvertIssue({ issue, close }: { issue: Feedback; close: () => void }) {
  const api = useApi(); const {busy, error, act} = useAction(); const [name, setName] = useState(''); const [prompt, setPrompt] = useState('');
  const mobile = useMediaQuery('(max-width: 900px)');
  const body = <><p className="muted">{issue.text}</p><label className="field">用例名称<Input value={name} onChange={e => setName(e.target.value)}/></label><label className="field">能复现问题的完整输入<Textarea value={prompt} onChange={e => setPrompt(e.target.value)} rows={5}/></label><p className="field-note">只创建用例，不自动生成或修改。</p><ErrorMessage error={error}/><div className="modal-actions"><Button variant="ghost" onClick={close}>取消</Button><Button disabled={!name.trim() || !prompt.trim()} loading={busy} onClick={() => act(() => api(`/feedback/${issue.id}/case`, 'POST', {name, prompt}), close)}>确认加入用例</Button></div></>;
  return mobile ? <BottomSheet open title="把问题加入测试用例" initialDetent="full" onClose={close}><div className="ios-sheet-scroll">{body}</div></BottomSheet> : <Modal title="把问题加入测试用例" onClose={close}>{body}</Modal>;
}
