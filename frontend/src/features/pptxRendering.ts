// 适配自 ProtoHub PptxViewer.tsx 的 sanitizePptxSvg；额外移除 style，避免内嵌 CSS 外联。
export function sanitizePptxSvg(svgText: string): string {
  const doc = new DOMParser().parseFromString(svgText, 'image/svg+xml');
  if (doc.querySelector('parsererror')) return '';
  doc.querySelectorAll('script, style, iframe, object, embed, foreignObject').forEach(el => el.remove());
  doc.querySelectorAll('*').forEach(el => {
    for (const attr of el.getAttributeNames()) {
      if (attr.toLowerCase().startsWith('on')) { el.removeAttribute(attr); continue; }
      const value = el.getAttribute(attr) || '';
      if (['href', 'xlink:href', 'src'].includes(attr) && !value.trim().startsWith('#') && !/^data:image\/(?:png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=]+$/i.test(value.trim())) { el.removeAttribute(attr); continue; }
      if (/url\s*\(/i.test(value)) el.setAttribute(attr, value.replace(/url\(\s*["']?(?!#)[^"')]+["']?\s*\)/gi, 'none'));
    }
  });
  return new XMLSerializer().serializeToString(doc);
}
