import { useContext, useState } from 'react';
import { Button, Input, Select } from '@protohub/ui';
import { Plus, Download, Check, ChevronDown } from 'lucide-react';
import type { Project, State } from '../types';
import { ApiContext, useApi, useMe, usePatchState, useProjectId } from '../api';
import { Modal, ErrorMessage, useAction } from '../components';
import { syncThemeColor } from '../main';

export function EvaluationSettings({ state, projectName, onSwitchProject }: { state: State; projectName?: string; onSwitchProject?: () => void }) {
  const api = useApi(); const base = useContext(ApiContext); const projectId = useProjectId(); const patchState = usePatchState(); const {busy, error, act} = useAction({ refresh: false });
  const team = useMe().data?.profile === 'team';
  const currentProject = state.projects.find(p => p.id === projectId);
  const [sharing, setSharing] = useState(false);
  const toggleShare = async () => {
    if (!currentProject) return;
    setSharing(true);
    try {
      const updated = await api<Project>(`/projects/${encodeURIComponent(projectId)}/share`, 'PUT', { shared: !currentProject.shared });
      patchState(st => ({ ...st, projects: st.projects.map(p => p.id === updated.id ? updated : p) }));
    } finally {
      setSharing(false);
    }
  };
  const [draft, setDraft] = useState(state.settings);
  const [register, setRegister] = useState(false); const [saved, setSaved] = useState(false);
  const dirty = JSON.stringify({...draft, criteria: ''}) !== JSON.stringify({...state.settings, criteria: ''});
  const update = (patch: Partial<State['settings']>) => { setDraft(previous => ({...previous, ...patch})); setSaved(false); };
  const [theme, setThemeState] = useState(() => document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light');
  const setTheme = (value: 'light' | 'dark') => { document.documentElement.dataset.theme = value; localStorage.setItem('skill-eval-theme', value); syncThemeColor(value); setThemeState(value); };
  const save = () => act(async () => {
    const next = await api<State['settings']>(`/settings?project=${encodeURIComponent(projectId)}`, 'PUT', {...draft, criteria: ''});
    patchState(st => ({
      ...st,
      settings: next,
      projects: st.projects.map(p => p.id === projectId ? { ...p, judgeId: next.judgeId, outputKind: next.outputKind ?? p.outputKind } : p),
    }));
  }, () => { setSaved(true); setTimeout(() => setSaved(false), 2000); });
  return <div className="settings-page preferences-page">
    <header className="lt-bar page-header-bar">
      <div className="page-header-top">
        <div className="page-title-stack">
          {projectName && <button type="button" className="mobile-page-project" onClick={onSwitchProject}>{projectName}<ChevronDown size={12}/></button>}
          <h1>设置</h1>
        </div>
      </div>
    </header>
    <div className="preferences-body">
    <ErrorMessage error={error}/>
    <section className="preference-group" aria-labelledby="judge-heading"><h2 id="judge-heading">裁判</h2><div className="preference-surface">
      <div className="preference-row"><div className="preference-label"><h3>裁判 skill</h3><p>仅用于本项目，只评价已有产物，不重新生成。</p></div><div className="preference-control judge-control"><Select ariaLabel="裁判 skill" value={draft.judgeId} onValueChange={judgeId => update({judgeId})} options={[{value: '', label: '请选择裁判 skill'}, ...state.judges.map(j => ({value: j.id, label: j.name}))]}/><Button variant="ghost" onClick={() => setRegister(true)}><Plus size={16}/>登记</Button></div></div>
      {!team && <div className="preference-row"><div className="preference-label"><label htmlFor="judge-only-model">裁判模型</label><p>只用于评价；留空则用下方的分析与生成模型。</p></div><div className="preference-control"><Input id="judge-only-model" value={draft.judgeModel || ''} placeholder={draft.model} onChange={e => update({judgeModel: e.target.value.trim()})}/></div></div>}
    </div></section>
    {!team && <><section className="preference-group" aria-labelledby="execution-heading"><h2 id="execution-heading">执行</h2><div className="preference-surface">
      <div className="preference-row"><div className="preference-label"><h3>测试环境</h3><p>{draft.executor === 'doubao' ? '由 Claude Code 派发至豆包。' : draft.executor === 'local_cpa' ? '分析、修改、生成和裁判均经本机 CPA 调用 API。' : '在本机运行，继承服务启动时的认证。'}</p></div><div className="preference-control"><Select ariaLabel="执行环境" value={draft.executor || 'local'} onValueChange={executor => update({executor})} options={[{value: 'local', label: '本机 Claude Code'}, {value: 'local_cpa', label: '本机 Agent SDK · CPA'}, {value: 'doubao', label: '豆包'}]}/></div></div>
      <div className="preference-row"><div className="preference-label"><label htmlFor="judge-model">分析与生成模型</label><p>{draft.executor === 'local_cpa' ? '5.5 原名按同档位映射为 CPA 的 5.6 别名；不改变上游模型。' : '用于本机分析、修改和生成，不设置豆包模型。'}</p></div><div className="preference-control"><Input id="judge-model" value={draft.model} onChange={e => update({model: e.target.value})}/></div></div>
      <div className="preference-row"><div className="preference-label"><label htmlFor="model-budget">单次调用预算</label><p>分析、修改、生成和评价分别计费。</p></div><div className="preference-control budget-control"><span aria-hidden="true">$</span><Input id="model-budget" type="number" min={0.1} max={100} step={0.5} value={draft.budget} onChange={e => update({budget: Number(e.target.value)})}/><span>/ 次</span></div></div>
    </div><p className="preference-footnote">预算为模型费用的估算停止阈值，可能超出；不含生图等外部工具费用，估值不等于实际扣款或剩余额度。</p></section>
    <section className="preference-group" aria-labelledby="permission-heading"><h2 id="permission-heading">生成权限</h2><div className="preference-surface"><div className="preference-row"><div className="preference-label"><h3>真实生成与候选修改</h3><p>{draft.generationEnabled ? '保存后开放入口，每次执行仍需确认。' : '已暂停。已有产物仍可预览和评价。'}</p></div><button className="preference-switch" role="switch" aria-label="允许真实生成与候选修改" aria-checked={draft.generationEnabled} onClick={() => {const enabled = !draft.generationEnabled; if (!enabled || window.confirm('恢复平台中的真实生成和 skill 候选修改入口？每次启动仍会确认费用与飞书写入；不会立即执行。')) update({generationEnabled: enabled});}}><span/></button></div></div></section></>}
    <section className="preference-group" aria-labelledby="skill-heading"><h2 id="skill-heading">平台 skill</h2><div className="preference-surface">
      <div className="preference-row"><div className="preference-label"><h3>skill-eval</h3>{team ? <p>同事用自己的 Claude Code 上传版本和产物、当裁判交卷。包里带 CLI 和本服务地址，解压到 <code>~/.claude/skills/</code>，再用账号菜单里的 CLI Token 登录。</p> : <p>让 Claude Code 操作这个平台：登记版本、派发测试、读取评价与提案。解压到 <code>~/.claude/skills/</code> 即可使用，包里的平台目录已写成这台服务的位置。</p>}</div><a className="skill-download" href={`${base}/skill-package`} download="skill-eval.zip"><Download size={16}/>下载</a></div>
    </div></section>
    <section className="preference-group" aria-labelledby="appearance-heading"><h2 id="appearance-heading">外观与访问</h2><div className="preference-surface">
      <div className="preference-row"><div className="preference-label"><h3>外观</h3><p>只影响这台浏览器，立即生效。</p></div><div className="preview-mode theme-choice" role="radiogroup" aria-label="外观">{(['light', 'dark'] as const).map(value => <Button key={value} size="sm" variant={theme === value ? 'secondary' : 'ghost'} role="radio" aria-checked={theme === value} aria-pressed={theme === value} onClick={() => setTheme(value)}>{value === 'light' ? '浅色' : '深色'}</Button>)}</div></div>
      <div className="preference-row"><div className="preference-label"><h3>访问范围</h3><p>{team ? '管理员可见全部项目；同事可见自己创建的或已分享的项目。' : `服务只监听本机 ${location.host}，其他设备无法打开。`}</p></div><span className="access-scope"><span className="online-dot"/>{team ? '个人 + 分享' : '仅本机'}</span></div>
      {team && currentProject && <div className="preference-row"><div className="preference-label"><h3>分享本项目给团队</h3><p>{currentProject.shared ? '其他已登录同事可以看到此项目。' : '仅管理员和创建者可见。'}</p></div><button className="preference-switch" role="switch" aria-label="分享本项目给团队" aria-checked={Boolean(currentProject.shared)} disabled={sharing} onClick={toggleShare}><span/></button></div>}
    </div></section>
    <details className="preference-boundaries"><summary>使用边界与版本信息</summary><div className="disclosure-body"><p>评价仅使用已选裁判 skill 的规则，裁判只开放读取和联网查资料工具。原 skill 不自动覆盖；只登记可信目录，目录不是安全沙箱。</p>{draft.judgeId && <p>裁判快照：{state.judges.find(j=>j.id===draft.judgeId)?.hash}</p>}<p>豆包派发由 Claude Code 执行，没有后台常驻 Agent。上传前确认 ProtoHub Task 范围。</p><p>Promptfoo 0.125.1 / Claude Agent SDK 0.3.273。</p></div></details>
    </div>
    {(dirty || saved) && <div className="lt-float save-float" role="status">{dirty ? <><span>有未保存的更改</span><Button variant="ghost" onClick={() => { setDraft(state.settings); }}>放弃</Button><Button loading={busy} onClick={save}>保存</Button></> : <span><Check size={15}/>已保存</span>}</div>}
    {register && <RegisterDialog kind="judge" close={() => setRegister(false)}/>}
  </div>;
}

export function RegisterDialog({kind, close}: {kind: 'judge' | 'skill'; close: () => void}) {
  const api = useApi(); const projectId = useProjectId(); const {busy, error, act} = useAction(); const [path, setPath] = useState(''); const [name, setName] = useState('');
  return <Modal title={kind === 'judge' ? '登记裁判 skill' : '登记 skill 版本'} onClose={close}><p className="muted">复制目录内容为平台快照，不修改原目录。只登记你信任的本地 skill，不会自动运行。</p><label className="field">版本名称<Input value={name} onChange={e => setName(e.target.value)} placeholder="例如：PPT 视觉裁判 v1"/></label><label className="field">包含 SKILL.md 的绝对目录<Input value={path} onChange={e => setPath(e.target.value)} placeholder="/Volumes/Data/…/my-skill"/></label><ErrorMessage error={error}/><div className="modal-actions"><Button variant="ghost" onClick={close}>取消</Button><Button disabled={!name.trim() || !path.trim()} loading={busy} onClick={() => act(() => api('/revisions', 'POST', {name, path, kind, ...(kind === 'skill' ? {projectId} : {})}), close)}>保存快照</Button></div></Modal>;
}
