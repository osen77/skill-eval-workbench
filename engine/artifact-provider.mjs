import { readFile } from 'node:fs/promises';

// 只回放已有产物清单。真正的评价交给 Promptfoo agent-rubric，绝不重新生成 PPT。
export default class ArtifactProvider {
  constructor(options) { this.config = options.config; }
  id() { return 'skill-eval-artifacts'; }
  async callApi() {
    const manifest = JSON.parse(await readFile(this.config.manifest, 'utf8'));
    return { output: JSON.stringify(manifest), metadata: { importedArtifacts: true, runId: manifest.runId } };
  }
}
