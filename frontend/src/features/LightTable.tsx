import { memo, useContext, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router';
import { Button, Popover, PopoverTrigger, PopoverContent } from '@protohub/ui';
import { ArrowDownWideNarrow, ArrowUpDown, ArrowUpNarrowWide, Check, ChevronDown, Play, Plus } from 'lucide-react';
import type { Run, State } from '../types';
import { statusLabel } from '../types';
import { ProjectContext, formatCreatedAt, markTallImage, sortCases, sortRuns, useArtifactUrl, useMediaQuery, useProgressiveCount, type CaseSort, type CaseSortKey, type SortGroup } from '../api';
import { viewerFor } from './viewers';
import { RunArtifactDialog, statusTone } from './RunArtifactDialog';
import { RegisterDialog } from './Settings';

const sortKeys: [CaseSortKey, string][] = [['created', '创建时间'], ['updated', '更新时间'], ['name', '名称']];
const sortGroups: [SortGroup, string][] = [['cases', '用例'], ['runs', '运行记录']];

export const LightTable = memo(function LightTable({
  state,
  caseId,
  projectName,
  sorts,
  onSort,
  onNewRun,
  onOpenCasePicker,
  active = true,
}: {
  state: State;
  caseId: string;
  projectName?: string;
  sorts: Record<SortGroup, CaseSort>;
  onSort: (group: SortGroup, sort: CaseSort) => void;
  onNewRun: () => void;
  onOpenCasePicker?: () => void;
  active?: boolean;
}) {
  const projectId = useContext(ProjectContext);
  const url = useArtifactUrl();
  const navigate = useNavigate();
  const mobile = useMediaQuery('(max-width: 760px)');
  const viewer = viewerFor(state);
  const all = caseId === 'all';

  const caseNameMap = useMemo(() => new Map(state.cases.map(c => [c.id, c.name])), [state.cases]);
  const runById = useMemo(() => new Map(state.runs.map(r => [r.id, r])), [state.runs]);
  const item = all ? undefined : state.cases.find(c => c.id === caseId);

  const runs = useMemo(() => {
    const list = sortRuns(state.runs.filter(r => all || r.caseId === caseId), sorts.runs);
    if (!all) return list;
    const order = new Map(sortCases(state, sorts.cases).map((c, i) => [c.id, i]));
    return list
      .map((r, i) => ({ r, i }))
      .sort((a, b) => (order.get(a.r.caseId) ?? 0) - (order.get(b.r.caseId) ?? 0) || a.i - b.i)
      .map(x => x.r);
  }, [state, caseId, all, sorts]);

  const [chosen, setChosen] = useState<string[]>([]);
  const [column, setColumn] = useState<number | null>(null);
  const [opened, setOpened] = useState<{ id: string; index: number } | null>(null);
  const [register, setRegister] = useState(false);

  // 切去对比页或其他菜单时关闭弹层（看片台本身保活以便瞬切返回）。
  useEffect(() => {
    if (!active) {
      setOpened(null);
      setRegister(false);
    }
  }, [active]);

  const { visibleCount, hasMore, sentinelRef } = useProgressiveCount(
    runs.length,
    mobile ? 8 : 16,
    mobile ? 10 : 16,
    `${caseId}:${sorts.cases.key}:${sorts.cases.desc}:${sorts.runs.key}:${sorts.runs.desc}:${mobile ? 'm' : 'd'}`,
    active,
  );
  const visibleRuns = useMemo(() => runs.slice(0, visibleCount), [runs, visibleCount]);

  const width = useMemo(() => {
    if (mobile || !viewer) return 1;
    let max = 1;
    for (const r of visibleRuns) {
      const len = viewer.units(r).length;
      if (len > max) max = len;
    }
    return max;
  }, [mobile, viewer, visibleRuns]);

  const marks = useMemo(() => {
    const result = new Set<string>();
    for (const f of state.feedback) {
      if (!all && f.caseId !== caseId) continue;
      if (f.preference === 'left') result.add(`${f.leftId}:${f.leftPage}`);
      if (f.preference === 'right') result.add(`${f.rightId}:${f.rightPage}`);
    }
    return result;
  }, [state.feedback, caseId, all]);

  const toggle = (id: string) =>
    setChosen(ids => {
      if (ids.includes(id)) return ids.filter(x => x !== id);
      const targetCase = runById.get(id)?.caseId;
      if (ids.some(x => runById.get(x)?.caseId !== targetCase)) return [id];
      return ids.length < 2 ? [...ids, id] : [ids[0], id];
    });
  const compare = (left: Run, right: Run, page?: number) => {
    setOpened(null);
    navigate('/compare?' + new URLSearchParams({ ...(projectId ? { project: projectId } : {}), case: left.caseId, left: left.id, right: right.id, ...(page ? { page: String(page) } : {}) }));
  };
  const picked = chosen.map(id => runById.get(id)).filter((r): r is Run => !!r);
  const openedRun = active && opened ? runById.get(opened.id) : undefined;
  const runnable = state.revisions.some(v => v.hash);

  if (!item && !all) {
    return (
      <div className="empty-page" hidden={!active}>
        <h1>还没有用例</h1>
        <p className="muted">让 Claude Code 使用 /skill-eval 登记用例。</p>
      </div>
    );
  }

  const titleText = item && !all ? item.name : '全部用例';

  const sortPopover = (
    <Popover>
      <PopoverTrigger>
        <Button variant="ghost" size="icon" className="lt-sort" aria-label="排序" title="排序">
          <ArrowUpDown size={16}/>
        </Button>
      </PopoverTrigger>
      <PopoverContent className="lt-sort-menu" align="start">
        {sortGroups.map(([group, title]) => {
          const sort = sorts[group];
          return (
            <div className="lt-sort-group" role="group" aria-label={`${title}排序`} key={group}>
              <div className="lt-sort-head">
                <span>{title}</span>
                <span className="lt-sort-dir">
                  {[false, true].map(desc => (
                    <button
                      key={String(desc)}
                      aria-pressed={sort.desc === desc}
                      aria-label={`${title}${desc ? '倒序' : '顺序'}`}
                      title={desc ? '倒序' : '顺序'}
                      onClick={() => onSort(group, { ...sort, desc })}
                    >
                      {desc ? <ArrowDownWideNarrow size={15}/> : <ArrowUpNarrowWide size={15}/>}
                    </button>
                  ))}
                </span>
              </div>
              {sortKeys.map(([key, label]) => (
                <button key={key} role="menuitemradio" aria-checked={sort.key === key} onClick={() => onSort(group, { ...sort, key })}>
                  {label}
                  {sort.key === key && <Check size={15}/>}
                </button>
              ))}
            </div>
          );
        })}
      </PopoverContent>
    </Popover>
  );

  return (
    <div className="lighttable" hidden={!active} aria-hidden={!active || undefined}>
      <header className="lt-bar">
        {/* 桌面显示静态标题；移动端点击标题直接弹出 iOS 用例/项目抽屉，合并双层顶栏 */}
        <h1 className="desktop-lt-title">{titleText}</h1>
        <button type="button" className="mobile-case-trigger" onClick={onOpenCasePicker} aria-label="切换项目或用例">
          {projectName && <span className="mobile-case-project">{projectName}</span>}
          <span className="mobile-case-name">
            <strong>{titleText}</strong>
            <ChevronDown size={15}/>
          </span>
        </button>

        {sortPopover}

        {item && !all && (
          <Popover>
            <PopoverTrigger>
              <button type="button" className="lt-prompt" aria-label="查看完整提示词">
                提示词
              </button>
            </PopoverTrigger>
            <PopoverContent className="run-prompt-popover" align="start">
              <p>{item.prompt}</p>
            </PopoverContent>
          </Popover>
        )}
        <span className="lt-grow"/>

        {!state.settings.generationEnabled && <span className="lt-status">真实生成已暂停</span>}
        {all ? null : runnable ? (
          <Button className="owner-only server-model lt-primary-btn" onClick={onNewRun}>
            <Play size={15}/>
            <span>新建运行</span>
          </Button>
        ) : (
          <Button className="owner-only lt-primary-btn" onClick={() => setRegister(true)}>
            <Plus size={15}/>
            <span>登记版本</span>
          </Button>
        )}
      </header>

      {!viewer ? (
        <p className="lt-empty">暂不支持预览「{state.settings.outputKind}」类型的产物。</p>
      ) : runs.length === 0 ? (
        <div className="lt-empty">
          <p>{runnable ? '这个用例还没有运行。' : '还没有可测的 skill 版本，登记一个后就能开始运行。'}</p>
        </div>
      ) : !mobile ? (
        /* 桌面与平板：仅在桌面断点挂载矩阵视图，彻底消除双份 DOM */
        <div className="lt-scroll lt-desktop-matrix">
          <div className="lt-grid" style={{ gridTemplateColumns: `var(--lt-label) repeat(${width}, var(--lt-cell))` }}>
            <div className="lt-corner"/>
            {Array.from({ length: width }, (_, i) => (
              <button
                key={i}
                className={`lt-col ${column === i + 1 ? 'on' : ''}`}
                aria-pressed={column === i + 1}
                aria-label={`选择第 ${i + 1} ${viewer.unit}`}
                onClick={() => setColumn(c => (c === i + 1 ? null : i + 1))}
              >
                {i + 1}
              </button>
            ))}
            {visibleRuns.map(run => {
              const list = viewer.units(run);
              const on = chosen.includes(run.id);
              const cName = all ? caseNameMap.get(run.caseId) : undefined;
              return (
                <div className={`lt-row ${on ? 'chosen' : ''}`} key={run.id}>
                  <div className="lt-label">
                    <button className="lt-pick" aria-pressed={on} aria-label={`选择 ${run.label} 用于对比`} disabled={!list.length} onClick={() => toggle(run.id)}>
                      <span>{on && <Check size={12} strokeWidth={3}/>}</span>
                    </button>
                    <button className="lt-name" onClick={() => setOpened({ id: run.id, index: 0 })} title="运行详情、日志与下载">
                      <b>{run.label}</b>
                      {cName && (
                        <span className="lt-case" title={cName}>
                          {cName}
                        </span>
                      )}
                      <span>
                        {run.model || '模型未知'}
                        {list.length ? ` · ${list.length} ${viewer.unit}` : ''}
                      </span>
                      <time dateTime={run.createdAt} title={new Date(run.createdAt).toLocaleString('zh-CN')}>
                        {formatCreatedAt(run.createdAt)}
                      </time>
                      {run.status !== 'completed' && run.status !== 'imported' && <span className={`badge ${statusTone(run.status)}`}>{statusLabel[run.status] ?? run.status}</span>}
                    </button>
                  </div>
                  {list.length ? (
                    list.map((u, i) => (
                      <button
                        key={u.number}
                        className={`lt-cell ${column === i + 1 ? 'on' : ''}`}
                        onClick={() => setOpened({ id: run.id, index: i })}
                        aria-label={`查看 ${run.label} 第 ${u.number} ${viewer.unit}`}
                      >
                        {u.artifactId ? <img src={url(u.artifactId)} alt="" loading="lazy" decoding="async" onLoad={markTallImage}/> : <span className="lt-missing">无截图</span>}
                        {marks.has(`${run.id}:${u.number}`) && <span className="lt-mark">更好</span>}
                        {i === 0 && marks.has(`${run.id}:0`) && <span className="lt-mark lt-mark-deck">整体更好</span>}
                      </button>
                    ))
                  ) : (
                    <p className="lt-none">{run.status === 'prepared' ? '等待派发' : '没有产物'}</p>
                  )}
                </div>
              );
            })}
          </div>
          {hasMore && <div ref={sentinelRef} className="lt-load-sentinel" aria-hidden="true"/>}
        </div>
      ) : (
        /* 移动端 iOS 分组胶片列表：仅在移动端断点挂载，首屏只渲染可见批次 */
        <div className="lt-mobile-feed">
          {visibleRuns.map((run, runIdx) => {
            const list = viewer.units(run);
            const on = chosen.includes(run.id);
            const tone = statusTone(run.status);
            const cName = all ? caseNameMap.get(run.caseId) : undefined;
            return (
              <article className={`lt-mobile-card ${on ? 'chosen' : ''}`} key={run.id}>
                <div className="lt-mobile-head">
                  <button className="lt-pick" aria-pressed={on} aria-label={`选择 ${run.label} 用于对比`} disabled={!list.length} onClick={() => toggle(run.id)}>
                    <span>{on && <Check size={12} strokeWidth={3}/>}</span>
                  </button>
                  <button type="button" className="lt-mobile-info" onClick={() => setOpened({ id: run.id, index: 0 })}>
                    <div className="lt-mobile-title-row">
                      <strong>{run.label}</strong>
                    </div>
                    <div className="lt-mobile-sub-row">
                      {cName && <span className="lt-mobile-case">{cName}</span>}
                      <span>
                        {run.model || '模型未知'}
                        {list.length ? ` · ${list.length} ${viewer.unit}` : ''}
                      </span>
                      <time dateTime={run.createdAt}>· {formatCreatedAt(run.createdAt)}</time>
                      {run.status !== 'completed' && run.status !== 'imported' && <span className={`badge ${tone}`}>{statusLabel[run.status] ?? run.status}</span>}
                    </div>
                  </button>
                </div>
                {list.length ? (
                  <div className="lt-mobile-strip">
                    {list.map((u, i) => (
                      <button
                        key={u.number}
                        type="button"
                        className="lt-mobile-thumb"
                        onClick={() => setOpened({ id: run.id, index: i })}
                        aria-label={`查看 ${run.label} 第 ${u.number} ${viewer.unit}`}
                      >
                        {u.artifactId ? (
                          <img
                            src={url(u.artifactId)}
                            alt=""
                            loading={runIdx < 2 && i < 3 ? 'eager' : 'lazy'}
                            decoding="async"
                            onLoad={markTallImage}
                          />
                        ) : (
                          <span className="lt-missing">无截图</span>
                        )}
                        <span className="lt-mobile-num">{u.number}</span>
                        {marks.has(`${run.id}:${u.number}`) && <span className="lt-mark">更好</span>}
                        {i === 0 && marks.has(`${run.id}:0`) && <span className="lt-mark lt-mark-deck">整体更好</span>}
                      </button>
                    ))}
                  </div>
                ) : (
                  <p className="lt-mobile-empty">{run.status === 'prepared' ? '等待派发' : '没有产物'}</p>
                )}
              </article>
            );
          })}
          {hasMore && <div ref={sentinelRef} className="lt-load-sentinel" aria-hidden="true"/>}
        </div>
      )}

      {(picked.length > 0 || column) && (
        <div className="lt-float" role="status">
          <span>
            {picked.length ? picked.map(r => r.label).join(' 与 ') : `第 ${column} ${viewer?.unit ?? '页'}`}
            {picked.length > 0 && column ? ` · 第 ${column} ${viewer?.unit}` : ''}
            {picked.length < 2 ? <em>{picked.length ? '再选一次运行' : '勾选两次运行来对比'}</em> : null}
          </span>
          <Button variant="ghost" onClick={() => { setChosen([]); setColumn(null); }}>
            清除
          </Button>
          <Button disabled={picked.length < 2} onClick={() => compare(picked[0], picked[1], column ?? undefined)}>
            并排对比
          </Button>
        </div>
      )}

      {openedRun && opened && (
        <RunArtifactDialog
          key={openedRun.id}
          run={openedRun}
          state={state}
          initialIndex={opened.index}
          close={() => setOpened(null)}
          compare={(l, r) => compare(l, r)}
        />
      )}
      {active && register && <RegisterDialog kind="skill" close={() => setRegister(false)}/>}
    </div>
  );
});
