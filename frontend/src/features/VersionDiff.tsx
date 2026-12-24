import { useContext, useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { TextDiff } from './TextDiff';
import { Button, Select, Popover, PopoverTrigger, PopoverContent } from '@protohub/ui';
import { FileCode, FilePlus2, FileMinus2, FileImage, ArrowRight, Info, Download, GitCompareArrows, X, Check } from 'lucide-react';
import { ApiContext, newestFirst, useApi, useMe, usePatchState, useProjectId } from '../api';
import { ErrorMessage, Modal, useAction } from '../components';
import type { State } from '../types';

type FileDiff = { path: string; status: 'added' | 'deleted' | 'modified'; kind: 'text' | 'image' | 'binary'; oldHash: string; newHash: string; oldSize: number; newSize: number; oldText?: string; newText?: string; truncated?: boolean };
type Diff = { left: { id: string; name: string; hash: string }; right: { id: string; name: string; hash: string }; files: FileDiff[]; summary: { added: number; deleted: number; modified: number } };
const status = { added: '新增', deleted: '删除', modified: '修改' };

function SkillFiles({ id }: { id: string }) {
  const api = useApi();
  const base = useContext(ApiContext);
  const isOwner = useMe().data?.role === 'owner';
  const [selected, setSelected] = useState('SKILL.md');
  const files = useQuery({ queryKey: ['revision-files', id], queryFn: () => api<string[]>(`/revisions/${id}/files`) });
  const path = files.data?.includes(selected) ? selected : files.data?.[0];
  const content = useQuery({
    queryKey: ['revision-text', id, path],
    enabled: !!path,
    queryFn: async () => {
      const response = await fetch(`${base}/revisions/${id}/file?path=${encodeURIComponent(path!)}`);
      if (!response.ok) throw new Error('无法读取快照文件');
      const blob = await response.blob();
      if (blob.size > 1048576) throw new Error('文件超过 1 MiB，请下载后查看');
      return blob.text();
    },
  });
  return (
    <>
      <ErrorMessage error={files.error?.message || content.error?.message}/>
      {files.isLoading ? (
        <p className="muted">正在读取文件…</p>
      ) : (
        <div className="version-diff-layout">
          <nav className="diff-files" aria-label="Skill 文档">
            {files.data?.map(file => (
              <button key={file} type="button" className={file === path ? 'active' : ''} onClick={() => setSelected(file)} title={file}>
                <FileCode size={14}/>
                <span>{file}</span>
              </button>
            ))}
          </nav>
          <section className="diff-content">
            <div className="diff-file-heading">
              <strong>{path}</strong>
            </div>
            {content.isLoading ? (
              <p className="muted">正在读取内容…</p>
            ) : (
              content.data !== undefined && (
                <div className="line-diff" aria-label="Skill 文件内容">
                  {content.data.split('\n').map((text, i) => (
                    <div className="diff-line" key={i}>
                      <span className="diff-number">{i + 1}</span>
                      <code>{text || ' '}</code>
                    </div>
                  ))}
                </div>
              )
            )}
          </section>
        </div>
      )}
    </>
  );
}

export function VersionDiffDialog({
  state,
  leftId,
  rightId,
  detailId,
  judge,
  close,
}: {
  state: State;
  leftId?: string;
  rightId?: string;
  detailId?: string;
  judge?: boolean;
  close: () => void;
}) {
  const list = judge ? state.judges : state.revisions;
  const snapshots = list.filter(v => v.hash).sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  const current = list.find(v => v.id === detailId);
  const target = detailId || rightId || snapshots[0]?.id || '';
  const parent = snapshots.find(v => v.id === current?.parentId) ?? snapshots.find(v => v.id !== target);
  const [details, setDetails] = useState(!!detailId);
  const [left, setLeft] = useState(leftId || parent?.id || target);
  const [right, setRight] = useState(target);
  const api = useApi();
  const base = useContext(ApiContext);
  const projectId = useProjectId();
  const patchState = usePatchState();
  const isOwner = useMe().data?.role === 'owner';
  const { busy, error, act } = useAction({ refresh: false });
  const [selected, setSelected] = useState('');
  const [mobile, setMobile] = useState(() => window.matchMedia('(max-width: 760px)').matches);
  const [mode, setMode] = useState(() => (window.matchMedia('(max-width: 760px)').matches ? 'unified' : 'split'));

  useEffect(() => {
    const media = window.matchMedia('(max-width: 760px)');
    const update = () => {
      setMobile(media.matches);
      if (media.matches) setMode('unified');
    };
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, []);

  const query = useQuery({
    queryKey: ['version-diff', left, right],
    queryFn: () => api<Diff>(`/revisions/diff?left=${encodeURIComponent(left)}&right=${encodeURIComponent(right)}`),
    enabled: !details && !!left && !!right,
  });
  const files = query.data?.files ?? [];
  const file = files.find(f => f.path === selected) ?? files[0];
  const options = newestFirst(list).map(v => ({ value: v.id, label: v.name + (v.hash ? '' : '（快照缺失）') }));

  const downloadZip = () => {
    if (!current?.hash) return;
    const link = document.createElement('a');
    link.href = `${base}/revisions/${encodeURIComponent(current.id)}/zip`;
    link.click();
  };

  if (details && current) {
    const infoPopover = (
      <Popover>
        <PopoverTrigger>
          <Button variant="ghost" size="icon" aria-label="版本信息">
            <Info size={17}/>
          </Button>
        </PopoverTrigger>
        <PopoverContent className="reader-info" align="end">
          <p>
            {current.skillName} · {current.createdAt ? new Date(current.createdAt).toLocaleString('zh-CN') : '时间未知'}
          </p>
          <p>来源：{current.source}</p>
          <p>快照：{current.hash || '缺失'}</p>
          <p>{judge ? `${state.evaluations.filter(e => e.judgeId === current.id).length} 次评价` : `${state.runs.filter(r => r.revisionId === current.id).length} 次运行`}</p>
        </PopoverContent>
      </Popover>
    );

    const canSetBaseline = isOwner && !judge && !!current.hash && state.baselineId !== current.id;
    const setAsBaseline = () => act(async () => {
      await api('/baseline', 'POST', { revisionId: current.id });
      const targetProj = current.projectId || projectId;
      patchState(st => ({
        ...st,
        baselineId: current.id,
        projects: st.projects.map(p => p.id === targetProj ? { ...p, baselineId: current.id } : p),
      }));
    });

    return (
      <Modal
        title={current.name}
        onClose={close}
        wide
        hideDefaultHeader={mobile}
        className={`skill-reader ${mobile ? 'mobile-fullscreen-viewer' : ''}`}
        headerActions={
          <div className="reader-actions">
            {infoPopover}
            {canSetBaseline && (
              <Button className="owner-only" variant="ghost" loading={busy} onClick={setAsBaseline}>
                设为基准
              </Button>
            )}
            <Button variant="ghost" size="icon" disabled={!current.hash} aria-label="下载 zip" title="下载 zip" onClick={downloadZip}>
              <Download size={17}/>
            </Button>
            <Button variant="outline" disabled={!current.hash} onClick={() => setDetails(false)}>
              查看 diff
            </Button>
          </div>
        }
      >
        {mobile && (
          <header className="ios-reader-topbar">
            <button type="button" className="ios-nav-btn" aria-label="关闭弹窗" onClick={close}>
              <X size={20}/>
            </button>
            <strong className="ios-reader-title">{current.name}</strong>
            <div className="ios-reader-actions">
              {infoPopover}
              {canSetBaseline && (
                <button
                  type="button"
                  className="ios-reader-pill owner-only"
                  disabled={busy}
                  onClick={setAsBaseline}
                >
                  <Check size={13}/>基准
                </button>
              )}
              <button type="button" className="ios-nav-btn" disabled={!current.hash} aria-label="下载 zip" onClick={downloadZip}>
                <Download size={17}/>
              </button>
              <button type="button" className="ios-reader-pill primary" disabled={!current.hash} onClick={() => setDetails(false)}>
                <GitCompareArrows size={13}/>Diff
              </button>
            </div>
          </header>
        )}
        <ErrorMessage error={error}/>
        {!current.hash && <p className="notice">历史身份记录，原运行快照未恢复，无法查看文件内容。</p>}
        {current.hash && <SkillFiles id={current.id}/>}
      </Modal>
    );
  }

  const diffInfoPopover = (
    <Popover>
      <PopoverTrigger>
        <Button variant="ghost" size="icon" aria-label="比较信息">
          <Info size={17}/>
        </Button>
      </PopoverTrigger>
      <PopoverContent className="reader-info" align="end">
        <p>比较完整冻结快照，不包含豆包副本的改名适配。</p>
        {query.data && (
          <p>
            新增 {query.data.summary.added} · 修改 {query.data.summary.modified} · 删除 {query.data.summary.deleted}
          </p>
        )}
        {file && (
          <p>
            {file.path}
            <br/>
            {status[file.status]} · {file.oldSize.toLocaleString()} → {file.newSize.toLocaleString()} bytes
          </p>
        )}
      </PopoverContent>
    </Popover>
  );

  return (
    <Modal
      title={judge ? '裁判版本对比' : '版本对比'}
      onClose={close}
      wide
      hideDefaultHeader={mobile}
      className={`skill-reader ${mobile ? 'mobile-fullscreen-viewer' : ''}`}
      headerActions={
        <>
          <div className="diff-selectors">
            <Select
              ariaLabel="Diff 基准版本"
              options={options}
              value={left}
              onValueChange={v => {
                setLeft(v);
                setSelected('');
              }}
            />
            <ArrowRight size={17}/>
            <Select
              ariaLabel="Diff 对比版本"
              options={options}
              value={right}
              onValueChange={v => {
                setRight(v);
                setSelected('');
              }}
            />
          </div>
          {diffInfoPopover}
        </>
      }
    >
      {mobile && (
        <>
          <header className="ios-reader-topbar">
            <button type="button" className="ios-nav-btn" aria-label="关闭弹窗" onClick={close}>
              <X size={20}/>
            </button>
            <strong className="ios-reader-title">{judge ? '裁判版本对比' : '版本对比'}</strong>
            <div className="ios-reader-actions">
              {query.data && (
                <span className="ios-diff-stat">
                  +{query.data.summary.added} ~{query.data.summary.modified} −{query.data.summary.deleted}
                </span>
              )}
              {diffInfoPopover}
            </div>
          </header>
          <div className="ios-diff-selectors">
            <Select
              ariaLabel="Diff 基准版本"
              options={options}
              value={left}
              onValueChange={v => {
                setLeft(v);
                setSelected('');
              }}
            />
            <ArrowRight size={14}/>
            <Select
              ariaLabel="Diff 对比版本"
              options={options}
              value={right}
              onValueChange={v => {
                setRight(v);
                setSelected('');
              }}
            />
          </div>
        </>
      )}

      <ErrorMessage error={query.error?.message}/>
      {query.isLoading && <p className="muted">正在比较文件…</p>}
      {query.data && (
        <>
          {files.length === 0 ? (
            <div className="large-empty">
              <FileCode size={30}/>
              <h3>{left === right ? '请选择另一个版本' : '两个版本内容一致'}</h3>
              <p>{left === right ? '先登记第二个真实快照，或等待下一轮候选版本。历史记录没有快照时无法还原 diff。' : '整个 skill 目录没有文件变化。'}</p>
            </div>
          ) : (
            <div className="version-diff-layout">
              <nav aria-label="差异文件" className="diff-files">
                {files.map(f => (
                  <button key={f.path} type="button" title={f.path} className={file?.path === f.path ? 'active' : ''} onClick={() => setSelected(f.path)}>
                    {f.status === 'added' ? <FilePlus2 size={14}/> : f.status === 'deleted' ? <FileMinus2 size={14}/> : f.kind === 'image' ? <FileImage size={14}/> : <FileCode size={14}/>}
                    <span>{f.path}</span>
                    <small>{status[f.status]}</small>
                  </button>
                ))}
              </nav>
              <section className="diff-content">
                {file && (
                  <>
                    <div className="diff-file-heading">
                      <strong>{file.path}</strong>
                      {file.kind === 'text' && !file.truncated && (
                        <div className="diff-mode-switch">
                          <button type="button" aria-pressed={mode === 'split'} className={mode === 'split' ? 'active' : ''} onClick={() => setMode('split')}>
                            并排
                          </button>
                          <button type="button" aria-pressed={mode === 'unified'} className={mode === 'unified' ? 'active' : ''} onClick={() => setMode('unified')}>
                            统一
                          </button>
                        </div>
                      )}
                    </div>
                    {file.kind === 'text' && !file.truncated ? (
                      <TextDiff key={`${left}:${right}:${file.path}`} path={file.path} before={file.oldText ?? ''} after={file.newText ?? ''} mode={mode}/>
                    ) : file.kind === 'image' ? (
                      <div className="image-diff">
                        {[
                          [left, file.oldHash, '原版本'],
                          [right, file.newHash, '新版本'],
                        ].map(([id, hash, label]) => (
                          <div key={label}>
                            <span>{label}</span>
                            {hash ? <img src={`${base}/revisions/${id}/file?path=${encodeURIComponent(file.path)}`} alt={`${label} ${file.path}`}/> : <p className="muted">无此文件</p>}
                          </div>
                        ))}
                      </div>
                    ) : (
                      <div className="binary-diff">
                        <p>{file.truncated ? '文本过大，未展开内容。' : '二进制文件，不展示文本差异。'}</p>
                        <p>原 hash：{file.oldHash || '无'}</p>
                        <p>新 hash：{file.newHash || '无'}</p>
                      </div>
                    )}
                  </>
                )}
              </section>
            </div>
          )}
        </>
      )}
    </Modal>
  );
}
