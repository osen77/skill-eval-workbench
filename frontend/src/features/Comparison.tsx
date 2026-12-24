import { useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { NavLink, useSearchParams } from 'react-router';
import { Button, Select, Popover, PopoverTrigger, PopoverContent } from '@protohub/ui';
import {
  ChevronLeft,
  ChevronRight,
  MoreHorizontal,
  MessageSquare,
  ChevronDown,
  FileText,
  Link2,
  Link2Off,
  PanelRight,
  TriangleAlert,
  Layers,
  Rows2,
  LayoutGrid,
  Maximize2,
} from 'lucide-react';
import { ProjectContext, isLoggedInMe, isTallImage, markTallImage, newestFirst, sortRuns, useArtifactUrl, useMe, type CaseSort } from '../api';
import { Modal } from '../components';
import type { Case, Run, State, Page } from '../types';
import { FeedbackBottomSheet, FeedbackPanel, countRunFeedback, type FeedbackDraft } from './FeedbackPanel';
import { PptxPreview } from './PptxPreview';
import { PreviewMode } from './SlideContactSheet';
import { AggregateComparison } from './AggregateComparison';
import { VersionDiffDialog } from './VersionDiff';
import { matchSides } from './compareMatch';
import { ArtifactLightbox, ZoomStage } from './MediaViewer';
import { BottomSheet } from './BottomSheet';

function PageFrame({
  run,
  page,
  number,
  onExpand,
  forceWidthFit = false,
  onTallChange,
  stageRef,
  onStageScroll,
}: {
  run: Run;
  page?: Page;
  number: number;
  onExpand: () => void;
  forceWidthFit?: boolean;
  onTallChange?: (tall: boolean) => void;
  stageRef?: (el: HTMLDivElement | null) => void;
  onStageScroll?: (el: HTMLDivElement) => void;
}) {
  const url = useArtifactUrl();
  const imgRef = useRef<HTMLImageElement>(null);
  const localStageRef = useRef<HTMLDivElement | null>(null);
  const [tall, setTall] = useState(false);

  const reportTall = (next: boolean) => {
    setTall(next);
    onTallChange?.(next);
  };

  useEffect(() => {
    if (localStageRef.current) localStageRef.current.scrollTop = 0;
    const img = imgRef.current;
    if (img && img.complete && img.naturalWidth > 0) {
      reportTall(isTallImage(img.naturalWidth, img.naturalHeight));
    } else {
      reportTall(false);
    }
  }, [page?.artifactId]);

  const widthFit = tall || forceWidthFit;

  return (
    <section className="version-pane" aria-label={`${run.label} 页面`}>
      <div
        className={`slide-stage ${widthFit ? 'is-tall' : ''}`}
        ref={el => {
          localStageRef.current = el;
          stageRef?.(el);
        }}
        onScroll={widthFit && onStageScroll ? e => onStageScroll(e.currentTarget) : undefined}
      >
        {page?.artifactId ? (
          <button className="slide-image-button" onClick={onExpand} title="点击沉浸放大或 A/B 对比" aria-label={`沉浸放大 ${run.label} 第 ${page.number} 页`}>
            <img
              ref={imgRef}
              src={url(page.artifactId)}
              alt={`${run.label} 第 ${page.number} 页：${page.title}`}
              decoding="async"
              onLoad={e => reportTall(isTallImage(e.currentTarget.naturalWidth, e.currentTarget.naturalHeight))}
            />
          </button>
        ) : (
          <div className="missing-page">
            <FileText size={28}/>
            <strong>{page ? '这一页没有截图' : `没有第 ${number} 页`}</strong>
            <span>{page ? '可以下载原始文件查看' : `这份产物共 ${run.pages?.length ?? 0} 页`}</span>
          </div>
        )}
      </div>
    </section>
  );
}

// 对比页切换用例时沿用左右两侧的版本，左右不换位，配对规则见 compareMatch.ts。
export function keepVersions(state: State, search: URLSearchParams, caseId: string) {
  const next = new URLSearchParams();
  const project = search.get('project');
  if (project) next.set('project', project);
  next.set('case', caseId);
  const shown = (id: string) => newestFirst(state.runs.filter(r => r.caseId === id && (r.pages?.length ?? 0) > 0));
  const from = (['left', 'right'] as const).map(side => state.runs.find(r => r.id === search.get(side))) as [Run | undefined, Run | undefined];
  const match = matchSides(shown(caseId), from[0] || from[1] ? shown((from[0] ?? from[1])!.caseId) : [], from);
  (['left', 'right'] as const).forEach((side, i) => {
    const id = match[i]?.id ?? from[i]?.id;
    if (id) next.set(side, id);
  });
  return next;
}

const panelStore = 'skill-eval-compare-panel';
const blankDraft: FeedbackDraft = { preference: '', text: '', scope: '' };
type MobileCompareMode = 'stack' | 'ab' | 'aggregate';

export function Comparison({
  state,
  caseId,
  cases,
  runSort,
  onStepCase,
  onSelectCase,
  navToggle,
}: {
  state: State;
  caseId: string;
  cases: Case[];
  runSort: CaseSort;
  onStepCase?: (delta: number) => void;
  onSelectCase: (id: string) => void;
  navToggle?: ReactNode;
}) {
  const url = useArtifactUrl();
  const projectId = useContext(ProjectContext);
  const backTo = (cid: string) => {
    const p = new URLSearchParams();
    if (projectId) p.set('project', projectId);
    if (cid) p.set('case', cid);
    return `/?${p.toString()}`;
  };
  const canEvaluate = isLoggedInMe(useMe().data);
  const runs = useMemo(
    () => newestFirst(state.runs.filter(r => r.caseId === caseId && (r.pages?.length ?? 0) > 0)),
    [state.runs, caseId],
  );
  const [search, setSearch] = useSearchParams();
  const [showDiff, setShowDiff] = useState(false);
  const [leftId, setLeftId] = useState(search.get('left') ?? runs[0]?.id ?? '');
  const [rightId, setRightId] = useState(search.get('right') ?? runs[1]?.id ?? runs[0]?.id ?? '');

  const leftHit = runs.find(r => r.id === leftId);
  const rightHit = runs.find(r => r.id === rightId);
  const elsewhere = (id: string) => (!runs.some(r => r.id === id) ? state.runs.find(r => r.id === id) : undefined);
  const lost: [Run | undefined, Run | undefined] = [elsewhere(leftId), elsewhere(rightId)];
  const left = leftHit ?? (lost[0] ? undefined : runs.find(r => r !== rightHit) ?? runs[0]);
  const right = rightHit ?? (lost[1] ? undefined : runs.find(r => r !== left) ?? runs[0]);
  const pair = left && right ? ([left, right] as const) : undefined;

  useEffect(() => {
    const next = new URLSearchParams(search);
    let changed = false;
    for (const [side, id] of [['left', leftId], ['right', rightId]] as const) {
      if (runs.some(r => r.id === id) && search.get(side) !== id) {
        next.set(side, id);
        changed = true;
      }
    }
    if (changed) setSearch(next, { replace: true });
  }, [leftId, rightId]);

  const [aggregate, setAggregate] = useState(false);
  const [mobileMode, setMobileMode] = useState<MobileCompareMode>('stack');
  const [mobileSide, setMobileSide] = useState<0 | 1>(0);
  const [indices, setIndices] = useState<[number, number]>(() => {
    const page = Number(search.get('page')) - 1;
    return page > 0 ? [page, page] : [0, 0];
  });
  const [synced, setSynced] = useState(true);
  const activeSide = useRef(0);

  const [compact, setCompact] = useState(() => window.matchMedia('(max-width: 1000px)').matches);
  const [mobile, setMobile] = useState(() => window.matchMedia('(max-width: 760px)').matches);
  useEffect(() => {
    const m1 = window.matchMedia('(max-width: 1000px)');
    const m2 = window.matchMedia('(max-width: 760px)');
    const u1 = () => setCompact(m1.matches);
    const u2 = () => setMobile(m2.matches);
    m1.addEventListener('change', u1);
    m2.addEventListener('change', u2);
    return () => {
      m1.removeEventListener('change', u1);
      m2.removeEventListener('change', u2);
    };
  }, []);

  const [panel, setPanelState] = useState(() => localStorage.getItem(panelStore) === '1' && !window.matchMedia('(max-width: 1000px)').matches);
  const setPanel = (open: boolean) => {
    localStorage.setItem(panelStore, open ? '1' : '0');
    setPanelState(open);
  };
  const [more, setMore] = useState(false);
  const [pagesOpen, setPagesOpen] = useState<number | null>(null);
  const [info, setInfo] = useState(false);
  const [drafts, setDrafts] = useState<Record<string, FeedbackDraft>>({});
  const [scope, setScope] = useState('deck');
  const [lightboxSide, setLightboxSide] = useState<0 | 1 | null>(null);
  const [preview, setPreview] = useState<Run | null>(null);

  const counts = [left?.pages?.length ?? 0, right?.pages?.length ?? 0];
  const maxCount = Math.max(...counts);
  const lp = left?.pages?.[indices[0]];
  const rp = right?.pages?.[indices[1]];

  const navigate = (side: number, index: number) => {
    activeSide.current = side;
    const next = Math.max(0, Math.min((synced ? maxCount : counts[side]) - 1, index));
    setIndices(previous => (synced ? [next, next] : side === 0 ? [next, previous[1]] : [previous[0], next]));
  };

  const stageRefs = useRef<(HTMLDivElement | null)[]>([null, null]);
  const expectedStageScroll = useRef<(number | null)[]>([null, null]);
  const [tallSides, setTallSides] = useState<[boolean, boolean]>([false, false]);
  const pairWidthFit = tallSides[0] || tallSides[1];
  const updateTallSide = (side: number, next: boolean) => {
    setTallSides(prev => (prev[side] === next ? prev : side === 0 ? [next, prev[1]] : [prev[0], next]));
  };
  const syncTallScroll = (side: number, source: HTMLDivElement) => {
    const expected = expectedStageScroll.current[side];
    expectedStageScroll.current[side] = null;
    if (expected !== null && Math.abs(source.scrollTop - expected) < 2) return;
    if (!synced) return;
    const target = stageRefs.current[1 - side];
    if (!target) return;
    const maxSrc = Math.max(1, source.scrollHeight - source.clientHeight);
    const maxDst = Math.max(0, target.scrollHeight - target.clientHeight);
    if (maxDst <= 0) return;
    const nextTop = Math.round((source.scrollTop / maxSrc) * maxDst);
    if (Math.abs(target.scrollTop - nextTop) < 2) return;
    expectedStageScroll.current[1 - side] = nextTop;
    target.scrollTop = nextTop;
  };

  const toggleSync = () => {
    setIndices(previous => (synced ? [Math.min(previous[0], Math.max(0, counts[0] - 1)), Math.min(previous[1], Math.max(0, counts[1] - 1))] : [previous[activeSide.current], previous[activeSide.current]]));
    setSynced(value => !value);
  };

  const pairKey = `${left?.id}|${right?.id}`;
  const shownPair = useRef(pairKey);
  useEffect(() => {
    if (shownPair.current === pairKey) return;
    shownPair.current = pairKey;
    setIndices([0, 0]);
    setPagesOpen(null);
    setScope('deck');
    activeSide.current = 0;
  }, [pairKey]);

  const effectiveAggregate = mobile ? mobileMode === 'aggregate' : aggregate;

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (
        lightboxSide !== null ||
        effectiveAggregate ||
        document.querySelector('[data-modal-open="true"], dialog[open]') ||
        more ||
        pagesOpen !== null ||
        event.altKey ||
        event.ctrlKey ||
        event.metaKey ||
        (event.target instanceof HTMLElement && (event.target.closest('input, textarea, select, button, [role=combobox], [role=dialog]') || event.target.isContentEditable))
      ) {
        return;
      }
      if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
        event.preventDefault();
        navigate(activeSide.current, indices[activeSide.current] + (event.key === 'ArrowLeft' ? -1 : 1));
      }
      if ((event.key === 'ArrowUp' || event.key === 'ArrowDown') && onStepCase) {
        event.preventDefault();
        onStepCase(event.key === 'ArrowUp' ? -1 : 1);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [lightboxSide, maxCount, counts[0], counts[1], more, pagesOpen, effectiveAggregate, synced, indices, onStepCase]);

  const currentCase = useMemo(() => cases.find(c => c.id === caseId), [cases, caseId]);
  const options = useMemo(() => sortRuns(runs, runSort).map(r => ({ value: r.id, label: r.label })), [runs, runSort]);

  // 预加载左右版本的前后相邻页，翻页零等待。
  useEffect(() => {
    const targets: (string | undefined)[] = [];
    for (const offset of [1, -1]) {
      targets.push(left?.pages?.[indices[0] + offset]?.artifactId);
      targets.push(right?.pages?.[indices[1] + offset]?.artifactId);
    }
    for (const aid of targets) {
      if (!aid) continue;
      const img = new Image();
      img.decoding = 'async';
      img.src = url(aid);
    }
  }, [left?.id, right?.id, indices[0], indices[1]]);
  const modelMismatch = !!pair && (pair[0].model !== pair[1].model || pair[0].environment !== pair[1].environment);
  const feedbackLeft = effectiveAggregate ? 0 : lp?.number ?? 0;
  const feedbackRight = effectiveAggregate ? 0 : rp?.number ?? 0;
  const draftKey = `${left?.id}:${right?.id}:${feedbackLeft}:${feedbackRight}`;
  const feedbackCount = pair ? countRunFeedback(state, pair[0], pair[1]) : 0;

  const feedbackProps = pair
    ? {
        state,
        left: pair[0],
        right: pair[1],
        compactLabels: mobile,
        onLeftPage: (page: number) => {
          setAggregate(false);
          if (mobile && mobileMode === 'aggregate') setMobileMode('stack');
          navigate(0, page - 1);
          if (compact) setPanel(false);
        },
        onRightPage: (page: number) => {
          setAggregate(false);
          if (mobile && mobileMode === 'aggregate') setMobileMode('stack');
          navigate(1, page - 1);
          if (compact) setPanel(false);
        },
        onSwapSides: () => {
          shownPair.current = `${pair[1].id}|${pair[0].id}`;
          setLeftId(pair[1].id);
          setRightId(pair[0].id);
          setIndices(prev => [prev[1], prev[0]]);
          setTallSides(prev => [prev[1], prev[0]]);
        },
        leftPage: feedbackLeft,
        rightPage: feedbackRight,
        draft: { ...(drafts[draftKey] ?? blankDraft), scope: effectiveAggregate ? 'deck' : scope },
        onDraftChange: ({ scope: next, ...patch }: Partial<FeedbackDraft>) => {
          if (next) setScope(next);
          setDrafts(previous => ({ ...previous, [draftKey]: { ...(previous[draftKey] ?? blankDraft), ...patch } }));
        },
      }
    : null;

  const action = (fn: () => void) => {
    setMore(false);
    fn();
  };

  const moreMenu = pair && (
    <Popover open={more} onOpenChange={setMore}>
      <PopoverTrigger>
        <Button variant="ghost" size="icon" aria-label="更多对比操作">
          <MoreHorizontal size={19}/>
        </Button>
      </PopoverTrigger>
      <PopoverContent className="compare-menu" align="end">
        <Button variant="ghost" onClick={() => action(() => setInfo(true))}>
          输入与运行信息
        </Button>
        <Button variant="ghost" onClick={() => action(() => setShowDiff(true))}>
          查看 skill diff
        </Button>
        {pair.map((run, i) => {
          const file = run.artifacts?.find(a => a.kind === 'pptx');
          const xlsxFile = run.artifacts?.find(a => a.kind === 'xlsx');
          return (
            <div className="artifact-menu-group" key={i}>
              <span>{i === 0 ? 'A 版（左侧）产物' : 'B 版（右侧）产物'}</span>
              {file && (
                <Button variant="ghost" onClick={() => action(() => setPreview(run))}>
                  预览 PPTX
                </Button>
              )}
              {file && (
                <a href={url(file.id, true)} onClick={() => setMore(false)}>
                  下载 PPTX
                </a>
              )}
              {xlsxFile && (
                <a href={url(xlsxFile.id, true)} onClick={() => setMore(false)}>
                  下载 Excel
                </a>
              )}
            </div>
          );
        })}
      </PopoverContent>
    </Popover>
  );

  if (!runs.length) {
    return (
      <div className="compare-shell">
        <header className="compare-unified-bar">
          <div className="compare-bar-left">
            {navToggle}
            <NavLink className="compare-back" to={backTo(caseId)}>
              ‹ 返回
            </NavLink>
            <Select variant="ghost" ariaLabel="测试案例" value={currentCase?.id ?? ''} onValueChange={onSelectCase} options={cases.map(c => ({ value: c.id, label: c.name }))}/>
          </div>
        </header>
        <div className="empty-page">
          <FileText size={40}/>
          <h2>还没有可比较的产物</h2>
          <p>先登记 skill 并完成一次运行，或使用首个历史案例。</p>
        </div>
      </div>
    );
  }

  const activeMobileRun = mobileSide === 0 ? left : right;
  const activeMobileIndex = indices[mobileSide];
  const activeMobilePage = activeMobileRun?.pages?.[activeMobileIndex];

  return (
    <div className={`compare-shell ${effectiveAggregate ? 'is-aggregate' : ''} ${panel && canEvaluate && pair && !compact ? 'inspector-open' : 'inspector-closed'}`}>
      <div className="compare-workspace">
        {/* 统一 Flex 顶栏：桌面一行收齐导航与工具，移动端干净单行 iOS 导航栏 */}
        <header className="compare-unified-bar">
          <div className="compare-bar-left">
            {!mobile && navToggle}
            <NavLink className="compare-back" to={backTo(currentCase?.id ?? '')}>
              <ChevronLeft size={18}/>
              <span>返回</span>
            </NavLink>
            <div className="compare-case-select">
              <Select variant="ghost" ariaLabel="测试案例" value={currentCase?.id ?? ''} onValueChange={onSelectCase} options={cases.map(c => ({ value: c.id, label: c.name }))}/>
            </div>
            {!mobile && pair && (
              <p className="compare-kbd-hint" aria-hidden="true">
                <span><kbd>↑</kbd><kbd>↓</kbd> 切换用例</span>
                <span><kbd>←</kbd><kbd>→</kbd> 切换内页</span>
              </p>
            )}
          </div>

          {pair && !mobile && (
            <div className="compare-bar-right">
              <PreviewMode
                aggregate={aggregate}
                onChange={value => {
                  setAggregate(value);
                  setPagesOpen(null);
                }}
              />
              <Button
                variant="ghost"
                className="sync-toggle"
                role="switch"
                aria-checked={synced}
                aria-label="同步页面与滚动"
                title={synced ? '左右同步翻页与滚动' : '左右独立翻页'}
                onClick={toggleSync}
              >
                {synced ? <Link2 size={15}/> : <Link2Off size={15}/>}同步
              </Button>
              {modelMismatch && (
                <Button variant="ghost" className="environment-warning" onClick={() => setInfo(true)}>
                  <TriangleAlert size={14}/>环境不同
                </Button>
              )}
              {moreMenu}
              {canEvaluate && (
                <Button
                  variant="ghost"
                  className="panel-toggle"
                  aria-label={panel ? '收起评价栏' : '打开评价栏'}
                  title={panel ? '收起评价栏' : '打开评价栏'}
                  aria-expanded={panel}
                  onClick={() => setPanel(!panel)}
                >
                  {compact ? <MessageSquare size={17}/> : <PanelRight size={17}/>}
                  {feedbackCount > 0 && <span className="nav-pill-count">{feedbackCount}</span>}
                </Button>
              )}
            </div>
          )}

          {pair && mobile && <div className="compare-bar-right">{moreMenu}</div>}
        </header>

        {/* 移动端轻量模式切换条：上下 / A·B 闪切 / 聚合 + 同步 */}
        {pair && mobile && (
          <div className="mobile-compare-subbar">
            <div className="preview-mode mobile-compare-modes" role="tablist" aria-label="对比视图">
              <button type="button" role="tab" aria-selected={mobileMode === 'stack'} aria-pressed={mobileMode === 'stack'} onClick={() => setMobileMode('stack')}>
                <Rows2 size={13}/>上下
              </button>
              <button type="button" role="tab" aria-selected={mobileMode === 'ab'} aria-pressed={mobileMode === 'ab'} onClick={() => setMobileMode('ab')}>
                <Layers size={13}/>A/B 切换
              </button>
              <button type="button" role="tab" aria-selected={mobileMode === 'aggregate'} aria-pressed={mobileMode === 'aggregate'} onClick={() => setMobileMode('aggregate')}>
                <LayoutGrid size={13}/>聚合
              </button>
            </div>
            <div className="mobile-compare-subbar-right">
              {modelMismatch && (
                <button type="button" className="mobile-warn-icon" aria-label="环境不同，点击查看运行信息" title="模型或运行环境不同" onClick={() => setInfo(true)}>
                  <TriangleAlert size={14}/>
                </button>
              )}
              <button
                type="button"
                className={`mobile-sync-pill ${synced ? 'active' : ''}`}
                role="switch"
                aria-checked={synced}
                aria-label="同步页面与滚动"
                onClick={toggleSync}
              >
                {synced ? <Link2 size={14}/> : <Link2Off size={14}/>}
                <span>同步</span>
              </button>
            </div>
          </div>
        )}

        {/* 主对比画布 */}
        <div className="compare-stage-body">
          {effectiveAggregate && pair ? (
            <AggregateComparison
              key={`${pair[0].id}:${pair[1].id}`}
              runs={[pair[0], pair[1]]}
              synced={synced}
              mobile={mobile}
              options={options}
              onVersion={[setLeftId, setRightId]}
              onActive={side => {
                activeSide.current = side;
              }}
              onSelect={(side, i) => {
                navigate(side, i);
                setAggregate(false);
                if (mobile) {
                  setMobileSide(side as 0 | 1);
                  setMobileMode('ab');
                }
              }}
            />
          ) : mobile && mobileMode === 'ab' && pair ? (
            /* 移动端 A/B 全幅单图闪切模式：最大化单页可读性，支持双指捏合缩放、左右轻扫翻页与一键瞬切 A/B */
            <div className="mobile-ab-compare">
              <div className="mobile-ab-selector">
                <span className="ab-tag">{mobileSide === 0 ? 'A' : 'B'}</span>
                <Select
                  variant="ghost"
                  ariaLabel={mobileSide === 0 ? 'A 版版本' : 'B 版版本'}
                  value={activeMobileRun?.id ?? ''}
                  options={options}
                  dropdownMinWidth={260}
                  onValueChange={mobileSide === 0 ? setLeftId : setRightId}
                />
                {activeMobilePage?.artifactId && (
                  <button type="button" className="ios-dock-icon compact-icon" aria-label="全屏沉浸对比" onClick={() => setLightboxSide(mobileSide)}>
                    <Maximize2 size={15}/>
                  </button>
                )}
              </div>

              <div className={`mobile-ab-stage ${panel ? 'sheet-open' : ''}`}>
                {activeMobilePage?.artifactId ? (
                  <ZoomStage
                    src={url(activeMobilePage.artifactId)}
                    alt={`${activeMobileRun?.label} 第 ${activeMobilePage.number} 页`}
                    controlsPlacement="none"
                    resetKey={`${activeMobileIndex}`}
                    onSwipePage={delta => navigate(mobileSide, activeMobileIndex + delta)}
                  />
                ) : (
                  <div className="missing-page">
                    <FileText size={28}/>
                    <strong>没有第 {activeMobileIndex + 1} 页</strong>
                    <span>这份产物共 {activeMobileRun?.pages?.length ?? 0} 页</span>
                  </div>
                )}
              </div>

              <div className="mobile-ab-switcher" role="tablist" aria-label="切换查看 A/B 版本">
                {([0, 1] as const).map(s => (
                  <button
                    key={s}
                    type="button"
                    role="tab"
                    aria-selected={mobileSide === s}
                    className={mobileSide === s ? 'active' : ''}
                    onClick={() => {
                      activeSide.current = s;
                      setMobileSide(s);
                    }}
                  >
                    <span className="ab-tag">{s === 0 ? 'A' : 'B'}</span>
                    <span className="mobile-ab-name">{pair[s].label}</span>
                  </button>
                ))}
              </div>
            </div>
          ) : (
            /* 桌面双栏并排 & 移动端上下堆叠模式 */
            <div className="comparison-canvas">
              <div className="slides-grid">
                {[left, right].map((run, side) => {
                  const sideLabel = side ? (mobile ? 'B 版' : '右侧') : mobile ? 'A 版' : '左侧';
                  const index = indices[side];
                  const count = synced ? maxCount : counts[side];
                  if (!run) {
                    return (
                      <div className="artifact-column" key={side}>
                        <div className="artifact-column-head">
                          <span className="ab-tag subtle">{side === 0 ? 'A' : 'B'}</span>
                          <Select variant="ghost" ariaLabel={`${sideLabel}版本`} value="" placeholder="选择版本" options={options} dropdownMinWidth={300} onValueChange={side ? setRightId : setLeftId}/>
                        </div>
                        <section className="version-pane" aria-label={`${sideLabel}没有对应版本`}>
                          <div className="slide-stage">
                            <div className="missing-page">
                              <FileText size={28}/>
                              <strong>没有对应版本</strong>
                              <span>这个用例里没有「{lost[side]?.label}」</span>
                            </div>
                          </div>
                        </section>
                      </div>
                    );
                  }
                  return (
                    <div
                      className="artifact-column"
                      key={side}
                      onPointerDown={() => {
                        activeSide.current = side;
                      }}
                      onFocusCapture={() => {
                        activeSide.current = side;
                      }}
                    >
                      <div className="artifact-column-head">
                        <span className="ab-tag subtle">{side === 0 ? 'A' : 'B'}</span>
                        <Select variant="ghost" ariaLabel={`${sideLabel}版本`} value={run.id} options={options} dropdownMinWidth={300} onValueChange={side ? setRightId : setLeftId}/>
                        {mobile && synced && (
                          <button type="button" className="mobile-inline-page" onClick={() => setPagesOpen(side)} aria-label={`${sideLabel}页面索引`}>
                            {String(index + 1).padStart(2, '0')}/{counts[side]}
                          </button>
                        )}
                      </div>
                      <PageFrame
                        run={run}
                        page={run.pages?.[index]}
                        number={index + 1}
                        onExpand={() => setLightboxSide(side as 0 | 1)}
                        forceWidthFit={pairWidthFit}
                        onTallChange={t => updateTallSide(side, t)}
                        stageRef={el => { stageRefs.current[side] = el; }}
                        onStageScroll={el => syncTallScroll(side, el)}
                      />
                      {(!mobile || !synced) && (
                        <div className="page-navigation quiet-page-nav">
                          {mobile ? (
                            <button type="button" className="page-caption" onClick={() => setPagesOpen(side)} aria-label={`${sideLabel}页面索引`}>
                              <span>
                                {String(index + 1).padStart(2, '0')} / {counts[side]}
                              </span>
                              <ChevronDown size={13}/>
                            </button>
                          ) : (
                            <Popover open={pagesOpen === side} onOpenChange={open => setPagesOpen(open ? side : null)}>
                              <PopoverTrigger>
                                <button className="page-caption" title={run.pages?.[index]?.title || '本页不存在'} aria-label={`${sideLabel}页面索引`}>
                                  <span>
                                    {String(index + 1).padStart(2, '0')} / {counts[side]}
                                  </span>
                                  <ChevronDown size={13}/>
                                </button>
                              </PopoverTrigger>
                              <PopoverContent className="page-index-popover" side="top" align="start">
                                <div className="filmstrip">
                                  {run.pages?.map((page, i) => (
                                    <button
                                      key={page.number}
                                      className={`thumb ${i === index ? 'selected' : ''}`}
                                      onClick={() => {
                                        navigate(side, i);
                                        setPagesOpen(null);
                                      }}
                                      aria-label={`查看${sideLabel}第 ${page.number} 页`}
                                      aria-current={i === index ? 'true' : undefined}
                                    >
                                      {page.artifactId ? <img loading="lazy" decoding="async" onLoad={markTallImage} src={url(page.artifactId)} alt=""/> : <span className="thumb-placeholder"/>}
                                      <span className="thumb-label">{page.number}</span>
                                    </button>
                                  ))}
                                </div>
                              </PopoverContent>
                            </Popover>
                          )}
                          <Button variant="ghost" size="icon" aria-label={`${sideLabel}上一页`} disabled={index <= 0} onClick={() => navigate(side, index - 1)}>
                            <ChevronLeft size={16}/>
                          </Button>
                          <Button variant="ghost" size="icon" aria-label={`${sideLabel}下一页`} disabled={index >= count - 1} onClick={() => navigate(side, index + 1)}>
                            <ChevronRight size={16}/>
                          </Button>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>

        {/* 移动端拇指区固定底部控制坞：翻页 + 页码快选 + 打开半屏评价抽屉 */}
        {pair && mobile && (
          <footer className="ios-compare-dock">
            {!effectiveAggregate ? (
              <div className="ios-compare-pager">
                <button
                  type="button"
                  className="ios-dock-icon"
                  aria-label="上一页"
                  disabled={indices[mobileSide] <= 0}
                  onClick={() => navigate(mobileSide, indices[mobileSide] - 1)}
                >
                  <ChevronLeft size={19}/>
                </button>
                <button type="button" className="ios-dock-page" onClick={() => setPagesOpen(mobileSide)} aria-label="选择页码">
                  <span>
                    {String(indices[mobileSide] + 1).padStart(2, '0')} / {synced ? maxCount : counts[mobileSide]}
                  </span>
                  <ChevronDown size={13}/>
                </button>
                <button
                  type="button"
                  className="ios-dock-icon"
                  aria-label="下一页"
                  disabled={indices[mobileSide] >= (synced ? maxCount : counts[mobileSide]) - 1}
                  onClick={() => navigate(mobileSide, indices[mobileSide] + 1)}
                >
                  <ChevronRight size={19}/>
                </button>
              </div>
            ) : (
              <span className="ios-dock-hint">点击任意缩略图放大对比</span>
            )}
            {canEvaluate && (
              <button
                type="button"
                className={`ios-dock-primary ${panel ? 'active' : ''}`}
                aria-expanded={panel}
                onClick={() => setPanel(!panel)}
              >
                <MessageSquare size={15}/>
                <span>评价</span>
                {feedbackCount > 0 && <em>{feedbackCount}</em>}
              </button>
            )}
          </footer>
        )}
      </div>

      {/* 桌面右侧整高检查器 */}
      {canEvaluate && panel && feedbackProps && !compact && (
        <div className="compare-inspector">
          <FeedbackPanel key={draftKey} {...feedbackProps}/>
        </div>
      )}

      {/* 移动端与窄屏：iOS 原生半屏/全屏拖拽评论抽屉，我的评价与裁判切换融合在顶部 Header */}
      {canEvaluate && compact && feedbackProps && (
        <FeedbackBottomSheet key={draftKey} open={panel} initialDetent="half" onClose={() => setPanel(false)} {...feedbackProps}/>
      )}

      {/* 移动端页面缩略图抽屉 */}
      {mobile && pagesOpen !== null && pair && (
        <BottomSheet
          open={pagesOpen !== null}
          title={`${pagesOpen === 0 ? 'A 版' : 'B 版'} · 全部页面`}
          initialDetent="tall"
          onClose={() => setPagesOpen(null)}
        >
          <div className="ios-sheet-filmstrip">
            <div className="filmstrip">
              {(pagesOpen === 0 ? pair[0] : pair[1]).pages?.map((page, i) => (
                <button
                  key={page.number}
                  className={`thumb ${i === indices[pagesOpen] ? 'selected' : ''}`}
                  onClick={() => {
                    navigate(pagesOpen, i);
                    setPagesOpen(null);
                  }}
                  aria-label={`跳到第 ${page.number} 页`}
                >
                  {page.artifactId ? <img loading="lazy" decoding="async" onLoad={markTallImage} src={url(page.artifactId)} alt=""/> : <span className="thumb-placeholder"/>}
                  <span className="thumb-label">{page.number}</span>
                </button>
              ))}
            </div>
          </div>
        </BottomSheet>
      )}

      {/* 沉浸式全屏对比灯箱（A/B 瞬切 + 空格对比 + 同步双栏放大） */}
      {lightboxSide !== null && pair && (
        <ArtifactLightbox
          mode="compare"
          runs={[pair[0], pair[1]]}
          indices={indices}
          initialSide={lightboxSide}
          synced={synced}
          onNavigate={navigate}
          onClose={() => setLightboxSide(null)}
        />
      )}

      {info && pair && (
        <Modal title="输入与运行信息" onClose={() => setInfo(false)}>
          <h3>输入</h3>
          <p className="run-info-prompt">{state.cases.find(c => c.id === caseId)?.prompt}</p>
          {modelMismatch && <p className="notice">模型或运行环境不同，不能将产物差异仅归因于 skill 版本。</p>}
          {pair.map((run, i) => (
            <section className="run-info-section" key={i}>
              <h3>
                {i === 0 ? 'A 版（左侧）' : 'B 版（右侧）'} · {run.label}
              </h3>
              <dl>
                <dt>模型</dt>
                <dd>{run.model || '未知'}</dd>
                <dt>环境</dt>
                <dd>{run.environment || '未知'}</dd>
                <dt>来源</dt>
                <dd>{run.kind === 'import' ? '历史导入' : run.kind === 'doubao' ? '豆包回填' : '本机生成'}</dd>
                <dt>页数</dt>
                <dd>{run.pages?.length ?? 0}</dd>
                <dt>时间</dt>
                <dd>{new Date(run.createdAt).toLocaleString('zh-CN')}</dd>
              </dl>
            </section>
          ))}
        </Modal>
      )}
      {showDiff && pair && <VersionDiffDialog state={state} leftId={pair[0].revisionId} rightId={pair[1].revisionId} close={() => setShowDiff(false)}/>}
      {preview && (
        <Modal title={`${preview.label} · 浏览器 PPTX 预览`} wide onClose={() => setPreview(null)}>
          <PptxPreview artifact={preview.artifacts!.find(a => a.kind === 'pptx')!}/>
        </Modal>
      )}
    </div>
  );
}
