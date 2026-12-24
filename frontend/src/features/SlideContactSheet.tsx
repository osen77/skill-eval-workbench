import { Button } from '@protohub/ui';
import { markTallImage, useArtifactUrl } from '../api';
import type { Page } from '../types';

export function PreviewMode({ aggregate, onChange }: { aggregate: boolean; onChange: (value: boolean) => void }) {
  return <div className="preview-mode" role="group" aria-label="预览模式">
    <Button size="sm" variant={aggregate ? 'ghost' : 'secondary'} aria-pressed={!aggregate} onClick={() => onChange(false)}>单页</Button>
    <Button size="sm" variant={aggregate ? 'secondary' : 'ghost'} aria-pressed={aggregate} onClick={() => onChange(true)}>聚合</Button>
  </div>;
}

export function SlideContactSheet({ pages, label, onSelect }: { pages: (Page | undefined)[]; label: string; onSelect: (index: number) => void }) {
  const url = useArtifactUrl();
  return <div className="slide-contact-sheet" aria-label={`${label} 聚合页图`}>
    {pages.map((page, i) => <button key={i} className="contact-sheet-page" onClick={() => onSelect(i)} aria-label={page ? `查看${label}第 ${page.number} 页` : `查看第 ${i + 1} 页`} title={page?.imageSource || page?.title}>
      {page?.artifactId ? <img src={url(page.artifactId)} alt={page.title} loading="lazy" decoding="async" onLoad={markTallImage}/> : <span className="contact-sheet-missing">{page ? '暂无截图' : '暂无页面'}</span>}
      <span className="contact-sheet-number">{page?.number ?? '—'}</span>
    </button>)}
  </div>;
}
