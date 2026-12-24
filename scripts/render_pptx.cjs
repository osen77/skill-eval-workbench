#!/usr/bin/env node
const fs = require('node:fs/promises');
const path = require('node:path');
const os = require('node:os');
const crypto = require('node:crypto');
const {chromium} = require(path.join(os.homedir(), '.openclaw/node_modules/playwright-core'));

async function main() {
  const [artifact, expectedHash, countText, directory] = process.argv.slice(2);
  if (!artifact || !/^[a-zA-Z0-9-]+$/.test(artifact) || !/^[a-f0-9]{64}$/.test(expectedHash) || !directory) throw new Error('渲染参数无效');
  const expectedCount = Number(countText);
  if (!Number.isInteger(expectedCount) || expectedCount < 1) throw new Error('页数无效');
  if ((await fs.readdir(directory)).length) throw new Error('渲染目录必须为空');
  const browser = await chromium.connectOverCDP('http://127.0.0.1:9222');
  let page;
  try {
    page = await browser.contexts()[0].newPage();
    await page.setViewportSize({width: 1700, height: 1200});
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === 'http://127.0.0.1:4783' || ['data:', 'blob:'].includes(url.protocol) ? route.continue() : route.abort();
    });
    await page.goto('http://127.0.0.1:4783/render?artifact=' + encodeURIComponent(artifact));
    await page.waitForFunction(() => window.skillEvalRenderer || document.querySelector('.pptx-render-workspace [role="alert"]'), undefined, {timeout: 120000});
    const metadata = await page.evaluate(() => {
      const r = window.skillEvalRenderer;
      if (!r) throw new Error(document.querySelector('[role="alert"]')?.textContent || '渲染器未就绪');
      return {count:r.count, sourceSha256:r.sourceSha256, renderer:r.renderer, rendererVersion:r.version};
    });
    if (metadata.sourceSha256 !== expectedHash || metadata.count !== expectedCount) throw new Error('渲染器源 hash 或页数与已入库文件不一致');
    const pages = [];
    for (let index = 0; index < expectedCount; index++) {
      await page.evaluate(index => window.skillEvalRenderer.show(index), index);
      const name = `p${String(index + 1).padStart(2,'0')}.png`;
      const buffer = await page.locator('[data-render-slide]').screenshot({path:path.join(directory,name), animations:'disabled'});
      pages.push({number:index + 1, path:name, sha256:crypto.createHash('sha256').update(buffer).digest('hex')});
    }
    const manifest = {sourceArtifactId:artifact, sourceSha256:expectedHash, renderer:metadata.renderer, rendererVersion:metadata.rendererVersion, renderedAt:new Date().toISOString(), pages};
    await fs.writeFile(path.join(directory,'render-manifest.json'), JSON.stringify(manifest,null,2), {mode:0o600});
    console.log(JSON.stringify({directory, pageCount:pages.length, sourceSha256:expectedHash}));
  } finally {
    if (page) await page.close();
    await browser.close();
  }
}
main().catch(error => { console.error(error.message); process.exitCode=1; });
