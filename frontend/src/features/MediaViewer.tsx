import { useCallback, useEffect, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent, type ReactNode, type WheelEvent as ReactWheelEvent } from 'react';
import { createPortal } from 'react-dom';
import { ChevronLeft, ChevronRight, Columns2, Expand, Layers, Maximize2, Minimize2, Minus, Plus, RotateCcw, X } from 'lucide-react';
import { isTallImage, markTallImage, useArtifactUrl } from '../api';
import type { Page, Run } from '../types';

type Point = { x: number; y: number };
type FitMode = 'contain' | 'width';

export interface ZoomControlsHandle {
  scale: number;
  fitMode: FitMode;
  isTall: boolean;
  zoomIn: () => void;
  zoomOut: () => void;
  reset: () => void;
  toggleFitMode: () => void;
}

interface ZoomStageProps {
  src: string;
  alt: string;
  className?: string;
  /**
   * 缩放条展示方式：
   * - 'dock'（默认）：放到图片画布下方独立轻量条内，绝不悬浮遮挡图片内容
   * - 'none'：画布内不渲染任何按钮，由外部顶栏/底栏渲染（通过 onControlsChange 驱动）
   */
  controlsPlacement?: 'dock' | 'none';
  /** 外部全屏入口回调 */
  onOpenFullscreen?: () => void;
  /** 单指在 1x 下左右滑切换页面 */
  onSwipePage?: (delta: -1 | 1) => void;
  /** 单击空白或 1x 图片时触发（用于灯箱显隐 HUD） */
  onTapStage?: () => void;
  /** 受控外部缩放状态（用于双栏同步缩放） */
  externalTransform?: { scale: number; x: number; y: number } | null;
  onTransformChange?: (t: { scale: number; x: number; y: number }) => void;
  /** 把当前缩放状态与操作句柄暴露给外部底栏，避免任何悬浮物遮挡图片 */
  onControlsChange?: (handle: ZoomControlsHandle) => void;
  /** 用于切换图片时重置缩放的 key */
  resetKey?: string | number;
  /** 暗色全屏沉浸模式 */
  darkStage?: boolean;
  /** 额外操作按钮（放在底部非遮挡控制条内） */
  extraControls?: ReactNode;
}

const MIN_SCALE = 1;
const MAX_SCALE = 5;

function clamp(v: number, min: number, max: number) {
  return Math.max(min, Math.min(max, v));
}

/**
 * 原生级可缩放/拖拽/捏合/双击放大的产物画布（零遮挡设计）：
 * - 图片预览区完全纯净，绝不在图像上盖任何悬浮按钮或提示条
 * - 支持双指捏合、触控板 Ctrl/⌘+滚轮、双击 1×↔2.2×、拖拽平移、1× 下单指左右滑动翻页
 * - 自动识别超长竖图（如 Excel 拼接长表），支持一键切换「适应宽度」纵向滚动
 */
export function ZoomStage({
  src,
  alt,
  className = '',
  controlsPlacement = 'none',
  onOpenFullscreen,
  onSwipePage,
  onTapStage,
  externalTransform,
  onTransformChange,
  onControlsChange,
  resetKey,
  darkStage = false,
  extraControls,
}: ZoomStageProps) {
  const stageRef = useRef<HTMLDivElement>(null);
  const imgRef = useRef<HTMLImageElement>(null);
  const [natural, setNatural] = useState<{ w: number; h: number }>({ w: 16, h: 9 });
  const [fitMode, setFitMode] = useState<FitMode>('contain');
  const [scale, setScale] = useState(1);
  const [pos, setPos] = useState<Point>({ x: 0, y: 0 });
  const [dragging, setDragging] = useState(false);
  const [swipeOffset, setSwipeOffset] = useState(0);

  const stateRef = useRef({ scale: 1, x: 0, y: 0 });
  const pointers = useRef<Map<number, Point>>(new Map());
  const gesture = useRef<{
    type: 'none' | 'pan' | 'pinch' | 'swipe';
    startX: number;
    startY: number;
    originX: number;
    originY: number;
    startScale: number;
    startDist: number;
    startMid: Point;
    moved: boolean;
    time: number;
  }>({ type: 'none', startX: 0, startY: 0, originX: 0, originY: 0, startScale: 1, startDist: 0, startMid: { x: 0, y: 0 }, moved: false, time: 0 });
  const lastTap = useRef<{ time: number; x: number; y: number }>({ time: 0, x: 0, y: 0 });
  const tapTimer = useRef<number | null>(null);
  const manualFitRef = useRef(false);

  // 按当前预览舞台的真实高宽比判断：只要图片比舞台更高（contain 会压缩宽度产生左右白边），就自动切到适应宽度 + 纵向滚动。
  const exceedsStage = useCallback((w: number, h: number) => {
    if (w <= 0 || h <= 0) return false;
    const stage = stageRef.current;
    if (stage && stage.clientWidth > 0 && stage.clientHeight > 0) {
      const stageAspect = stage.clientHeight / stage.clientWidth;
      return h / w > stageAspect * 1.06;
    }
    return isTallImage(w, h);
  }, []);

  const isTall = exceedsStage(natural.w, natural.h);

  const boundPosition = useCallback((nextScale: number, nx: number, ny: number): Point => {
    const stage = stageRef.current;
    const img = imgRef.current;
    if (!stage || !img || nextScale <= 1.001) return { x: 0, y: 0 };
    const sr = stage.getBoundingClientRect();
    const baseW = img.offsetWidth || sr.width;
    const baseH = img.offsetHeight || sr.height;
    const maxX = Math.max(0, (baseW * nextScale - sr.width) / 2 + 24);
    const maxY = Math.max(0, (baseH * nextScale - sr.height) / 2 + 24);
    return { x: clamp(nx, -maxX, maxX), y: clamp(ny, -maxY, maxY) };
  }, []);

  const commit = useCallback((nextScale: number, nx: number, ny: number, notify = true) => {
    const s = clamp(nextScale, MIN_SCALE, MAX_SCALE);
    const bounded = boundPosition(s, nx, ny);
    stateRef.current = { scale: s, x: bounded.x, y: bounded.y };
    setScale(s);
    setPos(bounded);
    if (notify) onTransformChange?.({ scale: s, x: bounded.x, y: bounded.y });
  }, [boundPosition, onTransformChange]);

  const resetZoom = useCallback((nextFit: FitMode = 'contain') => {
    setFitMode(nextFit);
    setSwipeOffset(0);
    commit(1, 0, 0);
  }, [commit]);

  const stepZoom = useCallback((delta: number) => {
    if (fitMode === 'width' && delta < 0) {
      resetZoom('contain');
      return;
    }
    if (fitMode === 'width') setFitMode('contain');
    const next = clamp(Math.round((stateRef.current.scale + delta) * 10) / 10, MIN_SCALE, MAX_SCALE);
    if (next <= 1.01) commit(1, 0, 0);
    else commit(next, stateRef.current.x * (next / stateRef.current.scale), stateRef.current.y * (next / stateRef.current.scale));
  }, [fitMode, resetZoom, commit]);

  const toggleFitMode = useCallback(() => {
    manualFitRef.current = true;
    if (fitMode === 'width') {
      resetZoom('contain');
    } else {
      setFitMode('width');
      commit(1, 0, 0);
    }
  }, [fitMode, resetZoom, commit]);

  useEffect(() => {
    onControlsChange?.({
      scale,
      fitMode,
      isTall,
      zoomIn: () => stepZoom(0.6),
      zoomOut: () => stepZoom(-0.5),
      reset: () => resetZoom(isTall ? 'width' : 'contain'),
      toggleFitMode,
    });
  }, [scale, fitMode, isTall, stepZoom, resetZoom, toggleFitMode, onControlsChange]);

  const applyNatural = useCallback((w: number, h: number) => {
    setNatural({ w, h });
    if (!manualFitRef.current) {
      setFitMode(exceedsStage(w, h) ? 'width' : 'contain');
    }
  }, [exceedsStage]);

  useEffect(() => {
    manualFitRef.current = false;
    setSwipeOffset(0);
    stateRef.current = { scale: 1, x: 0, y: 0 };
    setScale(1);
    setPos({ x: 0, y: 0 });
    if (stageRef.current) stageRef.current.scrollTop = 0;
    const img = imgRef.current;
    if (img && img.complete && img.naturalWidth > 0) {
      applyNatural(img.naturalWidth, img.naturalHeight);
    } else {
      setFitMode('contain');
    }
  }, [src, resetKey, applyNatural]);

  useEffect(() => {
    if (!externalTransform) return;
    if (
      Math.abs(externalTransform.scale - stateRef.current.scale) > 0.005 ||
      Math.abs(externalTransform.x - stateRef.current.x) > 0.5 ||
      Math.abs(externalTransform.y - stateRef.current.y) > 0.5
    ) {
      commit(externalTransform.scale, externalTransform.x, externalTransform.y, false);
    }
  }, [externalTransform, commit]);

  useEffect(() => () => {
    if (tapTimer.current) window.clearTimeout(tapTimer.current);
  }, []);

  const zoomAtPoint = useCallback((targetScale: number, clientX: number, clientY: number) => {
    const stage = stageRef.current;
    if (!stage) {
      commit(targetScale, 0, 0);
      return;
    }
    const rect = stage.getBoundingClientRect();
    const cx = clientX - (rect.left + rect.width / 2);
    const cy = clientY - (rect.top + rect.height / 2);
    const prev = stateRef.current;
    const clamped = clamp(targetScale, MIN_SCALE, MAX_SCALE);
    if (clamped <= 1.001) {
      commit(1, 0, 0);
      return;
    }
    const ratio = clamped / prev.scale;
    const nx = cx - (cx - prev.x) * ratio;
    const ny = cy - (cy - prev.y) * ratio;
    commit(clamped, nx, ny);
  }, [commit]);

  const handleWheel = useCallback((e: ReactWheelEvent<HTMLDivElement>) => {
    if (fitMode === 'width' && !e.ctrlKey && !e.metaKey) return;
    const isPinch = e.ctrlKey || e.metaKey;
    if (isPinch) {
      e.preventDefault();
      const factor = Math.exp(-e.deltaY * 0.008);
      zoomAtPoint(stateRef.current.scale * factor, e.clientX, e.clientY);
      return;
    }
    if (stateRef.current.scale > 1.01) {
      e.preventDefault();
      commit(stateRef.current.scale, stateRef.current.x - e.deltaX, stateRef.current.y - e.deltaY);
    }
  }, [fitMode, zoomAtPoint, commit]);

  const handlePointerDown = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement).closest('button')) return;
    if (fitMode === 'width' && e.pointerType === 'touch') return;
    e.currentTarget.setPointerCapture(e.pointerId);
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const pts = Array.from(pointers.current.values());
    if (pts.length === 2) {
      const dist = Math.hypot(pts[1].x - pts[0].x, pts[1].y - pts[0].y);
      const mid = { x: (pts[0].x + pts[1].x) / 2, y: (pts[0].y + pts[1].y) / 2 };
      gesture.current = {
        type: 'pinch',
        startX: mid.x,
        startY: mid.y,
        originX: stateRef.current.x,
        originY: stateRef.current.y,
        startScale: stateRef.current.scale,
        startDist: Math.max(10, dist),
        startMid: mid,
        moved: true,
        time: Date.now(),
      };
      setDragging(true);
    } else if (pts.length === 1) {
      gesture.current = {
        type: stateRef.current.scale > 1.01 ? 'pan' : (e.pointerType === 'touch' && onSwipePage ? 'swipe' : 'none'),
        startX: e.clientX,
        startY: e.clientY,
        originX: stateRef.current.x,
        originY: stateRef.current.y,
        startScale: stateRef.current.scale,
        startDist: 0,
        startMid: { x: e.clientX, y: e.clientY },
        moved: false,
        time: Date.now(),
      };
      if (stateRef.current.scale > 1.01) setDragging(true);
    }
  }, [fitMode, onSwipePage]);

  const handlePointerMove = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    if (!pointers.current.has(e.pointerId)) return;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const pts = Array.from(pointers.current.values());
    const g = gesture.current;

    if (pts.length === 2 && g.type === 'pinch') {
      const dist = Math.hypot(pts[1].x - pts[0].x, pts[1].y - pts[0].y);
      const mid = { x: (pts[0].x + pts[1].x) / 2, y: (pts[0].y + pts[1].y) / 2 };
      const nextScale = clamp(g.startScale * (dist / g.startDist), MIN_SCALE, MAX_SCALE);
      const stage = stageRef.current;
      if (stage) {
        const rect = stage.getBoundingClientRect();
        const cx = g.startMid.x - (rect.left + rect.width / 2);
        const cy = g.startMid.y - (rect.top + rect.height / 2);
        const ratio = nextScale / g.startScale;
        const nx = cx - (cx - g.originX) * ratio + (mid.x - g.startMid.x);
        const ny = cy - (cy - g.originY) * ratio + (mid.y - g.startMid.y);
        commit(nextScale, nx, ny);
      }
      return;
    }

    if (pts.length === 1) {
      const dx = e.clientX - g.startX;
      const dy = e.clientY - g.startY;
      if (Math.hypot(dx, dy) > 6) g.moved = true;
      if (g.type === 'pan' && stateRef.current.scale > 1.01) {
        commit(stateRef.current.scale, g.originX + dx, g.originY + dy);
      } else if (g.type === 'swipe' && onSwipePage) {
        if (Math.abs(dx) > Math.abs(dy) * 1.15) {
          setDragging(true);
          setSwipeOffset(clamp(dx, -160, 160));
        }
      }
    }
  }, [commit, onSwipePage]);

  const handlePointerEnd = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    if (!pointers.current.has(e.pointerId)) return;
    pointers.current.delete(e.pointerId);
    const g = gesture.current;

    if (pointers.current.size === 0) {
      setDragging(false);
      if (g.type === 'swipe' && onSwipePage) {
        const dx = e.clientX - g.startX;
        const dt = Math.max(1, Date.now() - g.time);
        const velocity = Math.abs(dx) / dt;
        if (Math.abs(dx) > 56 || (Math.abs(dx) > 24 && velocity > 0.35)) {
          onSwipePage(dx < 0 ? 1 : -1);
        }
        setSwipeOffset(0);
      } else if (!g.moved && g.type !== 'pinch') {
        const now = Date.now();
        const isDouble = now - lastTap.current.time < 290 && Math.hypot(e.clientX - lastTap.current.x, e.clientY - lastTap.current.y) < 36;
        if (isDouble) {
          if (tapTimer.current) window.clearTimeout(tapTimer.current);
          lastTap.current = { time: 0, x: 0, y: 0 };
          if (stateRef.current.scale > 1.05) {
            commit(1, 0, 0);
          } else {
            zoomAtPoint(isTall ? 2.4 : 2.2, e.clientX, e.clientY);
          }
        } else {
          lastTap.current = { time: now, x: e.clientX, y: e.clientY };
          if (onTapStage) {
            tapTimer.current = window.setTimeout(() => onTapStage(), 220);
          }
        }
      }
      gesture.current.type = 'none';
    }
  }, [commit, isTall, onSwipePage, onTapStage, zoomAtPoint]);

  const ratio = natural.w / Math.max(1, natural.h);
  const zoomed = scale > 1.01;
  const transformStyle: CSSProperties = fitMode === 'width'
    ? {}
    : {
        transform: `translate3d(${pos.x + swipeOffset}px, ${pos.y}px, 0) scale(${scale})`,
        transition: dragging ? 'none' : 'transform 220ms cubic-bezier(.22, 1, .36, 1)',
      };

  const stageEl = (
    <div
      ref={stageRef}
      className={`zoom-stage ${fitMode === 'width' ? 'fit-width' : ''} ${zoomed ? 'is-zoomed' : ''} ${dragging ? 'is-dragging' : ''} ${darkStage ? 'dark-stage' : ''} ${className}`}
      onWheel={handleWheel}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={handlePointerEnd}
      onPointerCancel={handlePointerEnd}
      onClick={e => {
        if (fitMode === 'width' && onTapStage && !(e.target as HTMLElement).closest('button')) {
          onTapStage();
        }
      }}
    >
      <div className="zoom-stage-inner" style={transformStyle}>
        <img
          ref={imgRef}
          className={`zoom-stage-img ${fitMode === 'width' ? 'fit-width-img' : ''}`}
          style={{ '--ar': ratio } as CSSProperties}
          src={src}
          alt={alt}
          draggable={false}
          onLoad={e => {
            const w = e.currentTarget.naturalWidth || 16;
            const h = e.currentTarget.naturalHeight || 9;
            applyNatural(w, h);
          }}
        />
      </div>
    </div>
  );

  if (controlsPlacement === 'none') return stageEl;

  return (
    <div className={`zoom-stage-shell ${darkStage ? 'dark-stage' : ''}`}>
      {stageEl}
      <div className="zoom-inline-bar">
        <ZoomInlineControls
          scale={scale}
          fitMode={fitMode}
          isTall={isTall}
          dark={darkStage}
          onZoomOut={() => stepZoom(-0.5)}
          onZoomIn={() => stepZoom(0.6)}
          onReset={() => resetZoom('contain')}
          onToggleFit={toggleFitMode}
          onFullscreen={onOpenFullscreen}
          extra={extraControls}
        />
      </div>
    </div>
  );
}

/** 轻量内联缩放控件：放在页脚/顶栏里，绝不悬浮遮挡预览图。 */
export function ZoomInlineControls({
  scale,
  fitMode,
  isTall,
  dark = false,
  onZoomOut,
  onZoomIn,
  onReset,
  onToggleFit,
  onFullscreen,
  extra,
}: {
  scale: number;
  fitMode: FitMode;
  isTall: boolean;
  dark?: boolean;
  onZoomOut: () => void;
  onZoomIn: () => void;
  onReset: () => void;
  onToggleFit: () => void;
  onFullscreen?: () => void;
  extra?: ReactNode;
}) {
  const zoomed = scale > 1.01;
  return (
    <div className={`zoom-inline-controls ${dark ? 'is-dark' : ''}`}>
      <button type="button" className="zoom-inline-btn" aria-label="缩小" title="缩小" disabled={scale <= 1.01 && fitMode !== 'width'} onClick={onZoomOut}>
        <Minus size={14}/>
      </button>
      <button type="button" className="zoom-inline-label" aria-label="重置缩放" title="点击复位" onClick={onReset}>
        {fitMode === 'width' ? '适宽' : `${Math.round(scale * 100)}%`}
      </button>
      <button type="button" className="zoom-inline-btn" aria-label="放大" title="放大" disabled={scale >= MAX_SCALE} onClick={onZoomIn}>
        <Plus size={14}/>
      </button>
      {isTall && (
        <button type="button" className={`zoom-inline-pill ${fitMode === 'width' ? 'active' : ''}`} onClick={onToggleFit}>
          {fitMode === 'width' ? '适应整页' : '适应宽度'}
        </button>
      )}
      {(zoomed || fitMode === 'width') && (
        <button type="button" className="zoom-inline-btn" aria-label="还原比例" title="还原比例" onClick={onReset}>
          <RotateCcw size={13}/>
        </button>
      )}
      {extra}
      {onFullscreen && (
        <button type="button" className="zoom-inline-btn" aria-label="沉浸全屏查看" title="沉浸全屏查看" onClick={onFullscreen}>
          <Maximize2 size={14}/>
        </button>
      )}
    </div>
  );
}

interface SingleLightboxProps {
  mode: 'single';
  run: Run;
  pages: Page[];
  index: number;
  onIndexChange: (index: number) => void;
  onClose: () => void;
}

interface CompareLightboxProps {
  mode: 'compare';
  runs: [Run, Run];
  indices: [number, number];
  initialSide: 0 | 1;
  synced: boolean;
  onNavigate: (side: number, index: number) => void;
  onClose: () => void;
}

export type ArtifactLightboxProps = SingleLightboxProps | CompareLightboxProps;

/**
 * 全屏沉浸式产物灯箱：
 * - 图片区域完全纯净无悬浮遮挡；缩放与 A/B 切换工具条整合在底部胶片栏上方
 * - 单击图片可隐藏顶底栏，获得 100% 沉浸视角
 */
export function ArtifactLightbox(props: ArtifactLightboxProps) {
  const url = useArtifactUrl();
  const [chromeVisible, setChromeVisible] = useState(true);
  const [activeSide, setActiveSide] = useState<0 | 1>(props.mode === 'compare' ? props.initialSide : 0);
  const [splitCompare, setSplitCompare] = useState(false);
  const [sharedTransform, setSharedTransform] = useState<{ scale: number; x: number; y: number } | null>(null);
  const [zoomHandle, setZoomHandle] = useState<ZoomControlsHandle | null>(null);
  const spaceHoldRef = useRef<0 | 1 | null>(null);

  const isCompare = props.mode === 'compare';
  const currentRun = isCompare ? props.runs[activeSide] : props.run;
  const currentPages = isCompare ? (props.runs[activeSide].pages ?? []) : props.pages;
  const currentIndex = isCompare ? props.indices[activeSide] : props.index;
  const currentPage = currentPages[currentIndex];
  const otherSide: 0 | 1 = activeSide === 0 ? 1 : 0;

  const stepPage = useCallback((delta: -1 | 1) => {
    if (props.mode === 'single') {
      const next = clamp(props.index + delta, 0, Math.max(0, props.pages.length - 1));
      props.onIndexChange(next);
    } else {
      props.onNavigate(activeSide, props.indices[activeSide] + delta);
    }
  }, [props, activeSide]);

  useEffect(() => {
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        props.onClose();
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault();
        stepPage(-1);
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        stepPage(1);
      } else if (e.key === ' ' && isCompare && !splitCompare && !e.repeat) {
        e.preventDefault();
        spaceHoldRef.current = activeSide;
        setActiveSide(s => (s === 0 ? 1 : 0));
      }
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key === ' ' && isCompare && spaceHoldRef.current !== null) {
        e.preventDefault();
        setActiveSide(spaceHoldRef.current);
        spaceHoldRef.current = null;
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    window.addEventListener('keyup', onKeyUp, true);
    return () => {
      document.body.style.overflow = prevOverflow;
      window.removeEventListener('keydown', onKeyDown, true);
      window.removeEventListener('keyup', onKeyUp, true);
    };
  }, [props, isCompare, splitCompare, activeSide, stepPage]);

  const canPrev = currentIndex > 0;
  const canNext = isCompare
    ? currentIndex < Math.max(props.runs[0].pages?.length ?? 0, props.runs[1].pages?.length ?? 0) - 1
    : currentIndex < currentPages.length - 1;

  const content = (
    <div className={`lightbox-overlay ${chromeVisible ? 'chrome-on' : 'chrome-off'}`} role="dialog" aria-modal="true" aria-label="沉浸式产物预览">
      <header className="lightbox-header">
        <div className="lightbox-title-group">
          <strong className="lightbox-title">
            {isCompare && splitCompare ? `${props.runs[0].label} vs ${props.runs[1].label}` : currentRun.label}
          </strong>
          <span className="lightbox-sub">
            {currentPage ? `第 ${currentPage.number} / ${currentPages.length} 页${currentPage.title ? ` · ${currentPage.title}` : ''}` : `第 ${currentIndex + 1} 页缺失`}
          </span>
        </div>

        {isCompare && (
          <div className="lightbox-compare-controls">
            {!splitCompare && (
              <div className="lightbox-ab-switch" role="tablist" aria-label="切换对比版本">
                <button type="button" role="tab" aria-selected={activeSide === 0} onClick={() => setActiveSide(0)}>
                  <span className="ab-tag">A</span>
                  <span>{props.runs[0].label}</span>
                </button>
                <button type="button" role="tab" aria-selected={activeSide === 1} onClick={() => setActiveSide(1)}>
                  <span className="ab-tag">B</span>
                  <span>{props.runs[1].label}</span>
                </button>
              </div>
            )}
            <button
              type="button"
              className={`lightbox-icon-pill desktop-only-btn ${splitCompare ? 'active' : ''}`}
              title={splitCompare ? '切换为 A/B 单图闪切' : '双栏同步并排放大'}
              onClick={() => { setSplitCompare(v => !v); setSharedTransform(null); }}
            >
              {splitCompare ? <Layers size={15}/> : <Columns2 size={15}/>}
              <span>{splitCompare ? 'A/B 切换' : '并排放大'}</span>
            </button>
          </div>
        )}

        <button type="button" className="lightbox-close" aria-label="退出全屏预览" onClick={props.onClose}>
          <X size={20}/>
        </button>
      </header>

      <div className={`lightbox-body ${isCompare && splitCompare ? 'is-split' : ''}`}>
        {isCompare && splitCompare ? (
          props.runs.map((run, side) => {
            const p = run.pages?.[props.indices[side]];
            return (
              <div className="lightbox-split-pane" key={side}>
                <div className="lightbox-pane-badge">
                  <span className="ab-tag">{side === 0 ? 'A' : 'B'}</span>
                  <span>{run.label}</span>
                  <em>{p ? `${p.number} / ${run.pages?.length ?? 0}` : '无此页'}</em>
                </div>
                {p?.artifactId ? (
                  <ZoomStage
                    src={url(p.artifactId)}
                    alt={`${run.label} 第 ${p.number} 页`}
                    darkStage
                    controlsPlacement="none"
                    onControlsChange={side === 0 ? setZoomHandle : undefined}
                    externalTransform={sharedTransform}
                    onTransformChange={setSharedTransform}
                    resetKey={`${props.indices[0]}-${props.indices[1]}`}
                    onTapStage={() => setChromeVisible(v => !v)}
                  />
                ) : (
                  <div className="lightbox-missing">本版本没有第 {props.indices[side] + 1} 页</div>
                )}
              </div>
            );
          })
        ) : (
          currentPage?.artifactId ? (
            <ZoomStage
              src={url(currentPage.artifactId)}
              alt={`${currentRun.label} 第 ${currentPage.number} 页`}
              darkStage
              controlsPlacement="none"
              onControlsChange={setZoomHandle}
              externalTransform={isCompare ? sharedTransform : undefined}
              onTransformChange={isCompare ? setSharedTransform : undefined}
              resetKey={isCompare ? `${props.indices[0]}-${props.indices[1]}` : currentIndex}
              onSwipePage={stepPage}
              onTapStage={() => setChromeVisible(v => !v)}
            />
          ) : (
            <div className="lightbox-missing" onClick={() => setChromeVisible(v => !v)}>
              {currentRun.label} 没有第 {currentIndex + 1} 页截图
            </div>
          )
        )}

        {canPrev && (
          <button type="button" className="lightbox-arrow prev" aria-label="上一页" onClick={() => stepPage(-1)}>
            <ChevronLeft size={24}/>
          </button>
        )}
        {canNext && (
          <button type="button" className="lightbox-arrow next" aria-label="下一页" onClick={() => stepPage(1)}>
            <ChevronRight size={24}/>
          </button>
        )}
      </div>

      <footer className="lightbox-footer">
        {zoomHandle && (
          <ZoomInlineControls
            scale={zoomHandle.scale}
            fitMode={zoomHandle.fitMode}
            isTall={zoomHandle.isTall}
            dark
            onZoomOut={zoomHandle.zoomOut}
            onZoomIn={zoomHandle.zoomIn}
            onReset={zoomHandle.reset}
            onToggleFit={zoomHandle.toggleFitMode}
            extra={isCompare && !splitCompare ? (
              <button type="button" className="zoom-inline-pill" title="点按或按住空格键瞬切另一版本" onClick={() => setActiveSide(otherSide)}>
                切到 {otherSide === 0 ? 'A' : 'B'} 版
              </button>
            ) : undefined}
          />
        )}
        {currentPages.length > 1 && (
          <div className="lightbox-strip" role="listbox" aria-label="页面缩略图">
            {currentPages.map((p, i) => (
              <button
                key={p.number}
                type="button"
                role="option"
                aria-selected={i === currentIndex}
                className={`lightbox-thumb ${i === currentIndex ? 'active' : ''}`}
                onClick={() => isCompare ? props.onNavigate(activeSide, i) : props.onIndexChange(i)}
                aria-label={`跳到第 ${p.number} 页`}
              >
                {p.artifactId ? <img src={url(p.artifactId)} alt="" loading="lazy" decoding="async" onLoad={markTallImage}/> : <span className="lightbox-thumb-empty">{p.number}</span>}
                <em>{p.number}</em>
              </button>
            ))}
          </div>
        )}
      </footer>
    </div>
  );

  return createPortal(content, document.body);
}

export { Expand, Minimize2 };
