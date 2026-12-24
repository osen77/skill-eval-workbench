import { createContext, useContext, useEffect, useRef, useState } from 'react';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import type { Case, Me, Project, Run, State } from './types';

export const ApiContext = createContext('/api');
// 当前项目 ID：新建用例、登记版本、保存设置时带上。
export const ProjectContext = createContext('');
export function useProjectId() { return useContext(ProjectContext); }

export function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() => (typeof window !== 'undefined' ? window.matchMedia(query).matches : false));
  useEffect(() => {
    const media = window.matchMedia(query);
    const update = () => setMatches(media.matches);
    update();
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, [query]);
  return matches;
}

// 长列表渐进渲染：首屏只挂载少量节点，滚动接近底部时自动追加，避免移动端切页/返回时同步建数千个 DOM。
export function useProgressiveCount(total: number, initial: number, step: number, resetKey: string, enabled = true) {
  const [count, setCount] = useState(() => Math.min(total, initial));
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    setCount(Math.min(total, initial));
  }, [resetKey, initial]);
  useEffect(() => {
    if (!enabled || count >= total) return;
    const node = sentinelRef.current;
    if (!node || typeof IntersectionObserver === 'undefined') {
      setCount(total);
      return;
    }
    const observer = new IntersectionObserver(
      entries => {
        if (entries.some(e => e.isIntersecting)) {
          setCount(c => Math.min(total, c + step));
        }
      },
      { rootMargin: '640px 0px' },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [enabled, count, total, step]);
  return { visibleCount: Math.min(total, count), hasMore: count < total, sentinelRef };
}

// 页面只看当前项目：用例和版本按 projectId 过滤，运行、评价、提案、反馈跟着用例走；裁判、产物类型、基准取项目上的。
export function scopeState(state: State, project: Project): State {
  const cases = state.cases.filter(c => c.projectId === project.id); const caseIds = new Set(cases.map(c => c.id));
  const runs = state.runs.filter(r => caseIds.has(r.caseId)); const runIds = new Set(runs.map(r => r.id));
  return { ...state, cases, runs, revisions: state.revisions.filter(v => v.projectId === project.id),
    feedback: state.feedback.filter(f => caseIds.has(f.caseId)), proposals: state.proposals.filter(p => caseIds.has(p.caseId)),
    evaluations: state.evaluations.filter(e => runIds.has(e.runId)), pairings: state.pairings.filter(p => runIds.has(p.leftId)),
    settings: { ...state.settings, judgeId: project.judgeId, outputKind: project.outputKind, groupIds: project.groupIds ?? [] }, baselineId: project.baselineId };
}
export function useApi() {
  const base = useContext(ApiContext);
  return async function api<T = unknown>(path: string, method = 'GET', body?: unknown): Promise<T> {
    const form = body instanceof FormData;
    const response = await fetch(base + path, { method, headers: { 'X-Skill-Eval': '1', ...(!form && body !== undefined ? { 'Content-Type': 'application/json' } : {}) }, body: body === undefined ? undefined : form ? body : JSON.stringify(body) });
    const text = await response.text();
    let data: any; try { data = JSON.parse(text); } catch { throw new Error(text || `请求失败 ${response.status}`); }
    if (!response.ok) throw new Error(data.error || `请求失败 ${response.status}`);
    return data as T;
  };
}

// 状态轮询 ETag 缓存：命中 304 时直接复用旧对象引用，跳过 JSON.parse 和全树重渲染。
const stateCache = new Map<string, { etag: string; data: State }>();
const activeStatusRe = /^(running|submitted|analyzing|applying|awaiting)$|_(running|submitted)$/;
function hasActiveWork(st?: State): boolean {
  if (!st) return false;
  return (
    st.runs.some(r => activeStatusRe.test(r.status)) ||
    st.evaluations.some(e => activeStatusRe.test(e.status)) ||
    st.proposals.some(p => activeStatusRe.test(p.status))
  );
}

export function useStateData(scope?: { project?: string; caseId?: string; projectOnly?: boolean }) {
  const base = useContext(ApiContext);
  const params = new URLSearchParams({ compact: '1' });
  if (scope?.projectOnly) params.set('scope', 'project');
  if (scope?.project) params.set('project', scope.project);
  else if (scope?.caseId) params.set('case', scope.caseId);
  const endpoint = `${base}/state?${params.toString()}`;
  return useQuery({
    queryKey: ['state', base, scope?.projectOnly ? 'p' : 'all', scope?.project ?? '', scope?.project ? '' : (scope?.caseId ?? '')],
    placeholderData: keepPreviousData,
    queryFn: async (): Promise<State> => {
      const cached = stateCache.get(endpoint);
      const headers: Record<string, string> = { 'X-Skill-Eval': '1' };
      if (cached?.etag) headers['If-None-Match'] = cached.etag;
      const response = await fetch(endpoint, { method: 'GET', headers });
      if (response.status === 304 && cached) return cached.data;
      const text = await response.text();
      let data: any;
      try { data = JSON.parse(text); } catch { throw new Error(text || `请求失败 ${response.status}`); }
      if (!response.ok) throw new Error(data.error || `请求失败 ${response.status}`);
      const etag = response.headers.get('ETag') ?? '';
      if (etag) stateCache.set(endpoint, { etag, data: data as State });
      return data as State;
    },
    // 有任务在跑时 4s 轮询，空闲时放宽到 30s 且后台不轮询，大幅降低移动端主线程与流量开销。
    refetchInterval: query => (hasActiveWork(query.state.data) ? 4000 : 30000),
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: false,
    staleTime: 8000,
  });
}
export function useMe() {
  const api = useApi();
  return useQuery({ queryKey: ['me'], queryFn: () => api<Me>('/me'), staleTime: Infinity });
}
export function isLoggedInMe(me?: Me): boolean {
  return !!me && (me.role === 'owner' || me.role === 'member' || !!me.openId);
}
// 按创建时间从新到旧；时间相同时后登记的在前（导入记录的 createdAt 可能早于登记顺序）。
export function newestFirst<T extends { createdAt: string }>(items: T[]): T[] {
  return items.map((item, index) => ({ item, index, at: Date.parse(item.createdAt) || 0 })).sort((a, b) => b.at - a.at || b.index - a.index).map(x => x.item);
}
// 排序偏好分两组，存本机：「用例」管侧栏、对比页下拉和「全部」页的分组顺序；「运行记录」管看片台里同一用例内的行和对比页的版本下拉。
// 用例没有更新时间字段，取它最近一次运行或反馈的时间；运行的更新时间取完成时间，没完成取创建时间。
export type CaseSortKey = 'created' | 'updated' | 'name';
export interface CaseSort { key: CaseSortKey; desc: boolean }
export type SortGroup = 'cases' | 'runs';
const sortStore: Record<SortGroup, string> = { cases: 'skill-eval-case-sort', runs: 'skill-eval-run-sort' };
export function loadSort(group: SortGroup): CaseSort {
  try { const v = JSON.parse(localStorage.getItem(sortStore[group]) ?? ''); if (['created', 'updated', 'name'].includes(v?.key)) return { key: v.key, desc: !!v.desc }; } catch { /* 用默认 */ }
  return { key: 'created', desc: true };
}
export function saveSort(group: SortGroup, sort: CaseSort) { localStorage.setItem(sortStore[group], JSON.stringify(sort)); }
const at = (iso?: string) => (iso && Date.parse(iso)) || 0;
const byName = (a: string, b: string) => a.localeCompare(b, 'zh-CN', { numeric: true });
export function caseUpdatedAt(state: State, c: Case) {
  let t = at(c.createdAt);
  for (const r of state.runs) if (r.caseId === c.id) t = Math.max(t, at(r.createdAt), at(r.finishedAt));
  for (const f of state.feedback) if (f.caseId === c.id) t = Math.max(t, at(f.createdAt));
  return t;
}
// 先按新到旧排一遍，名称或时间相同的仍然新的在前。
export function sortCases(state: State, sort: CaseSort): Case[] {
  const list = newestFirst(state.cases); const dir = sort.desc ? -1 : 1;
  if (sort.key === 'name') return list.sort((a, b) => dir * byName(a.name, b.name));
  const time = new Map<string, number>(list.map(c => [c.id, at(c.createdAt)]));
  if (sort.key === 'updated') {
    for (const r of state.runs) {
      const prev = time.get(r.caseId);
      if (prev !== undefined) time.set(r.caseId, Math.max(prev, at(r.createdAt), at(r.finishedAt)));
    }
    for (const f of state.feedback) {
      const prev = time.get(f.caseId);
      if (prev !== undefined) time.set(f.caseId, Math.max(prev, at(f.createdAt)));
    }
  }
  return list.sort((a, b) => dir * ((time.get(a.id) ?? 0) - (time.get(b.id) ?? 0)));
}
// 运行记录排序：先按新到旧排一遍，名称或时间相同的仍然新的在前。
export function sortRuns(runs: Run[], sort: CaseSort): Run[] {
  const list = newestFirst(runs); const dir = sort.desc ? -1 : 1;
  if (sort.key === 'name') return list.sort((a, b) => dir * byName(a.label, b.label));
  const time = new Map(list.map(r => [r.id, sort.key === 'updated' ? Math.max(at(r.createdAt), at(r.finishedAt)) : at(r.createdAt)]));
  return list.sort((a, b) => dir * ((time.get(a.id) ?? 0) - (time.get(b.id) ?? 0)));
}
// 今天只写时间，昨天写「昨天 14:30」，更早写日期（跨年带年份）。按本地时区算自然日。
export function formatCreatedAt(iso: string, now = new Date()): string {
  const d = new Date(iso); if (Number.isNaN(d.getTime())) return '';
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const time = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  const diff = Math.round((day(now) - day(d)) / 86400000);
  if (diff === 0) return time;
  if (diff === 1) return `昨天 ${time}`;
  return d.getFullYear() === now.getFullYear() ? `${d.getMonth() + 1}月${d.getDate()}日` : `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`;
}
export function useRefresh() { const q = useQueryClient(); return () => q.invalidateQueries({ queryKey: ['state'] }); }
export function usePatchState() {
  const q = useQueryClient();
  return (updater: (st: State) => State) => {
    for (const [k, v] of stateCache.entries()) {
      stateCache.set(k, { ...v, data: updater(v.data) });
    }
    q.setQueriesData<State>({ queryKey: ['state'] }, old => (old ? updater(old) : old));
  };
}
export function useArtifactUrl() { const base = useContext(ApiContext); return (id: string, download = false) => `${base}/artifact/${encodeURIComponent(id)}${download ? '?download=1' : ''}`; }

// 长图/竖图判定：高宽比 > 0.78（高于 4:3，涵盖 1:1 方表、竖版文档与 Excel 长表；16:9 / 4:3 PPT 不触发）。
export function isTallImage(width: number, height: number, threshold = 0.78): boolean {
  return width > 0 && height / width > threshold;
}
export function markTallImage(e: { currentTarget: HTMLImageElement }) {
  const img = e.currentTarget;
  if (isTallImage(img.naturalWidth, img.naturalHeight)) {
    img.dataset.tall = '1';
  } else {
    delete img.dataset.tall;
  }
  // 极宽横幅（> 2.05:1）缩略图保留 contain，其余 16:9 / 4:3 / 1:1 / 长表全部满宽顶对齐展示。
  if (img.naturalHeight > 0 && img.naturalWidth / img.naturalHeight > 2.05) {
    img.dataset.wide = '1';
  } else {
    delete img.dataset.wide;
  }
}
