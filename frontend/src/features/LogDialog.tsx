import { useQuery } from '@tanstack/react-query';
import { useApi } from '../api';
import { Modal, ErrorMessage } from '../components';

export function LogDialog({id, close}: {id: string; close: () => void}) {const api = useApi(); const result = useQuery({queryKey: ['log', id], queryFn: () => api<{text: string; bytes?: string}>(`/jobs/${id}/log`), refetchInterval: 3000}); return <Modal title="运行日志" wide onClose={close}><p className="muted">最近 128 KB；凭证相关行已隐藏。</p><ErrorMessage error={result.error?.message}/><pre className="log-view">{result.data?.text || '正在读取…'}</pre></Modal>;}
