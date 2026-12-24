import { useEffect, useState } from 'react';
import { Button } from '@protohub/ui';
import { ChevronLeft, ChevronRight, LoaderCircle } from 'lucide-react';
import type { Presentation } from '@web-ppt/core';
import { useArtifactUrl } from '../api';
import type { Artifact } from '../types';
import { ErrorMessage } from '../components';

import { sanitizePptxSvg } from './pptxRendering';
export function PptxPreview({ artifact }: { artifact: Artifact }) {
  const url = useArtifactUrl(); const source = url(artifact.id);
  const [pres, setPres] = useState<Presentation | null>(null); const [index, setIndex] = useState(0); const [image, setImage] = useState(''); const [error, setError] = useState('');
  useEffect(() => {
    let ignore = false; let loaded: Presentation | undefined; const abort = new AbortController();
    setError(''); setPres(null); setIndex(0);
    void (async () => {
      if (artifact.size > 20 * 1024 * 1024) throw new Error('PPTX 超过 20 MB，请下载后在本地打开。');
      const response = await fetch(source, {signal: abort.signal}); if (!response.ok) throw new Error('无法读取 PPTX');
      const buffer = await response.arrayBuffer(); if (buffer.byteLength > 20 * 1024 * 1024) throw new Error('PPTX 超过预览大小上限');
      const {parse} = await import('@web-ppt/core'); const parsed = await parse(buffer, {lazy: true});
      if (ignore) { parsed.dispose?.(); return; } loaded = parsed; setPres(parsed);
    })().catch(e => { if (!ignore) setError(String(e.message || e)); });
    return () => { ignore = true; abort.abort(); loaded?.dispose?.(); };
  }, [source, artifact.size]);
  useEffect(() => {
    if (!pres?.slides[index]) return; let ignore = false; let blobUrl = ''; setImage('');
    void import('@web-ppt/core').then(async ({slideToSvgFile}) => {
      const raw = await slideToSvgFile(pres, pres.slides[index]); if (ignore) return;
      const clean = sanitizePptxSvg(raw); if (!clean) throw new Error('无法安全显示该页');
      blobUrl = URL.createObjectURL(new Blob([clean], {type: 'image/svg+xml'})); setImage(blobUrl);
    }).catch(e => { if (!ignore) setError(String(e.message || e)); });
    return () => { ignore = true; if (blobUrl) URL.revokeObjectURL(blobUrl); };
  }, [pres, index]);
  return <><p className="muted">使用与 ProtoHub 相同的浏览器渲染器。字体与排版可能不同于飞书或 PowerPoint。</p><ErrorMessage error={error}/><div className="pptx-stage">{image ? <img src={image} alt={`PPTX 第 ${index + 1} 页`}/> : !error && <div className="loading"><LoaderCircle className="spin"/>正在解析 PPTX…</div>}</div>{pres && <div className="preview-nav"><Button variant="ghost" aria-label="PPTX 上一页" disabled={index === 0} onClick={() => setIndex(index - 1)}><ChevronLeft/></Button><span>{index + 1} / {pres.slides.length}</span><Button variant="ghost" aria-label="PPTX 下一页" disabled={index >= pres.slides.length - 1} onClick={() => setIndex(index + 1)}><ChevronRight/></Button></div>}</>;
}
