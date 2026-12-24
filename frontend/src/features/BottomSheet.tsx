import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Check, Plus, X } from 'lucide-react';
import type { Case, Project, State } from '../types';

export type SheetDetent = 'half' | 'tall' | 'full';

/**
 * iOS 原生手感底部抽屉（遵循 Apple HIG Sheets 规范）：
 * - 顶部 Grabber 指示条，支持拖拽在默认档位与「全屏 (93dvh)」间切换，下拉直接关闭
 * - 点击 Grabber 在当前默认档位与全屏间循环切换
 * - 评论抽屉默认 70dvh（上方仍可看清产物），切换用例/页码抽屉默认 80dvh
 */
export function BottomSheet({
  open,
  title,
  initialDetent = 'half',
  allowDetents = true,
  headerLeft,
  headerRight,
  onClose,
  children,
}: {
  open: boolean;
  title?: string;
  initialDetent?: SheetDetent;
  allowDetents?: boolean;
  headerLeft?: ReactNode;
  headerRight?: ReactNode;
  onClose: () => void;
  children: ReactNode;
}) {
  const [detent, setDetent] = useState<SheetDetent>(initialDetent);
  const [dragY, setDragY] = useState(0);
  const [dragging, setDragging] = useState(false);
  const dragRef = useRef<{ startY: number; startTime: number } | null>(null);

  useEffect(() => {
    if (open) {
      setDetent(initialDetent);
      setDragY(0);
      setDragging(false);
    }
  }, [open, initialDetent]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;

  const onHandleDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement).closest('button:not(.sheet-grabber)')) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    dragRef.current = { startY: e.clientY, startTime: Date.now() };
    setDragging(true);
  };

  const onHandleMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!dragRef.current) return;
    const dy = e.clientY - dragRef.current.startY;
    // 向上拉带轻微阻尼
    setDragY(dy < 0 ? dy * 0.35 : dy);
  };

  const onHandleUp = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!dragRef.current) return;
    const dy = e.clientY - dragRef.current.startY;
    const dt = Math.max(1, Date.now() - dragRef.current.startTime);
    const velocity = dy / dt;
    dragRef.current = null;
    setDragging(false);
    setDragY(0);

    if (dy > 90 || velocity > 0.45) {
      if (allowDetents && detent === 'full' && initialDetent !== 'full' && dy < 220 && velocity < 0.85) {
        setDetent(initialDetent);
      } else {
        onClose();
      }
    } else if (allowDetents && (dy < -50 || velocity < -0.35)) {
      setDetent('full');
    }
  };

  return createPortal(
    <div className="ios-sheet-root" role="dialog" aria-modal="true" aria-label={title || '面板'}>
      <button type="button" className="ios-sheet-backdrop" aria-label="关闭面板" onClick={onClose}/>
      <div
        className={`ios-sheet detent-${detent} ${dragging ? 'is-dragging' : ''}`}
        style={dragY ? { transform: `translate3d(0, ${dragY}px, 0)` } : undefined}
      >
        <div
          className="ios-sheet-handle"
          onPointerDown={onHandleDown}
          onPointerMove={onHandleMove}
          onPointerUp={onHandleUp}
          onPointerCancel={onHandleUp}
        >
          <button
            type="button"
            className="sheet-grabber"
            aria-label={allowDetents ? (detent === 'full' ? '收起到默认高度' : '展开为全屏面板') : '拖动关闭'}
            onClick={() => allowDetents && setDetent(d => (d === 'full' ? (initialDetent === 'full' ? 'half' : initialDetent) : 'full'))}
          >
            <span/>
          </button>
          {(title || headerLeft || headerRight) && (
            <div className="ios-sheet-bar">
              {headerLeft ? <div className="ios-sheet-bar-left">{headerLeft}</div> : title && <strong>{title}</strong>}
              <div className="ios-sheet-bar-right">
                {headerRight}
                <button type="button" className="ios-sheet-close" aria-label="关闭" onClick={onClose}>
                  <X size={18}/>
                </button>
              </div>
            </div>
          )}
        </div>
        <div className="ios-sheet-content">{children}</div>
      </div>
    </div>,
    document.body
  );
}

/**
 * 移动端原生用例与项目选择抽屉：替代窄屏里笨重的侧边抽屉，单手拇指即可快速切换项目和用例。
 */
export function CasePickerSheet({
  open,
  onClose,
  projects,
  currentProject,
  onSwitchProject,
  cases,
  state,
  runCountByCase,
  currentCaseId,
  allCases,
  onSelectCase,
  onNewCase,
  canSwitchProject = true,
}: {
  open: boolean;
  onClose: () => void;
  projects: Project[];
  currentProject: Project;
  onSwitchProject: (id: string) => void;
  cases: Case[];
  state: State;
  runCountByCase?: Map<string, number>;
  currentCaseId?: string;
  allCases: boolean;
  onSelectCase: (id: string) => void;
  onNewCase?: () => void;
  canSwitchProject?: boolean;
}) {
  return (
    <BottomSheet
      open={open}
      onClose={onClose}
      title="切换用例"
      initialDetent="tall"
      headerRight={
        onNewCase ? (
          <button
            type="button"
            className="ios-sheet-action"
            onClick={() => { onClose(); onNewCase(); }}
          >
            <Plus size={16}/>新建
          </button>
        ) : undefined
      }
    >
      <div className="case-picker-body">
        {canSwitchProject && projects.length > 1 && (
          <div className="case-picker-section">
            <span className="case-picker-label">项目</span>
            <div className="case-picker-chips">
              {projects.map(p => (
                <button
                  key={p.id}
                  type="button"
                  className={`case-picker-chip ${p.id === currentProject.id ? 'active' : ''}`}
                  onClick={() => { onSwitchProject(p.id); onClose(); }}
                >
                  {p.name}
                </button>
              ))}
            </div>
          </div>
        )}
        <div className="case-picker-section">
          <span className="case-picker-label">用例 · {cases.length}</span>
          <div className="case-picker-list">
            {cases.length > 1 && (
              <button
                type="button"
                className={`case-picker-row ${allCases ? 'active' : ''}`}
                onClick={() => { onSelectCase('all'); onClose(); }}
              >
                <span className="case-picker-name">全部用例</span>
                <span className="case-picker-count">{state.runs.length}</span>
                {allCases && <Check size={16} className="case-picker-check"/>}
              </button>
            )}
            {cases.map(c => {
              const active = !allCases && currentCaseId === c.id;
              const runCount = runCountByCase ? (runCountByCase.get(c.id) ?? 0) : state.runs.filter(r => r.caseId === c.id).length;
              return (
                <button
                  key={c.id}
                  type="button"
                  className={`case-picker-row ${active ? 'active' : ''}`}
                  onClick={() => { onSelectCase(c.id); onClose(); }}
                >
                  <span className="case-picker-name">{c.name}</span>
                  <span className="case-picker-count">{runCount}</span>
                  {active && <Check size={16} className="case-picker-check"/>}
                </button>
              );
            })}
          </div>
        </div>
      </div>
    </BottomSheet>
  );
}
