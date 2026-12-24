import { useEffect, useState } from 'react';
import { Button, Popover, PopoverTrigger, PopoverContent } from '@protohub/ui';
import { FileText, ChevronLeft, ChevronRight, ChevronDown, MoreHorizontal, MessageSquare, Maximize2, Columns2, X } from 'lucide-react';
import type { Run, State } from '../types';
import { statusLabel } from '../types';
import { isLoggedInMe, markTallImage, newestFirst, useArtifactUrl, useApi, useMe } from '../api';
import { Modal, ErrorMessage, useAction } from '../components';
import { LogDialog } from './LogDialog';
import { VersionDiffDialog } from './VersionDiff';
import { FeedbackBottomSheet, FeedbackPanel, countRunFeedback, type FeedbackDraft } from './FeedbackPanel';
import { PptxPreview } from './PptxPreview';
import { PreviewMode, SlideContactSheet } from './SlideContactSheet';
import { ArtifactLightbox, ZoomInlineControls, ZoomStage, type ZoomControlsHandle } from './MediaViewer';
import { BottomSheet } from './BottomSheet';

export function durationLabel(ms?: number) {
  if (ms == null || ms <= 0) return '未知';
  const seconds = Math.round(ms / 1000);
  if (seconds < 60) return `${seconds} 秒`;
  const minutes = Math.floor(seconds / 60);
  return minutes < 60 ? `${minutes} 分 ${seconds % 60} 秒` : `${Math.floor(minutes / 60)} 小时 ${minutes % 60} 分`;
}

export function statusTone(status: string) {
  if (/failed|cancelled|interrupted/.test(status)) return 'danger';
  return status === 'completed' || status === 'imported' ? '' : 'pending';
}

export function RunArtifactDialog({
  run,
  state,
  close,
  compare,
  initialIndex = 0,
  initialJudge = false,
}: {
  run: Run;
  state: State;
  close: () => void;
  compare: (left: Run, right: Run) => void;
  initialIndex?: number;
  initialJudge?: boolean;
}) {
  const api = useApi();
  const canEvaluate = isLoggedInMe(useMe().data);
  const { busy, error, act } = useAction();
  const [logs, setLogs] = useState(false);
  const [more, setMore] = useState(false);
  const [pagesOpen, setPagesOpen] = useState(false);
  const [info, setInfo] = useState(false);
  const [skill, setSkill] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const [zoomHandle, setZoomHandle] = useState<ZoomControlsHandle | null>(null);
  const [mobile, setMobile] = useState(() => window.matchMedia('(max-width: 760px)').matches);

  useEffect(() => {
    const media = window.matchMedia('(max-width: 760px)');
    const update = () => setMobile(media.matches);
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, []);

  const revision = state.revisions.find(v => v.id === run.revisionId);
  const url = useArtifactUrl();
  const [index, setIndex] = useState(initialIndex);
  const [pptx, setPptx] = useState(false);
  const page = run.pages?.[index];
  const file = run.artifacts?.find(a => a.kind === 'pptx');
  const xlsxFile = run.artifacts?.find(a => a.kind === 'xlsx');

  const others = newestFirst(state.runs.filter(r => r.id !== run.id && r.caseId === run.caseId && (r.pages?.length ?? 0) > 0));
  const other = others.find(r => Date.parse(r.createdAt) < Date.parse(run.createdAt)) ?? others[0];
  const [aggregate, setAggregate] = useState(false);
  const [judge, setJudge] = useState(initialJudge);
  const [drafts, setDrafts] = useState<Record<string, FeedbackDraft>>({});
  const [scope, setScope] = useState('deck');
  const count = run.pages?.length ?? 0;
  const feedbackCount = countRunFeedback(state, undefined, run);

  const stepPage = (delta: -1 | 1) => {
    if (!count) return;
    setIndex(value => Math.max(0, Math.min(count - 1, value + delta)));
  };

  // 预加载前后相邻页图，让左右翻页即点即出。
  useEffect(() => {
    const pages = run.pages ?? [];
    for (const offset of [1, -1]) {
      const aid = pages[index + offset]?.artifactId;
      if (aid) {
        const img = new Image();
        img.decoding = 'async';
        img.src = url(aid);
      }
    }
  }, [run.id, index]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (fullscreen || aggregate || pptx || logs || info || more || pagesOpen || !count || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (event.target instanceof HTMLElement && (event.target.closest('input, textarea, select, [role="combobox"], [role="textbox"]') || event.target.isContentEditable)) return;
      if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
        event.preventDefault();
        stepPage(event.key === 'ArrowLeft' ? -1 : 1);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [fullscreen, aggregate, pptx, logs, info, more, pagesOpen, count]);

  const meta = [run.model || '模型未知', new Date(run.createdAt).toLocaleDateString('zh-CN'), count ? `${count} 页` : ''].filter(Boolean).join(' · ');
  const tone = statusTone(run.status);

  const moreMenu = (
    <Popover open={more} onOpenChange={setMore}>
      <PopoverTrigger>
        <Button variant="ghost" size="icon" aria-label="运行更多操作">
          <MoreHorizontal size={18}/>
        </Button>
      </PopoverTrigger>
      <PopoverContent className="compare-menu" align="end">
        {mobile && other && (
          <Button variant="ghost" onClick={() => { setMore(false); compare(run, other); }}>
            与另一版本并排对比
          </Button>
        )}
        <Button variant="ghost" onClick={() => { setMore(false); setInfo(true); }}>
          运行信息
        </Button>
        <Button className="owner-only" variant="ghost" onClick={() => { setMore(false); setLogs(true); }}>
          运行日志
        </Button>
        {revision && (
          <Button variant="ghost" onClick={() => { setMore(false); setSkill(true); }}>
            Skill 详情
          </Button>
        )}
        {file && (
          <>
            <Button variant="ghost" onClick={() => { setMore(false); setPptx(!pptx); }}>
              {pptx ? '查看页图' : 'PPTX 预览'}
            </Button>
            <a className="menu-download" href={url(file.id, true)} onClick={() => setMore(false)}>
              下载 PPTX
            </a>
          </>
        )}
        {xlsxFile && (
          <a className="menu-download" href={url(xlsxFile.id, true)} onClick={() => setMore(false)}>
            下载 Excel
          </a>
        )}
        {run.status === 'running' && (
          <Button className="owner-only" variant="ghost" loading={busy} onClick={() => act(() => api(`/jobs/${run.id}/cancel`, 'POST', {}), () => setMore(false))}>
            取消运行
          </Button>
        )}
      </PopoverContent>
    </Popover>
  );

  const feedbackProps = () => {
    const pageNo = aggregate || pptx ? 0 : page?.number ?? 0;
    const key = `${run.id}:${pageNo}`;
    const blank = { preference: '', text: '', scope: '' };
    return {
      state,
      right: run,
      rightPage: pageNo,
      compactLabels: mobile,
      initialTab: (initialJudge ? 'judge' : 'human') as 'human' | 'judge',
      draft: { ...(drafts[key] ?? blank), scope: pageNo ? scope : 'deck' },
      onDraftChange: ({ scope: next, ...patch }: Partial<FeedbackDraft>) => {
        if (next) setScope(next);
        setDrafts(d => ({ ...d, [key]: { ...(d[key] ?? blank), ...patch } }));
      },
      onRightPage: (p: number) => {
        setIndex(Math.max(0, Math.min(count - 1, p - 1)));
        setAggregate(false);
        setPptx(false);
        if (mobile) setJudge(false);
      },
    };
  };

  const filmstripGrid = (
    <div className="filmstrip">
      {run.pages?.map((p, i) => (
        <button
          className={`thumb ${i === index ? 'selected' : ''}`}
          key={p.number}
          onClick={() => {
            setIndex(i);
            setPagesOpen(false);
          }}
          aria-label={`查看运行第 ${p.number} 页`}
        >
          {p.artifactId ? <img src={url(p.artifactId)} alt="" loading="lazy" decoding="async" onLoad={markTallImage}/> : <span className="thumb-placeholder"/>}
          <span className="thumb-label">{p.number}</span>
        </button>
      ))}
    </div>
  );

  return (
    <Modal
      title={run.label}
      wide
      hideDefaultHeader={mobile}
      className={`artifact-viewer fullbleed-viewer ${mobile ? 'mobile-fullscreen-viewer' : ''}`}
      onClose={close}
      headerActions={
        <>
          <span className="viewer-meta">
            {meta}
            {tone && <span className={`badge ${tone}`}>{statusLabel[run.status] ?? run.status}</span>}
          </span>
          <div className="reader-actions">
            {count > 0 && (
              <>
                <PreviewMode
                  aggregate={aggregate && !pptx}
                  onChange={value => {
                    setAggregate(value);
                    setPptx(false);
                    setPagesOpen(false);
                  }}
                />
                {!aggregate && !pptx && page?.artifactId && (
                  <Button variant="ghost" size="icon" aria-label="全屏沉浸查看" title="全屏沉浸查看" onClick={() => setFullscreen(true)}>
                    <Maximize2 size={16}/>
                  </Button>
                )}
                {canEvaluate && (
                  <Button variant="ghost" className="panel-toggle" aria-expanded={judge} onClick={() => setJudge(!judge)}>
                    <MessageSquare size={15}/>评价
                    {feedbackCount > 0 && <span className="nav-pill-count">{feedbackCount}</span>}
                  </Button>
                )}
                <Button variant="ghost" disabled={!other} onClick={() => other && compare(run, other)}>
                  对比<ChevronRight size={15}/>
                </Button>
              </>
            )}
            {moreMenu}
          </div>
        </>
      }
    >
      {/* 移动端专属 iOS 单行原生顶栏：左侧关闭、居中标题与小字元信息、右侧全屏与更多菜单 */}
      {mobile && (
        <header className="ios-viewer-topbar">
          <button type="button" className="ios-nav-btn" aria-label="关闭弹窗" onClick={close}>
            <X size={20}/>
          </button>
          <div className="ios-viewer-title">
            <strong>{run.label}</strong>
            <span>
              {meta}
              {tone ? ` · ${statusLabel[run.status] ?? run.status}` : ''}
            </span>
          </div>
          <div className="ios-viewer-top-right">
            {!aggregate && !pptx && page?.artifactId && (
              <button type="button" className="ios-nav-btn" aria-label="全屏沉浸查看" title="全屏沉浸查看" onClick={() => setFullscreen(true)}>
                <Maximize2 size={17}/>
              </button>
            )}
            {moreMenu}
          </div>
        </header>
      )}

      <ErrorMessage error={error}/>
      {run.error && count > 0 && <p className="error">{run.error}</p>}

      <div className="viewer-body">
        <div className="viewer-main">
          <div className={`viewer-canvas ${pptx || aggregate ? 'scroll' : 'zoom-host'} ${mobile && judge ? 'sheet-open' : ''}`}>
            {pptx && file ? (
              <PptxPreview artifact={file}/>
            ) : aggregate ? (
              <SlideContactSheet
                pages={run.pages ?? []}
                label={run.label}
                onSelect={i => {
                  setIndex(i);
                  setAggregate(false);
                }}
              />
            ) : page?.artifactId ? (
              <>
                <ZoomStage
                  src={url(page.artifactId)}
                  alt={`第 ${page.number} 页：${page.title}`}
                  controlsPlacement="none"
                  onControlsChange={setZoomHandle}
                  resetKey={`${run.id}-${index}`}
                  onSwipePage={stepPage}
                />
                {!mobile && index > 0 && (
                  <button type="button" className="stage-edge-arrow prev" aria-label="上一页" onClick={() => stepPage(-1)}>
                    <ChevronLeft size={20}/>
                  </button>
                )}
                {!mobile && index < count - 1 && (
                  <button type="button" className="stage-edge-arrow next" aria-label="下一页" onClick={() => stepPage(1)}>
                    <ChevronRight size={20}/>
                  </button>
                )}
              </>
            ) : count ? (
              <div className="large-empty">
                <FileText/>
                <p>这一页没有截图，可在更多菜单里预览或下载。</p>
              </div>
            ) : (
              <div className="large-empty viewer-failed">
                <FileText/>
                {run.error ? (
                  <>
                    <strong>{run.error}</strong>
                    <p>完整过程在更多菜单的运行日志里。</p>
                  </>
                ) : (
                  <p>暂无页面产物。执行状态与回收结果由 Claude Code 更新。</p>
                )}
              </div>
            )}
          </div>

          {/* 桌面底部轻量页码条：把缩放控件放进页脚，绝不悬浮遮挡预览图 */}
          {!mobile && !aggregate && !pptx && !!count && (
            <div className="page-navigation viewer-nav">
              <Popover open={pagesOpen} onOpenChange={setPagesOpen}>
                <PopoverTrigger>
                  <button className="page-caption" aria-label="选择产物页面">
                    <span>
                      {String(index + 1).padStart(2, '0')} / {count}
                    </span>
                    <p>{page?.title}</p>
                    <ChevronDown size={14}/>
                  </button>
                </PopoverTrigger>
                <PopoverContent className="page-index-popover" side="top" align="start">
                  {filmstripGrid}
                </PopoverContent>
              </Popover>
              {zoomHandle && page?.artifactId && (
                <ZoomInlineControls
                  scale={zoomHandle.scale}
                  fitMode={zoomHandle.fitMode}
                  isTall={zoomHandle.isTall}
                  onZoomOut={zoomHandle.zoomOut}
                  onZoomIn={zoomHandle.zoomIn}
                  onReset={zoomHandle.reset}
                  onToggleFit={zoomHandle.toggleFitMode}
                  onFullscreen={() => setFullscreen(true)}
                />
              )}
              <div className="viewer-nav-arrows">
                <Button variant="ghost" size="icon" aria-label="上一页产物" disabled={index <= 0} onClick={() => stepPage(-1)}>
                  <ChevronLeft size={18}/>
                </Button>
                <Button variant="ghost" size="icon" aria-label="下一页产物" disabled={index >= count - 1} onClick={() => stepPage(1)}>
                  <ChevronRight size={18}/>
                </Button>
              </div>
            </div>
          )}

          {/* 移动端拇指区 iOS 底部工具条（全屏收进顶栏，底栏宽松不换行） */}
          {mobile && count > 0 && (
            <footer className="ios-viewer-dock">
              <PreviewMode
                aggregate={aggregate && !pptx}
                onChange={value => {
                  setAggregate(value);
                  setPptx(false);
                }}
              />
              {!aggregate && !pptx && (
                <button type="button" className="ios-dock-page" onClick={() => setPagesOpen(true)} aria-label="选择页码">
                  <span>
                    {String(index + 1).padStart(2, '0')}/{count}
                  </span>
                  <ChevronDown size={13}/>
                </button>
              )}
              <div className="ios-dock-right">
                {other && (
                  <button type="button" className="ios-dock-icon" aria-label="并排对比" title="并排对比" onClick={() => compare(run, other)}>
                    <Columns2 size={16}/>
                  </button>
                )}
                {canEvaluate && (
                  <button
                    type="button"
                    className={`ios-dock-primary ${judge ? 'active' : ''}`}
                    aria-expanded={judge}
                    onClick={() => setJudge(!judge)}
                  >
                    <MessageSquare size={14}/>
                    <span>评价</span>
                    {feedbackCount > 0 && <em>{feedbackCount}</em>}
                  </button>
                )}
              </div>
            </footer>
          )}
        </div>

        {/* 桌面右侧固定检查器 */}
        {canEvaluate && !mobile && judge && <div className="viewer-judge"><FeedbackPanel key={run.id} {...feedbackProps()}/></div>}
      </div>

      {/* 移动端半屏/全屏可拖拽评论抽屉：我的评价与裁判切换直接融合在顶部 Header */}
      {canEvaluate && mobile && (
        <FeedbackBottomSheet key={run.id} open={judge} initialDetent="half" onClose={() => setJudge(false)} {...feedbackProps()}/>
      )}

      {/* 移动端页面缩略图抽屉 */}
      {mobile && (
        <BottomSheet open={pagesOpen} title={`全部页面 · ${count}`} initialDetent="tall" onClose={() => setPagesOpen(false)}>
          <div className="ios-sheet-filmstrip">{filmstripGrid}</div>
        </BottomSheet>
      )}

      {/* 全屏沉浸灯箱 */}
      {fullscreen && run.pages && (
        <ArtifactLightbox mode="single" run={run} pages={run.pages} index={index} onIndexChange={setIndex} onClose={() => setFullscreen(false)}/>
      )}

      {logs && <LogDialog id={run.id} close={() => setLogs(false)}/>}
      {skill && revision && <VersionDiffDialog state={state} detailId={revision.id} close={() => setSkill(false)}/>}
      {info && (
        <Modal title="运行信息" onClose={() => setInfo(false)}>
          <dl className="run-info-list">
            <dt>页图来源</dt>
            <dd>{run.render ? `${run.render.renderer} ${run.render.rendererVersion} 本机补充渲染，非原始在线截图` : '原始交付（缺图不补猜）'}</dd>
            <dt>运行 ID</dt>
            <dd>{run.id}</dd>
            <dt>模型</dt>
            <dd>{run.model || '未知'}</dd>
            <dt>环境</dt>
            <dd>{run.environment || '未知'}</dd>
            <dt>{run.phases ? '生成阶段用时' : '耗时'}</dt>
            <dd>
              {durationLabel(run.durationMs)}
              {run.phases && '（含排队与观察延迟）'}
            </dd>
            <dt>提示词</dt>
            <dd>{state.cases.find(c => c.id === run.caseId)?.prompt || '未记录'}</dd>
            <dt>时间</dt>
            <dd>{new Date(run.createdAt).toLocaleString('zh-CN')}</dd>
            <dt>模型费用估值</dt>
            <dd>{run.cost == null ? '未知' : `$${run.cost.toFixed(3)}`}</dd>
          </dl>
          {run.phases && (
            <section className="run-info-section">
              <h3>执行阶段</h3>
              {Object.entries(run.phases).map(([phase, value]) => (
                <p className="run-check-detail" key={phase}>
                  <strong>{{ install: '安装', generate: '生成', collect: '收集' }[phase] || phase}</strong> · {statusLabel[value.status] || value.status} · {durationLabel(value.durationMs)}
                  {value.error && <span> · {value.error}</span>}
                </p>
              ))}
            </section>
          )}
          {run.checks?.map(c => (
            <p className="run-check-detail" key={c.name}>
              <strong>{c.name}</strong>：{c.detail}
            </p>
          ))}
        </Modal>
      )}
    </Modal>
  );
}
