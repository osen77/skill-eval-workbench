import { useContext, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Input, Popover, PopoverTrigger, PopoverContent } from '@protohub/ui';
import { Copy, Download, KeyRound, Trash2 } from 'lucide-react';
import { ApiContext, formatCreatedAt, useApi } from '../api';
import { ErrorMessage, Modal, useAction } from '../components';
import type { ApiToken, Me } from '../types';

// 侧栏左下角的当前身份。本机入口（含 ProtoHub 本机服务）没有会话可退，只展示身份。
// 团队服务里同事从这里领 CLI Token、下载 skill：设置页只给管理员。
export function AccountFooter({ me }: { me: Me }) {
  const base = useContext(ApiContext); const [tokens, setTokens] = useState(false);
  const team = me.profile === 'team';
  const face = <>{me.avatar ? <img className="account-avatar" src={me.avatar} alt=""/> : <span className="account-avatar" aria-hidden>{me.name.slice(0, 1)}</span>}<span className="nav-text">{me.name}</span></>;
  if (!team) return <div className="account-footer"><div className="account-row">{face}</div></div>;
  return <div className="account-footer"><Popover><PopoverTrigger><button type="button" className="account-row" aria-label={`当前账号 ${me.name}`}>{face}</button></PopoverTrigger>
    <PopoverContent className="account-menu" side="top" align="start">
      {team && me.canToken && <button type="button" onClick={() => setTokens(true)}><KeyRound size={15}/>CLI Token</button>}
      {team && <a className="account-menu-link" href={`${base}/skill-package`} download="skill-eval.zip"><Download size={15}/>下载 skill</a>}
    </PopoverContent></Popover>
    {tokens && <TokenDialog close={() => setTokens(false)}/>}
  </div>;
}

function TokenDialog({ close }: { close: () => void }) {
  const api = useApi(); const queries = useQueryClient(); const { busy, error, act } = useAction();
  const list = useQuery({ queryKey: ['tokens'], queryFn: () => api<ApiToken[]>('/tokens') });
  const [label, setLabel] = useState(''); const [created, setCreated] = useState(''); const [copied, setCopied] = useState(false);
  const reload = () => queries.invalidateQueries({ queryKey: ['tokens'] });
  const create = () => act(async () => { setCreated((await api<{ token: string }>('/tokens', 'POST', { label: label.trim() })).token); setLabel(''); }, reload);
  const copy = async () => { await navigator.clipboard.writeText(`python3 ~/.claude/skills/skill-eval/scripts/skill_eval.py set-token ${created}`); setCopied(true); };
  return <Modal title="CLI Token" onClose={close}>
    <p className="muted">让你的 Claude Code 用 skill-eval 上传版本、产物和裁判结果。Token 等同你的账号权限，只显示一次。</p>
    {created ? <div className="token-created"><code>{created}</code><Button variant="outline" onClick={copy}><Copy size={15}/>{copied ? '已复制' : '复制设置命令'}</Button></div>
      : <div className="token-create"><Input aria-label="Token 名称" value={label} onChange={e => setLabel(e.target.value)} placeholder="用在哪台电脑，例如：我的 MacBook" maxLength={40}/><Button loading={busy} onClick={create}>生成</Button></div>}
    <ErrorMessage error={error || (list.error as Error | null)?.message}/>
    {(list.data ?? []).length > 0 && <ul className="token-list">{list.data!.map(t => <li key={t.id}><span>{t.label}</span><small>{formatCreatedAt(t.createdAt)} 创建{t.lastUsedAt && !t.lastUsedAt.startsWith('0001') ? ` · ${formatCreatedAt(t.lastUsedAt)} 用过` : ''}</small>
      <Button variant="ghost" size="icon" aria-label={`删除 ${t.label}`} onClick={() => act(() => api(`/tokens/${t.id}`, 'DELETE'), reload)}><Trash2 size={15}/></Button></li>)}</ul>}
  </Modal>;
}
