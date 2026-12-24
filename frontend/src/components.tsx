import { useEffect, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Button, Input, Select, Textarea } from '@protohub/ui';
import { X, AlertCircle } from 'lucide-react';
import { Link } from 'react-router';
import { newestFirst, useApi, usePatchState, useProjectId, useRefresh } from './api';
import type { Case, State } from './types';

export function Modal({
  title,
  children,
  onClose,
  wide = false,
  className = '',
  headerActions,
  hideDefaultHeader = false,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  wide?: boolean;
  className?: string;
  headerActions?: ReactNode;
  hideDefaultHeader?: boolean;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        // 如果全屏灯箱或底部抽屉正开着，让更上层先处理 Esc
        if (document.querySelector('.lightbox-overlay, .ios-sheet-root')) return;
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  return createPortal(
    <div
      className={`modal-overlay ${className.includes('mobile-fullscreen-viewer') || className.includes('fullbleed-viewer') ? 'is-fullscreen' : ''}`}
      data-modal-open="true"
      onClick={e => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div role="dialog" aria-modal="true" aria-label={title} className={`modal ${wide ? 'wide' : ''} ${className}`}>
        {!hideDefaultHeader && (
          <div className="modal-heading">
            <h2>{title}</h2>
            {headerActions}
            <Button variant="ghost" size="icon" aria-label="关闭弹窗" onClick={onClose}>
              <X size={19}/>
            </Button>
          </div>
        )}
        {children}
      </div>
    </div>,
    document.body
  );
}

export function ErrorMessage({ error }: { error?: string }) {
  return error ? (
    <div className="error" role="alert">
      <AlertCircle size={17}/>
      <span>{error}</span>
    </div>
  ) : null;
}

export function useAction(options?: { refresh?: boolean }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const refresh = useRefresh();
  async function act(fn: () => Promise<unknown>, done?: () => void) {
    setBusy(true);
    setError('');
    try {
      await fn();
      if (options?.refresh !== false) await refresh();
      done?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, act };
}

export function RunDialog({ state, caseId, close }: { state: State; caseId: string; close: () => void }) {
  const api = useApi();
  const { busy, error, act } = useAction();
  const [revision, setRevision] = useState(state.baselineId || state.revisions.find(v => v.hash)?.id || '');
  const item = state.cases.find(c => c.id === caseId);
  const rev = state.revisions.find(v => v.id === revision);
  const [executor, setExecutor] = useState(state.settings.executor === 'local_cpa' ? 'local_cpa' : 'local');
  const [model, setModel] = useState(state.settings.model);
  return (
    <Modal title="开始一次评测" onClose={close}>
      <label className="field">
        被测版本
        <Select
          ariaLabel="被测版本"
          value={revision}
          onValueChange={setRevision}
          options={newestFirst(state.revisions).map(v => ({
            value: v.id,
            label: v.name,
            disabled: !v.hash,
            title: v.hash ? '' : '历史记录没有完整版本快照',
          }))}
        />
      </label>
      <div className="run-summary">
        <span>一个案例</span>
        <strong>{item?.name}</strong>
        <p>{item?.prompt}</p>
      </div>
      <label className="field">
        执行环境
        <Select
          ariaLabel="执行环境"
          value={executor}
          onValueChange={setExecutor}
          options={[
            { value: 'local', label: '本机 Claude Code' },
            { value: 'local_cpa', label: '本机 Agent SDK · CPA' },
          ]}
        />
      </label>
      <label className="field">
        模型
        <Input value={model} onChange={e => setModel(e.target.value)}/>
      </label>
      <dl className="facts">
        <div>
          <dt>本次范围</dt>
          <dd>1 个版本 × 1 个案例 × 1 次</dd>
        </div>
        <div>
          <dt>模型费用上限</dt>
          <dd>${state.settings.budget}（不含外部生图）</dd>
        </div>
        <div>
          <dt>快照</dt>
          <dd>{rev?.hash.slice(0, 12)}</dd>
        </div>
      </dl>
      <div className="notice">会调用模型、创建飞书在线幻灯片并可能产生生图费用。不会修改原 skill，也不会自动分享产物。</div>
      {!state.settings.generationEnabled && (
        <p className="pause-note">
          真实生成已暂停，开启后才能开始。<Link to="/settings" onClick={close}>去设置开启</Link>
        </p>
      )}
      <ErrorMessage error={error}/>
      <div className="modal-actions">
        <Button variant="ghost" onClick={close}>
          取消
        </Button>
        <Button
          disabled={!state.settings.generationEnabled || !model.trim()}
          loading={busy}
          onClick={() => act(() => api('/runs', 'POST', { revisionId: revision, caseId, confirmed: true, executor, model: model.trim() }), close)}
        >
          确认费用并开始
        </Button>
      </div>
    </Modal>
  );
}

export function CaseDialog({ close, created }: { close: () => void; created: (id: string) => void }) {
  const projectId = useProjectId();
  const api = useApi();
  const patchState = usePatchState();
  const { busy, error, act } = useAction({ refresh: false });
  const [name, setName] = useState('');
  const [prompt, setPrompt] = useState('');
  return (
    <Modal title="新建用例" onClose={close}>
      <label className="field">
        用例名称
        <Input value={name} onChange={e => setName(e.target.value)} placeholder="例如：产品发布会 10 页"/>
      </label>
      <label className="field">
        发给被测 skill 的完整输入
        <Textarea value={prompt} onChange={e => setPrompt(e.target.value)} className="case-prompt" rows={6} placeholder="和真实使用时一样写需求、素材和约束。"/>
      </label>
      <ErrorMessage error={error}/>
      <div className="modal-actions">
        <Button variant="ghost" onClick={close}>
          取消
        </Button>
        <Button
          disabled={!name.trim() || !prompt.trim()}
          loading={busy}
          onClick={() => {
            let id = '';
            act(
              async () => {
                const c = await api<Case>('/cases', 'POST', { name, prompt, projectId });
                id = c.id;
                patchState(st => ({ ...st, cases: st.cases.some(x => x.id === c.id) ? st.cases : [...st.cases, c] }));
              },
              () => {
                close();
                created(id);
              }
            );
          }}
        >
          创建
        </Button>
      </div>
    </Modal>
  );
}
