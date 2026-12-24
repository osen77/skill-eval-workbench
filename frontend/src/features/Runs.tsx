import { useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { Button, Popover, PopoverTrigger, PopoverContent } from '@protohub/ui';
import { Plus, GitBranch, CircleAlert, ChevronDown } from 'lucide-react';
import type { Evaluation, Run, State } from '../types';
import { statusLabel } from '../types';
import { markTallImage, newestFirst, useArtifactUrl, useProgressiveCount } from '../api';
import { RegisterDialog } from './Settings';
import { VersionDiffDialog } from './VersionDiff';
import { viewerFor } from './viewers';
import { RunArtifactDialog, statusTone } from './RunArtifactDialog';
import { judgeScore } from './JudgePanel';

// 失败原因只取第一句：优先运行错误，其次失败阶段的错误，都没有就写状态。
const firstSentence = (run: Run) => {
  const text = run.error || Object.values(run.phases ?? {}).find(p => p.error)?.error || statusLabel[run.status] || run.status;
  return text.split(/(?<=[。！？.!?])\s|\n/)[0].trim();
};

// 版本页：每个版本一行，右侧是成功运行的首页封面（逐页内容留给看片台），失败只在名称下记个数；点封面打开同一个产物预览弹窗。
export function RunsPage({ state, projectName, onSwitchProject }: { state: State; projectName?: string; onSwitchProject?: () => void }) {
  const [detail, setDetail] = useState(''); const [register, setRegister] = useState(false); const [diff, setDiff] = useState(false); const [opened, setOpened] = useState('');
  const url = useArtifactUrl(); const navigate = useNavigate(); const viewer = viewerFor(state);
  const [params, setParams] = useSearchParams(); const judge = params.get('kind') === 'judge';

  const runById = useMemo(() => new Map(state.runs.map(r => [r.id, r])), [state.runs]);
  const openedRun = opened ? runById.get(opened) : undefined;

  const sortedRevisions = useMemo(() => newestFirst(state.revisions), [state.revisions]);
  const sortedJudges = useMemo(() => newestFirst(state.judges), [state.judges]);

  const runsByRevision = useMemo(() => {
    const map = new Map<string, Run[]>();
    for (const r of newestFirst(state.runs)) {
      const list = map.get(r.revisionId);
      if (list) list.push(r); else map.set(r.revisionId, [r]);
    }
    return map;
  }, [state.runs]);

  const evalsByJudge = useMemo(() => {
    const map = new Map<string, Evaluation[]>();
    for (const e of newestFirst(state.evaluations)) {
      const list = map.get(e.judgeId);
      if (list) list.push(e); else map.set(e.judgeId, [e]);
    }
    return map;
  }, [state.evaluations]);

  const activeListLen = judge ? sortedJudges.length : sortedRevisions.length;
  const { visibleCount, hasMore, sentinelRef } = useProgressiveCount(activeListLen, 10, 12, judge ? 'judge' : 'skill');
  const visibleJudges = useMemo(() => sortedJudges.slice(0, visibleCount), [sortedJudges, visibleCount]);
  const visibleRevisions = useMemo(() => sortedRevisions.slice(0, visibleCount), [sortedRevisions, visibleCount]);

  return <div className="versions-page">
    <header className="lt-bar page-header-bar">
      <div className="page-header-top">
        <div className="page-title-stack">
          {projectName && <button type="button" className="mobile-page-project" onClick={onSwitchProject}>{projectName}<ChevronDown size={12}/></button>}
          <h1>版本</h1>
        </div>
        <div className="page-segmented desktop-seg" role="tablist" aria-label="skill 类型">
          {([['skill', '被测 skill', state.revisions.length], ['judge', '裁判 skill', state.judges.length]] as const).map(([id, name, count]) => (
            <button key={id} type="button" role="tab" aria-selected={(id === 'judge') === judge} onClick={() => setParams(id === 'judge' ? {kind: 'judge'} : {}, {replace: true})}>
              <span>{name}</span><em>{count}</em>
            </button>
          ))}
        </div>
        <div className="page-header-actions">
          <Button variant="ghost" className="page-action-btn" onClick={() => setDiff(true)}><GitBranch size={15}/><span className="desktop-label">对比两个版本</span><span className="mobile-label">对比</span></Button>
          <Button className="owner-only page-action-primary" onClick={() => setRegister(true)}><Plus size={15}/><span className="desktop-label">{judge ? '登记裁判' : '登记版本'}</span><span className="mobile-label">登记</span></Button>
        </div>
      </div>
      <div className="page-segmented mobile-seg" role="tablist" aria-label="skill 类型">
        {([['skill', '被测 skill', state.revisions.length], ['judge', '裁判 skill', state.judges.length]] as const).map(([id, name, count]) => (
          <button key={id} type="button" role="tab" aria-selected={(id === 'judge') === judge} onClick={() => setParams(id === 'judge' ? {kind: 'judge'} : {}, {replace: true})}>
            <span>{name}</span><em>{count}</em>
          </button>
        ))}
      </div>
    </header>
    {judge ? <div className="version-list">{visibleJudges.map(j => {
      const evaluations = evalsByJudge.get(j.id) ?? [];
      const covers = evaluations.flatMap(e => { const run = runById.get(e.runId); const cover = run && viewer?.units(run)[0]?.artifactId; return run && cover ? [{ e, run, cover }] : []; });
      return <article className="version-row" key={j.id}>
        <div className="version-label">
          <button className="lt-name" onClick={() => setDetail(j.id)} title="查看这个裁判版本的文件">
            <b>{j.name}</b>
            <span>{new Date(j.createdAt).toLocaleDateString('zh-CN')} · {evaluations.length} 次评价</span>
            {state.settings.judgeId === j.id && <span className="lt-overall">当前裁判</span>}
          </button>
        </div>
        {covers.length ? <div className="version-runs">{covers.map(({ e, run, cover }) => <button key={e.id} className="version-run" onClick={() => setOpened(run.id)} aria-label={`预览 ${run.label} 的产物`}>
          <img src={url(cover)} alt="" loading="lazy" decoding="async" onLoad={markTallImage}/>
          <span>{run.label} · {judgeScore(e) || statusLabel[e.status] || e.status}</span>
        </button>)}</div> : <p className="lt-none">还没有评价</p>}
      </article>;
    })}{hasMore && <div ref={sentinelRef} className="lt-load-sentinel" aria-hidden="true"/>}</div> : <div className="version-list">{visibleRevisions.map(v => {
      const runs = runsByRevision.get(v.id) ?? [];
      const baseline = state.baselineId === v.id;
      const failed = runs.filter(r => statusTone(r.status) === 'danger');
      const covers = runs.flatMap(run => { const cover = viewer?.units(run)[0]?.artifactId; return cover && statusTone(run.status) !== 'danger' ? [{ run, cover }] : []; });
      return <article className="version-row" key={v.id}>
        <div className="version-label">
          <button className="lt-name" onClick={() => setDetail(v.id)} title="查看这个版本的文件">
            <b>{v.name}</b>
            <span>{v.hash ? new Date(v.createdAt).toLocaleDateString('zh-CN') : '历史导入'} · {runs.length} 次运行</span>
            {baseline && <span className="lt-overall">当前基准</span>}
          </button>
          {failed.length > 0 && <Popover><PopoverTrigger><button className="version-fails" aria-label={`${failed.length} 次运行失败，查看原因`}><CircleAlert size={13}/>{failed.length}</button></PopoverTrigger><PopoverContent className="fail-list" align="start">
            {failed.map(run => <button key={run.id} onClick={() => setOpened(run.id)}>
              <span>{run.model || '模型未知'} · {new Date(run.createdAt).toLocaleString('zh-CN', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })}</span>
              <p>{firstSentence(run)}</p>
            </button>)}
          </PopoverContent></Popover>}
        </div>
        {covers.length ? <div className="version-runs">{covers.map(({ run, cover }) => <button key={run.id} className="version-run" onClick={() => setOpened(run.id)} aria-label={`预览 ${run.model || '模型未知'} 的运行产物`}>
          <img src={url(cover)} alt="" loading="lazy" decoding="async" onLoad={markTallImage}/>
          <span>{run.model || '模型未知'} · {new Date(run.createdAt).toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })}</span>
        </button>)}</div> : <p className="lt-none">{!v.hash ? '原运行快照未恢复' : runs.length ? '没有可预览的产物' : '还没有运行'}</p>}
      </article>;
    })}{hasMore && <div ref={sentinelRef} className="lt-load-sentinel" aria-hidden="true"/>}</div>}
    {detail && <VersionDiffDialog state={state} judge={judge} detailId={detail} close={() => setDetail('')}/>}
    {diff && <VersionDiffDialog state={state} judge={judge} close={() => setDiff(false)}/>}
    {openedRun && <RunArtifactDialog key={openedRun.id} run={openedRun} state={state} close={() => setOpened('')} compare={(l, r) => navigate('/compare?' + new URLSearchParams({ case: l.caseId, left: l.id, right: r.id }))}/>}
    {register && <RegisterDialog kind={judge ? 'judge' : 'skill'} close={() => setRegister(false)}/>}
  </div>;
}
