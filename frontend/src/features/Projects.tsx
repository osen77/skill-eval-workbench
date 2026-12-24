import { useState } from 'react';
import { Button, Input, Popover, PopoverContent, PopoverTrigger, Select } from '@protohub/ui';
import { Check, ChevronsUpDown, Plus, Share2 } from 'lucide-react';
import { newestFirst, useApi, usePatchState } from '../api';
import { ErrorMessage, Modal, useAction } from '../components';
import type { OutputKind, Project } from '../types';

const outputKinds: { value: OutputKind; label: string }[] = [
  { value: 'pptx', label: 'PPT（.pptx）' }, { value: 'xlsx', label: 'Excel' }, { value: 'image', label: '图片' }, { value: 'html', label: 'HTML 页面' }, { value: 'markdown', label: 'Markdown 文档' },
];

// 左上角项目切换器：一个被测 skill 一个项目，切换后回到该项目首页。
export function ProjectSwitcher({
  projects,
  current,
  onSwitch,
  locked = false,
  canCreate = false,
  canShare = false,
  isTeam = false,
}: {
  projects: Project[];
  current: Project;
  onSwitch: (id: string) => void;
  locked?: boolean;
  canCreate?: boolean;
  canShare?: boolean;
  isTeam?: boolean;
}) {
  const api = useApi();
  const patchState = usePatchState();
  const [open, setOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [sharing, setSharing] = useState(false);
  if (locked) {
    return <div className="project-switch project-switch-locked"><strong>{current.name}</strong></div>;
  }
  const toggleShare = async () => {
    setSharing(true);
    try {
      const updated = await api<Project>(`/projects/${encodeURIComponent(current.id)}/share`, 'PUT', { shared: !current.shared });
      patchState(st => ({
        ...st,
        projects: st.projects.map(p => p.id === updated.id ? updated : p),
      }));
      setOpen(false);
    } finally {
      setSharing(false);
    }
  };
  return <>
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger><button type="button" className="project-switch" aria-label={`当前项目 ${current.name}，切换项目`}><strong>{current.name}</strong><ChevronsUpDown size={14}/></button></PopoverTrigger>
      <PopoverContent className="project-menu" align="start">
        {newestFirst(projects).map(p => <button type="button" key={p.id} className={p.id === current.id ? 'on' : ''} onClick={() => { setOpen(false); onSwitch(p.id); }}><span className="nav-text">{p.name}</span><span style={{display: 'inline-flex', alignItems: 'center', gap: 6, flex: 'none'}}>{isTeam && p.shared && <Share2 size={13} aria-label="已分享给团队" style={{color: 'var(--text-tertiary)'}}/>}{p.id === current.id && <Check size={15}/>}</span></button>)}
        {(canShare || canCreate) && (
          <div className="project-menu-create">
            {canShare && (
              <button type="button" disabled={sharing} onClick={toggleShare}>
                <Share2 size={15}/>
                {current.shared ? '取消团队分享' : '分享给团队'}
              </button>
            )}
            {canCreate && (
              <button type="button" onClick={() => { setOpen(false); setCreating(true); }}>
                <Plus size={15}/>新建项目
              </button>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
    {creating && <ProjectDialog close={() => setCreating(false)} created={onSwitch}/>}
  </>;
}

export function ProjectDialog({ close, created }: { close: () => void; created: (id: string) => void }) {
  const api = useApi(); const { busy, error, act } = useAction(); const [name, setName] = useState(''); const [kind, setKind] = useState<OutputKind>('pptx');
  const submit = () => { let id = ''; act(async () => { id = (await api<Project>('/projects', 'POST', { name: name.trim(), outputKind: kind })).id; }, () => { close(); created(id); }); };
  return <Modal title="新建项目" onClose={close}>
    <p className="muted">一个被测 skill 一个项目，用例、版本和裁判分开管理。</p>
    <label className="field">项目名称<Input value={name} onChange={e => setName(e.target.value)} placeholder="例如：飞书卡片 Skill" maxLength={40} autoFocus onKeyDown={e => { if (e.key === 'Enter' && name.trim()) submit(); }}/></label>
    <label className="field">产物类型<Select ariaLabel="产物类型" value={kind} onValueChange={v => setKind(v as OutputKind)} options={outputKinds}/></label>
    <ErrorMessage error={error}/>
    <div className="modal-actions"><Button variant="ghost" onClick={close}>取消</Button><Button disabled={!name.trim()} loading={busy} onClick={submit}>创建</Button></div>
  </Modal>;
}
