import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router';
import type { Presentation } from '@web-ppt/core';
import { useArtifactUrl } from '../api';
import { sanitizePptxSvg } from './pptxRendering';

declare global {
  interface Window {
    skillEvalRenderer?: { count: number; sourceSha256: string; renderer: string; version: string; show: (index: number) => Promise<void> };
  }
}

export function PptxRender() {
  const [params] = useSearchParams();
  const url = useArtifactUrl()(params.get('artifact') || '');
  const image = useRef<HTMLImageElement>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    let cancelled = false, blob = '';
    let pres: Presentation | undefined;
    const abort = new AbortController();
    delete window.skillEvalRenderer;
    void (async () => {
      const response = await fetch(url, {signal: abort.signal});
      if (!response.ok) throw new Error('无法读取源 PPTX');
      const data = await response.arrayBuffer();
      if (data.byteLength > 20 * 1024 * 1024) throw new Error('PPTX 超过 20 MiB 渲染上限');
      const hash = await crypto.subtle.digest('SHA-256', data);
      const {parse, slideToSvgFile} = await import('@web-ppt/core');
      const parsed = await parse(data, {lazy: true});
      if (cancelled) { parsed.dispose?.(); return; }
      pres = parsed;
      window.skillEvalRenderer = {
        count: parsed.slides.length,
        sourceSha256: Array.from(new Uint8Array(hash), value => value.toString(16).padStart(2, '0')).join(''),
        renderer: '@web-ppt/core', version: '0.4.5',
        show: async (index: number) => {
          if (!Number.isInteger(index) || !parsed.slides[index] || !image.current) throw new Error('无效页码');
          const raw = await slideToSvgFile(parsed, parsed.slides[index]);
          const clean = sanitizePptxSvg(raw);
          const images = new DOMParser().parseFromString(clean, 'image/svg+xml').querySelectorAll('image');
          if ([...images].some(img => !(img.getAttribute('href') || img.getAttribute('xlink:href')))) throw new Error('图片未能内嵌，停止截图以避免缺图入库');
          if (!clean || cancelled) throw new Error('无法安全渲染该页');
          if (blob) URL.revokeObjectURL(blob);
          blob = URL.createObjectURL(new Blob([clean], {type: 'image/svg+xml'}));
          const element = image.current;
          element.src = blob;
          await element.decode();
          await document.fonts.ready;
          element.style.width = '1600px';
          element.style.height = `${Math.round(1600 * element.naturalHeight / element.naturalWidth)}px`;
          element.dataset.page = String(index + 1);
          await new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())));
        },
      };
    })().catch(e => { if (!cancelled) setError(String(e.message || e)); });
    return () => { cancelled = true; abort.abort(); delete window.skillEvalRenderer; pres?.dispose?.(); if (blob) URL.revokeObjectURL(blob); };
  }, [url]);
  return <div className="pptx-render-workspace">{error && <p role="alert">{error}</p>}<img ref={image} data-render-slide="true" alt="自动渲染页面"/></div>;
}
