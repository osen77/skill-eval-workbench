import { Fragment, useMemo, useRef, useState } from 'react';
import { diffLines } from 'diff';
import { Button } from '@protohub/ui';

type Line = { text: string; kind: 'add' | 'remove' | 'same'; old?: number; new?: number; oldBefore: number; newBefore: number };
type Range = { start: number; end: number };

export function TextDiff({ before, after, mode, path }: { before: string; after: string; mode: string; path: string }) {
  const view = useRef<HTMLDivElement>(null);
  const [expanded, setExpanded] = useState(false);
  const [active, setActive] = useState(-1);
  const [selected, setSelected] = useState('');
  const [copyStatus, setCopyStatus] = useState('');
  const data = useMemo(() => {
    const chunks = diffLines(before, after, { timeout: 1000 });
    if (!chunks) return null;
    let oldLine = 0, newLine = 0;
    const rows: Line[] = chunks.flatMap(c => {
      const lines = c.value.split('\n');
      if (lines.at(-1) === '') lines.pop();
      return lines.map(text => ({ text, kind: c.added ? 'add' : c.removed ? 'remove' : 'same', oldBefore: oldLine, newBefore: newLine, old: c.added ? undefined : ++oldLine, new: c.removed ? undefined : ++newLine }));
    });
    const changes: number[] = [];
    const ranges: Range[] = [];
    rows.forEach((row, i) => {
      if (row.kind === 'same') return;
      if (i === 0 || rows[i - 1].kind === 'same') changes.push(i);
      const start = Math.max(0, i - 3), end = Math.min(rows.length, i + 4);
      const last = ranges.at(-1);
      if (last && start <= last.end) last.end = end;
      else ranges.push({ start, end });
    });
    return { rows, ranges, changes };
  }, [before, after]);
  if (!data) return <p className="notice">差异计算超过时间上限，请在编辑器中比较这份大文件。</p>;
  const { rows, changes } = data;
  const ranges = expanded ? [{ start: 0, end: rows.length }] : data.ranges;
  function jump(index: number) {
    setActive(index);
    const target = view.current?.querySelector<HTMLElement>(`[data-change="${changes[index]}"]`);
    target?.scrollIntoView({ block: 'center' });
    target?.focus({ preventScroll: true });
  }
  function number(line: number | undefined, side: 'old' | 'new') {
    const key = `${side}:${line}`;
    return line === undefined ? <span className="diff-number"/> : <button className="diff-number" aria-label={`${side === 'old' ? '原版本' : '新版本'}第 ${line} 行`} aria-pressed={selected === key} onClick={() => { setSelected(key); setCopyStatus(''); }}>{line}</button>;
  }
  function cell(row: Line | undefined, side: 'old' | 'new') {
    if (!row) return <div className="diff-line gap"/>;
    return <div className={`diff-line ${row.kind} ${selected === `${side}:${row[side]}` ? 'selected' : ''}`}>
      {number(row[side], side)}<b>{row.kind === 'add' ? '+' : row.kind === 'remove' ? '−' : ' '}</b><code>{row.text || ' '}</code>
    </div>;
  }
  function renderRows(start: number, end: number) {
    if (mode === 'unified') return rows.slice(start, end).map((row, offset) => <div key={start + offset} tabIndex={-1} data-change={start + offset} className={`diff-line ${row.kind} ${selected === `old:${row.old}` || selected === `new:${row.new}` ? 'selected' : ''}`}>
      {number(row.old, 'old')}{number(row.new, 'new')}<b>{row.kind === 'add' ? '+' : row.kind === 'remove' ? '−' : ' '}</b><code>{row.text || ' '}</code>
    </div>);
    const pairs: { left?: Line; right?: Line; index: number }[] = [];
    for (let i = start; i < end;) {
      if (rows[i].kind === 'same') { pairs.push({ left: rows[i], right: rows[i], index: i++ }); continue; }
      const first = i, removed: Line[] = [], added: Line[] = [];
      while (i < end && rows[i].kind !== 'same') {
        (rows[i].kind === 'remove' ? removed : added).push(rows[i++]);
      }
      for (let j = 0; j < Math.max(removed.length, added.length); j++) pairs.push({ left: removed[j], right: added[j], index: first + j });
    }
    return pairs.map(pair => <div key={pair.index} className="diff-pair" tabIndex={-1} data-change={pair.index}>{cell(pair.left, 'old')}{cell(pair.right, 'new')}</div>);
  }
  return <>
    <div className="diff-navigation"><span>{active < 0 ? `${changes.length} 处改动` : `第 ${active + 1} / ${changes.length} 处改动`}</span><Button variant="ghost" disabled={active <= 0} onClick={() => jump(active - 1)}>上一处</Button><Button variant="ghost" disabled={active >= changes.length - 1} onClick={() => jump(active + 1)}>下一处</Button><Button variant="ghost" onClick={() => setExpanded(!expanded)}>{expanded ? '收起未修改行' : '展开全部行'}</Button></div>
    <div className="line-diff" ref={view} aria-label={mode === 'split' ? '并排行级差异' : '统一行级差异'}>
      <div className={`diff-columns ${mode === 'split' ? 'diff-pair' : ''}`}>{mode === 'split' ? <><span>原版本</span><span>新版本</span></> : <span>原行号 / 新行号</span>}</div>
      {ranges.map((range, index) => {
        const lines = rows.slice(range.start, range.end), first = lines[0];
        if (!first) return null;
        const oldCount = lines.filter(r => r.old !== undefined).length, newCount = lines.filter(r => r.new !== undefined).length;
        const hidden = range.start - (ranges[index - 1]?.end ?? 0);
        return <Fragment key={range.start}>
          {hidden > 0 && <button className="diff-fold" onClick={() => setExpanded(true)}>展开 {hidden} 行未修改内容</button>}
          <div className="diff-hunk">@@ -{first.oldBefore + (oldCount ? 1 : 0)},{oldCount} +{first.newBefore + (newCount ? 1 : 0)},{newCount} @@</div>
          {renderRows(range.start, range.end)}
        </Fragment>;
      })}
      {(ranges.at(-1)?.end ?? 0) < rows.length && <button className="diff-fold" onClick={() => setExpanded(true)}>展开末尾 {rows.length - (ranges.at(-1)?.end ?? 0)} 行未修改内容</button>}
    </div>
    <div className="diff-location" aria-live="polite">{selected ? <><code>{path}:{selected.split(':')[1]}（{selected.startsWith('old:') ? '原版本' : '新版本'}）</code><Button variant="ghost" onClick={async () => { try { await navigator.clipboard.writeText(`${path}:${selected.split(':')[1]}（${selected.startsWith('old:') ? '原版本' : '新版本'}）`); setCopyStatus('已复制'); } catch { setCopyStatus('复制失败，请选中文字复制'); } }}>复制位置</Button><span>{copyStatus}</span></> : '点击行号，定位并引用具体修改。'}</div>
  </>;
}
