import type { OutputKind, Run, State } from '../types';

// 查看器：按被测 Skill 的产物类型决定「评价单位怎么切、缩略图怎么取、能否按单位对齐」。
// 目前只实现 PPT；图片、Markdown、HTML 等有真实 Skill 时再补，约束见 DESIGN.md。
export interface Unit { number: number; title: string; artifactId?: string }
export interface Viewer {
  kind: OutputKind;
  unit: string;                  // 评价单位的量词，如「页」「张」
  alignable: boolean;            // 能否按单位序号纵向对齐比较
  units: (run: Run) => Unit[];
}

const pptx: Viewer = {
  kind: 'pptx', unit: '页', alignable: true,
  units: run => (run.pages ?? []).map(p => ({ number: p.number, title: p.title, artifactId: p.artifactId })),
};
const xlsx: Viewer = {
  kind: 'xlsx', unit: '页', alignable: true,
  units: run => (run.pages ?? []).map(p => ({ number: p.number, title: p.title, artifactId: p.artifactId })),
};
const viewers: Partial<Record<OutputKind, Viewer>> = { pptx, xlsx };

export function viewerFor(state: State): Viewer | undefined {
  return viewers[state.settings.outputKind || 'pptx'];
}
