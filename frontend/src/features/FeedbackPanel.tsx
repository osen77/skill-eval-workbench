import { Fragment, useEffect, useState } from 'react';
import { Button, Textarea } from '@protohub/ui';
import { MessageSquare, Check, ArrowLeft, ArrowRight, ArrowLeftRight, Equal, Sparkles, FilePlus2, Paperclip, Trash2 } from 'lucide-react';
import { formatCreatedAt, isLoggedInMe, useApi, useMe, usePatchState } from '../api';
import { ErrorMessage, Modal, useAction } from '../components';
import type { Artifact, Feedback, Run, State } from '../types';
import { ProposalDialog } from './Iteration';
import { JudgePanel } from './JudgePanel';
import { BottomSheet, type SheetDetent } from './BottomSheet';

export type FeedbackDraft = { preference: string; text: string; scope: string };

export interface FeedbackPanelProps {
  state: State;
  left?: Run;
  right: Run;
  leftPage?: number;
  rightPage: number;
  draft: FeedbackDraft;
  onDraftChange: (patch: Partial<FeedbackDraft>) => void;
  onLeftPage?: (page: number) => void;
  onRightPage?: (page: number) => void;
  onSwapSides?: () => void;
  initialTab?: 'human' | 'judge';
  /** 移动端上下堆叠或 A/B 切换时用「A 版 / B 版」代替「左版 / 右版」，避免方向错位。 */
  compactLabels?: boolean;
  /** 由外部抽屉 Header 接管「我的评价 / 裁判」切换时隐藏内部 tab 行 */
  hideHeader?: boolean;
  activeTab?: 'human' | 'judge';
  onTabChange?: (tab: 'human' | 'judge') => void;
  activeSide?: 'left' | 'right';
  onSideChange?: (side: 'left' | 'right') => void;
}

/** 移动端评价底部抽屉：把「我的评价 / 裁判」直接嵌进抽屉顶部 Header，省掉整整一行高度。 */
export function FeedbackBottomSheet({
  open,
  onClose,
  initialDetent = 'half',
  ...panelProps
}: FeedbackPanelProps & {
  open: boolean;
  onClose: () => void;
  initialDetent?: SheetDetent;
}) {
  const [tab, setTab] = useState<'human' | 'judge'>(panelProps.initialTab ?? 'human');
  const [side, setSide] = useState<'left' | 'right'>('right');
  const { state, left, right, compactLabels } = panelProps;
  const leftName = compactLabels ? 'A 版' : '左版';
  const rightName = compactLabels ? 'B 版' : '右版';
  const target = side === 'left' && left ? left : right;
  const feedbackCount = feedbackRows(state, left, right, leftName, rightName).length;
  const evalCount = state.evaluations.filter(e => e.runId === target.id).length;

  return (
    <BottomSheet
      open={open}
      title={left ? '对比评价' : '评价与裁判'}
      initialDetent={initialDetent}
      onClose={onClose}
      headerLeft={
        <div className="panel-tab-group sheet-header-tabs" role="tablist" aria-label="评价与裁判切换">
          <button type="button" role="tab" aria-selected={tab === 'human'} className={tab === 'human' ? 'active' : ''} onClick={() => setTab('human')}>
            评价{feedbackCount > 0 && <span>{feedbackCount}</span>}
          </button>
          <button type="button" role="tab" aria-selected={tab === 'judge'} className={tab === 'judge' ? 'active' : ''} onClick={() => setTab('judge')}>
            裁判{evalCount > 0 && <span>{evalCount}</span>}
          </button>
        </div>
      }
      headerRight={
        tab === 'judge' && left ? (
          <div className="side-switch sheet-side-switch" role="radiogroup" aria-label="查看哪一版">
            {(['left', 'right'] as const).map(v => (
              <button key={v} type="button" role="radio" aria-checked={side === v} className={side === v ? 'active' : ''} onClick={() => setSide(v)}>
                {v === 'left' ? leftName : rightName}
              </button>
            ))}
          </div>
        ) : undefined
      }
    >
      <FeedbackPanel
        {...panelProps}
        hideHeader
        activeTab={tab}
        onTabChange={setTab}
        activeSide={side}
        onSideChange={setSide}
      />
    </BottomSheet>
  );
}

/** 评价栏：对比页传左右两版；产物详情只传 right，评价单个产物（存为 leftId 为空的反馈）。 */
export function FeedbackPanel({
  state,
  left,
  right,
  leftPage = 0,
  rightPage,
  draft,
  onDraftChange,
  onLeftPage,
  onRightPage,
  initialTab = 'human',
  compactLabels = false,
  hideHeader = false,
  activeTab,
  onTabChange,
  activeSide,
  onSideChange,
  onSwapSides,
}: FeedbackPanelProps) {
  const api = useApi();
  const { data: me } = useMe();
  const patchState = usePatchState();
  const [innerTab, setInnerTab] = useState<'human' | 'judge'>(initialTab);
  const [innerSide, setInnerSide] = useState<'left' | 'right'>('right');
  const tab = activeTab ?? innerTab;
  const setTab = onTabChange ?? setInnerTab;
  const side = activeSide ?? innerSide;
  const setSide = onSideChange ?? setInnerSide;
  const target = side === 'left' && left ? left : right;
  const { preference, text, scope } = draft;
  const setPreference = (value: string) => onDraftChange({ preference: value });
  const setText = (value: string) => onDraftChange({ text: value });
  const setScope = (value: string) => onDraftChange({ scope: value });
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState('');
  const [saved, setSaved] = useState(false);
  const [proposal, setProposal] = useState(false);
  const [issue, setIssue] = useState(false);
  const [authorFilter, setAuthorFilter] = useState('');
  const [confirmDeleteId, setConfirmDeleteId] = useState('');
  const [deletingId, setDeletingId] = useState('');

  useEffect(() => {
    if (!confirmDeleteId) return;
    const t = window.setTimeout(() => setConfirmDeleteId(''), 3000);
    return () => window.clearTimeout(t);
  }, [confirmDeleteId]);

  const canDeleteFeedback = (f: Feedback) => {
    if (!isLoggedInMe(me)) return false;
    if (me?.role === 'owner') return true;
    if (f.authorId) return !!me?.openId && f.authorId === me.openId;
    return !!f.author && !!me?.name && f.author === me.name;
  };

  const leftName = compactLabels ? 'A 版' : '左版';
  const rightName = compactLabels ? 'B 版' : '右版';
  const feedback = feedbackRows(state, left, right, leftName, rightName);
  const authorName = (a?: string) => a?.trim() ?? '';
  const authors = Array.from(new Set(feedback.map(r => authorName(r.f.author)).filter(Boolean)));
  const activeAuthor = authorFilter && authors.includes(authorFilter) ? authorFilter : '';
  const visibleFeedback = activeAuthor ? feedback.filter(r => authorName(r.f.author) === activeAuthor) : feedback;
  const currentFeedback = visibleFeedback.filter(r => r.rank === 0);
  const otherFeedback = visibleFeedback.filter(r => r.rank > 0);
  const jump = (lp: number, rp: number) => {
    if (lp) onLeftPage?.(lp);
    if (rp) onRightPage?.(rp);
  };
  const evaluations = state.evaluations.filter(e => e.runId === target.id);
  const checks = target.checks?.filter(c => c.name !== '导入说明') ?? [];
  const importNote = (run: Run) => run.checks?.find(c => c.name === '导入说明')?.detail;
  const imported = (left ? [[leftName, left], [rightName, right]] as const : [['', right]] as const).flatMap(([s, run]) => {
    const detail = importNote(run);
    return detail ? [{ side: s, text: detail, scores: importScores(run, detail) }] : [];
  });

  const canSubmit = !saving && (!!text.trim() || !!preference);
  const submitFeedback = async () => {
    if (!canSubmit) return;
    setSaving(true);
    setSaveError('');
    try {
      const created = await api<Feedback>('/feedback', 'POST', {
        caseId: right.caseId,
        leftId: left?.id ?? '',
        rightId: right.id,
        leftPage: left && scope === 'page' ? leftPage : 0,
        rightPage: scope === 'page' ? rightPage : 0,
        preference,
        text,
        expected: '',
        kind: 'review',
        attachments: [],
      });
      patchState(st => ({ ...st, feedback: st.feedback.some(x => x.id === created.id) ? st.feedback : [...st.feedback, created] }));
      setText('');
      setPreference('');
      setSaved(true);
      window.setTimeout(() => setSaved(false), 2000);
    } catch (e) {
      setSaveError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  const deleteFeedback = async (id: string) => {
    setDeletingId(id);
    setSaveError('');
    try {
      await api(`/feedback/${encodeURIComponent(id)}`, 'DELETE');
      patchState(st => ({ ...st, feedback: st.feedback.filter(x => x.id !== id) }));
      setConfirmDeleteId('');
    } catch (e) {
      setSaveError(e instanceof Error ? e.message : String(e));
    } finally {
      setDeletingId('');
    }
  };

  const hasPage = !!(leftPage || rightPage);
  const pageScopeLabel = left
    ? leftPage && rightPage && leftPage !== rightPage
      ? `第 ${leftPage}/${rightPage} 页`
      : `第 ${leftPage || rightPage} 页`
    : `第 ${rightPage} 页`;
  const effectiveScope = hasPage && scope === 'page' ? 'page' : 'deck';
  const toggleScope = () => {
    if (!hasPage) return;
    setScope(effectiveScope === 'page' ? 'deck' : 'page');
  };

  return (
    <aside className="feedback-panel" aria-label="评价面板">
      {!hideHeader && (
        <div className="panel-tabs">
          <div className="panel-tab-group" role="tablist">
            <button type="button" role="tab" aria-selected={tab === 'human'} className={tab === 'human' ? 'active' : ''} onClick={() => setTab('human')}>
              评价{feedback.length > 0 && <span>{feedback.length}</span>}
            </button>
            <button type="button" role="tab" aria-selected={tab === 'judge'} className={tab === 'judge' ? 'active' : ''} onClick={() => setTab('judge')}>
              裁判与检查{evaluations.length > 0 && <span>{evaluations.length}</span>}
            </button>
          </div>
          {tab === 'judge' && left && (
            <div className="side-switch" role="radiogroup" aria-label="查看哪一版">
              {(['left', 'right'] as const).map(v => (
                <button key={v} type="button" role="radio" aria-checked={side === v} className={side === v ? 'active' : ''} onClick={() => setSide(v)}>
                  {v === 'left' ? leftName : rightName}
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      <div className="panel-body">
        {tab === 'human' ? (
          <>
            <div className="section-heading scope-sentence">
              <h3>
                {hasPage ? (
                  <>
                    <button
                      type="button"
                      className={`scope-inline-toggle ${effectiveScope === 'page' ? 'is-page' : ''}`}
                      onClick={toggleScope}
                      aria-label={`切换评价范围，当前：${effectiveScope === 'page' ? pageScopeLabel : '整份产物'}`}
                      title="点击切换「当前页 / 整份产物」"
                    >
                      <span>{effectiveScope === 'page' ? pageScopeLabel : '整份产物'}</span>
                      <ArrowLeftRight size={12}/>
                    </button>
                    <span>{left ? '哪一版更好？' : '怎么样？'}</span>
                  </>
                ) : (
                  <span>{left ? '整份产物哪一版更好？' : '整份产物怎么样？'}</span>
                )}
              </h3>
            </div>

            {left && (
              <div className="preference-options" role="group" aria-label="偏好选择">
                {[
                  { value: 'left', name: leftName, title: left.label, icon: ArrowLeft, badge: 'A' },
                  { value: 'tie', name: '相当', title: '两版相当', icon: Equal, badge: '' },
                  { value: 'right', name: rightName, title: right.label, icon: ArrowRight, badge: 'B' },
                ].map(({ value, name, title, icon: Icon, badge }) => (
                  <button
                    key={value}
                    type="button"
                    title={title}
                    className={preference === value ? 'selected' : ''}
                    aria-pressed={preference === value}
                    onClick={() => {
                      setPreference(preference === value ? '' : value);
                      setSaved(false);
                    }}
                  >
                    {compactLabels && badge ? <span className="pref-badge">{badge}</span> : <Icon size={15}/>}
                    <span>{name}</span>
                  </button>
                ))}
              </div>
            )}

            <label className="field feedback-field">
              <Textarea
                aria-label="评价内容"
                value={text}
                onChange={e => {
                  setText(e.target.value);
                  setSaved(false);
                }}
                onKeyDown={e => {
                  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                    e.preventDefault();
                    submitFeedback();
                  }
                }}
                placeholder={compactLabels ? '好在哪、哪里要改？' : '好在哪、哪里要改？（⌘+Enter 保存）'}
                rows={4}
              />
            </label>

            <Button
              className={`save-feedback ${canSubmit ? 'ready' : ''}`}
              variant={canSubmit ? 'default' : 'outline'}
              loading={saving}
              disabled={!canSubmit}
              onClick={submitFeedback}
            >
              {saved ? (
                <>
                  <Check size={16}/>已保存
                </>
              ) : (
                '保存评价'
              )}
            </Button>

            <ErrorMessage error={saveError}/>

            <div className="feedback-history">
              <div className="section-heading">
                <h3>已记录</h3>
                <span>{feedback.length + imported.length}</span>
              </div>
              {feedback.length + imported.length === 0 ? (
                <div className="quiet-empty">
                  <MessageSquare size={22}/>
                  <p>还没有评价</p>
                </div>
              ) : (
                <>
                  {authors.length > 1 && (
                    <div className="feedback-author-filter" role="group" aria-label="按评价人筛选">
                      <button
                        type="button"
                        className={!activeAuthor ? 'active' : ''}
                        aria-pressed={!activeAuthor}
                        onClick={() => setAuthorFilter('')}
                      >
                        全部
                      </button>
                      {authors.map(name => (
                        <button
                          key={name}
                          type="button"
                          className={activeAuthor === name ? 'active' : ''}
                          aria-pressed={activeAuthor === name}
                          onClick={() => setAuthorFilter(activeAuthor === name ? '' : name)}
                        >
                          {name}
                        </button>
                      ))}
                    </div>
                  )}
                  {imported.map(n => (
                    <details className="feedback-item imported-item" key={n.side}>
                      <summary>
                        <span>{n.side ? `${n.side} · 人工` : '人工'}</span>
                        {n.scores.map(sc => (
                          <b key={sc.k} className="import-score" title={sc.title}>
                            {sc.k}
                            <em>{sc.v}</em>
                          </b>
                        ))}
                      </summary>
                      <p>{n.text}</p>
                    </details>
                  ))}
                  {(() => {
                    const renderEntry = ({ f, lp, rp, pref, flipped, pairName }: (typeof feedback)[number]) => {
                      const who = authorName(f.author);
                      const body = f.text || pref || '已记录偏好';
                      const prefOnly = !f.text && !!pref;
                      const scopeNode = lp || rp ? (
                        pairName || !(onLeftPage || onRightPage) ? (
                          <span>{pageLabel(lp, rp, !!left)}</span>
                        ) : (
                          <button
                            type="button"
                            className="feedback-page"
                            title="跳到这一页"
                            onClick={() => jump(lp, rp)}
                          >
                            {pageLabel(lp, rp, !!left)}
                          </button>
                        )
                      ) : (
                        <span>整份</span>
                      );
                      const metaNodes = [
                        scopeNode,
                        f.text && pref ? (
                          <span
                            className={`feedback-pref ${f.preference === 'tie' ? 'is-tie' : ''}`}
                            title={flipped ? '写的时候左右相反，已换成当前视角' : undefined}
                          >
                            {pref}
                          </span>
                        ) : null,
                        who ? <span className="feedback-author">{who}</span> : null,
                        <time dateTime={f.createdAt} title={new Date(f.createdAt).toLocaleString('zh-CN')}>
                          {formatCreatedAt(f.createdAt)}
                        </time>,
                        pairName ? (
                          <span className="feedback-pair" title={pairName}>
                            {pairName}
                          </span>
                        ) : null,
                      ].filter(Boolean);
                      return (
                        <article className="feedback-entry" key={f.id}>
                          <p className={`feedback-entry-body ${prefOnly ? 'is-pref-only' : ''}`}>
                            {flipped && f.text && (
                              onSwapSides ? (
                                <button
                                  type="button"
                                  className="feedback-flip-chip"
                                  title="写这条评价时左右相反，点击把画布切回当时位置"
                                  onClick={onSwapSides}
                                >
                                  <ArrowLeftRight size={11}/>左右相反
                                </button>
                              ) : (
                                <span className="feedback-flip-chip" title="写这条评价时左右相反">
                                  左右相反
                                </span>
                              )
                            )}
                            {body}
                          </p>
                          <footer className="feedback-entry-meta">
                            {metaNodes.map((node, idx) => (
                              <Fragment key={idx}>
                                {idx > 0 && <span className="feedback-meta-dot" aria-hidden="true">·</span>}
                                {node}
                              </Fragment>
                            ))}
                            {canDeleteFeedback(f) && (
                              confirmDeleteId === f.id ? (
                                <button
                                  type="button"
                                  className="feedback-delete-confirm"
                                  disabled={deletingId === f.id}
                                  onClick={() => void deleteFeedback(f.id)}
                                >
                                  {deletingId === f.id ? '删除中…' : '确认删除'}
                                </button>
                              ) : (
                                <button
                                  type="button"
                                  className="feedback-delete-btn"
                                  aria-label="删除评价"
                                  title="删除评价"
                                  disabled={deletingId === f.id}
                                  onClick={() => setConfirmDeleteId(f.id)}
                                >
                                  <Trash2 size={12}/>
                                </button>
                              )
                            )}
                          </footer>
                        </article>
                      );
                    };
                    return (
                      <>
                        {currentFeedback.length > 0 && (
                          <div className="feedback-list">{currentFeedback.map(renderEntry)}</div>
                        )}
                        {otherFeedback.length > 0 && (
                          <details className="feedback-other-group" open={currentFeedback.length === 0}>
                            <summary>
                              <span>本用例其他版本</span>
                              <em>{otherFeedback.length}</em>
                            </summary>
                            <div className="feedback-list">{otherFeedback.map(renderEntry)}</div>
                          </details>
                        )}
                      </>
                    );
                  })()}
                </>
              )}
            </div>
          </>
        ) : (
          <>
            <details className="checks-section">
              <summary>
                <h3>基础检查</h3>
                <span>
                  {checks.filter(c => c.status === 'pass').length} / {checks.length} 通过
                </span>
              </summary>
              <div className="checks">
                {checks.map(c => (
                  <div key={c.name}>
                    <span className={`check-indicator ${c.status}`}>{c.status === 'pass' ? <Check size={13}/> : '?'}</span>
                    <section>
                      <strong>{c.name}</strong>
                      <p>{c.detail}</p>
                    </section>
                  </div>
                ))}
              </div>
            </details>
            <JudgePanel key={target.id} state={state} run={target} onPage={side === 'left' && left ? onLeftPage : onRightPage}/>
          </>
        )}
      </div>

      <div className="panel-footer">
        <Button variant="outline" onClick={() => setProposal(true)}>
          <Sparkles size={15}/>准备下一轮修改
        </Button>
        <Button variant="ghost" onClick={() => setIssue(true)}>
          <FilePlus2 size={15}/>上传问题
        </Button>
      </div>
      {proposal && <ProposalDialog state={state} run={right} close={() => setProposal(false)}/>}
      {issue && <IssueDialog run={right} page={rightPage} close={() => setIssue(false)}/>}
    </aside>
  );
}

export function countRunFeedback(state: State, left: Run | undefined, right: Run) {
  const fb = feedbackRows(state, left, right, '左版', '右版').length;
  const ev = state.evaluations.filter(e => e.runId === right.id || (left && e.runId === left.id)).length;
  return fb + ev;
}

function feedbackRows(state: State, left: Run | undefined, right: Run, leftName: string, rightName: string) {
  const name = (id: string) => state.runs.find(r => r.id === id)?.label ?? '已删除的运行';
  const said = (p: string, l: string, r: string) => (p === 'tie' ? '两版相当' : p === 'left' ? l : p === 'right' ? r : '');
  const rows = state.feedback.filter(f => f.caseId === right.caseId).flatMap(f => {
    if (!left) return f.leftId === '' && f.rightId === right.id ? [{ f, rank: 0, lp: 0, rp: f.rightPage, pref: '', flipped: false, pairName: '' }] : [];
    if (f.leftId === left.id && f.rightId === right.id)
      return [{ f, rank: 0, lp: f.leftPage, rp: f.rightPage, pref: said(f.preference, `偏好${leftName}`, `偏好${rightName}`), flipped: false, pairName: '' }];
    if (f.leftId === right.id && f.rightId === left.id)
      return [{ f, rank: 0, lp: f.rightPage, rp: f.leftPage, pref: said(f.preference, `偏好${rightName}`, `偏好${leftName}`), flipped: true, pairName: '' }];
    const pair = f.leftId ? `${name(f.leftId)} vs ${name(f.rightId)}` : name(f.rightId);
    return [{ f, rank: 1, lp: f.leftPage, rp: f.rightPage, pref: f.leftId ? said(f.preference, `偏好 ${name(f.leftId)}`, `偏好 ${name(f.rightId)}`) : '', flipped: false, pairName: pair }];
  });
  return rows.sort((a, b) => a.rank - b.rank || (Date.parse(b.f.createdAt) || 0) - (Date.parse(a.f.createdAt) || 0));
}

function pageLabel(lp: number, rp: number, paired: boolean) {
  if (!paired || lp === rp) return `第 ${rp || lp} 页`;
  return `第 ${lp || '—'} / ${rp || '—'} 页`;
}

function importScores(run: Run, text: string) {
  const out: { k: string; v: string; title?: string }[] = [];
  const ev = text.match(/表达\s*(\d)\s*·\s*视觉\s*(\d)/);
  const full = text.match(/满分\s*(\d)/)?.[1];
  if (ev) {
    out.push({ k: 'E', v: full ? `${ev[1]}/${full}` : ev[1] }, { k: 'V', v: full ? `${ev[2]}/${full}` : ev[2] });
  }
  const g = text.match(/GSB（左\s*(\S+?)\s*比右\s*(\S+?)\s*好为正）：\s*([+-]?\d)/);
  if (g) {
    const [, a, b, raw] = g;
    const who = `${run.label} ${run.model}`.toLowerCase();
    const mine = who.includes(a.toLowerCase()) || !who.includes(b.toLowerCase());
    const n = mine ? Number(raw) : -Number(raw);
    const other = mine ? b : a;
    out.push({ k: 'GSB', v: n > 0 ? `+${n}` : n < 0 ? `−${-n}` : '0', title: `相对 ${other}，正数表示这一份更好` });
  }
  return out;
}

function IssueDialog({ run, page, close }: { run: Run; page: number; close: () => void }) {
  const api = useApi();
  const patchState = usePatchState();
  const { busy, error, act } = useAction();
  const [text, setText] = useState('');
  const [expected, setExpected] = useState('');
  const [attachments, setAttachments] = useState<Artifact[]>([]);
  const [issueSaving, setIssueSaving] = useState(false);
  const [issueError, setIssueError] = useState('');
  const saveIssue = async () => {
    setIssueSaving(true);
    setIssueError('');
    try {
      const created = await api<Feedback>('/feedback', 'POST', {
        caseId: run.caseId,
        leftId: '',
        rightId: run.id,
        leftPage: 0,
        rightPage: page,
        preference: '',
        text,
        expected,
        kind: 'issue',
        attachments,
      });
      patchState(st => ({ ...st, feedback: st.feedback.some(x => x.id === created.id) ? st.feedback : [...st.feedback, created] }));
      close();
    } catch (e) {
      setIssueError(e instanceof Error ? e.message : String(e));
    } finally {
      setIssueSaving(false);
    }
  };
  return (
    <Modal title="记录一个用户问题" onClose={close}>
      <p className="muted">
        先收集问题，不直接修改 skill。关联 {run.label}
        {page ? ` 第 ${page} 页` : ''}。
      </p>
      <label className="field">
        实际问题
        <Textarea value={text} onChange={e => setText(e.target.value)} placeholder="用户遇到了什么？" rows={4}/>
      </label>
      <label className="field">
        期望表现
        <Textarea value={expected} onChange={e => setExpected(e.target.value)} placeholder="怎样才算修好了？信息不全也可以先保存。" rows={3}/>
      </label>
      <label className="upload-control">
        <Paperclip size={16}/>附上截图或文件
        <input
          type="file"
          accept=".png,.jpg,.jpeg,.webp,.pdf,.pptx,.xlsx,.txt,.md"
          onChange={e => {
            const file = e.target.files?.[0];
            if (file) {
              const form = new FormData();
              form.append('file', file);
              void act(async () => {
                const a = await api<Artifact>('/upload', 'POST', form);
                setAttachments(v => [...v, a]);
              });
            }
          }}
        />
      </label>
      {attachments.map(a => (
        <p key={a.id} className="attachment-name">
          {a.name}
        </p>
      ))}
      <ErrorMessage error={issueError || error}/>
      <div className="modal-actions">
        <Button variant="ghost" onClick={close}>
          取消
        </Button>
        <Button
          loading={issueSaving || busy}
          disabled={!text.trim()}
          onClick={() => void saveIssue()}
        >
          保存为待复现问题
        </Button>
      </div>
    </Modal>
  );
}
