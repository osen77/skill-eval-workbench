export interface Revision { id: string; projectId?: string; name: string; skillName: string; hash: string; parentId?: string; source: string; createdAt: string }
export interface Case { id: string; projectId: string; name: string; prompt: string; createdAt: string }
export interface Artifact { id: string; name: string; path: string; kind: string; size: number }
export interface Page { imageSource?: string; number: number; title: string; text: string; artifactId?: string }
export interface Check { name: string; status: string; detail: string }
export interface RunPhase { status: string; taskId?: string; conversationId?: string; startedAt?: string; finishedAt?: string; durationMs?: number; error?: string; model?: string }
export interface RenderManifest { sourceArtifactId: string; sourceSha256: string; renderer: string; rendererVersion: string; renderedAt: string; pages: {number: number; path: string; sha256: string}[] }
export interface Run { executor?: string; render?: RenderManifest; phases?: Record<string, RunPhase>; id: string; caseId: string; revisionId: string; label: string; status: string; kind: string; environment: string; model: string; createdAt: string; finishedAt?: string; pages: Page[] | null; artifacts: Artifact[] | null; checks: Check[] | null; error?: string; cost?: number; durationMs?: number; proposalId?: string; createdBy?: string }
export interface Feedback { id: string; caseId: string; leftId: string; rightId: string; leftPage: number; rightPage: number; preference: string; text: string; expected: string; kind: string; status: string; author?: string; authorId?: string; attachments: Artifact[]; createdAt: string }
export interface Pair { left: number; right: number }
export interface Pairing { leftId: string; rightId: string; pairs: Pair[] }
export interface Settings { criteria: string; judgeId: string; model: string; judgeModel?: string; budget: number; generationEnabled: boolean; executor?: string; outputKind?: OutputKind; groupIds?: string[] }
export type OutputKind = 'pptx' | 'image' | 'markdown' | 'html' | 'xlsx';
export interface Evaluation { executor?: string; id: string; runId: string; status: string; criteria: string; judgeId: string; judgeHash: string; model: string; createdAt: string; reason: string; score?: number; pass?: boolean; error?: string; report?: string; agent?: string; createdBy?: string }
export interface Proposal { id: string; runId: string; parentId: string; parentHash: string; caseId: string; intent: string; allowedFiles: string[]; criteria: string; judgeId: string; model: string; status: string; createdAt: string; candidateId?: string; executor?: string; error?: string; changes: {path: string; beforeHash: string; before?: string; content: string}[]; basis?: {source: 'feedback' | 'judge'; ref: string; runId?: string; pages?: number[]; text: string}[] }
export interface Project { id: string; name: string; outputKind: OutputKind; judgeId: string; baselineId: string; createdAt: string; createdBy?: string; creatorId?: string; shared?: boolean; groupIds?: string[] }
export interface State { projects: Project[]; revisions: Revision[]; judges: Revision[]; cases: Case[]; runs: Run[]; feedback: Feedback[]; pairings: Pairing[]; evaluations: Evaluation[]; proposals: Proposal[]; settings: Settings; baselineId: string }
export const statusLabel: Record<string, string> = { prepared: '待准备 / 安装', installed: '已安装 · 待生成', generated: '生成完成 · 待收集', collected: '收集回复已到 · 待核验入库', submitted: '豆包已接收', needs_input: '等待你的回答', outcome_unknown: '派发状态待核对', completed_unverified: '产物已回填 · 证据未齐', imported: '历史导入', completed: '已完成', awaiting: '等待交卷', failed: '失败', running: '运行中', cancelled: '已取消', interrupted: '已中断', pending: '待确认', applying: '正在修改', applied: '已创建候选', rejected: '已撤回', analyzing: '正在分析', converted: '已加入用例', recorded: '已记录' };
for (const [phase, name] of Object.entries({install: '安装', generate: '生成', collect: '收集'})) {
  for (const [status, label] of Object.entries({submitted: '已提交', running: '中', needs_input: '等待你的回答', outcome_unknown: '状态待核对', failed: '失败', watch_interrupted: '监听中断'})) statusLabel[`${phase}_${status}`] = `${name}${label}`;
}

export interface Me { role: 'owner' | 'member' | 'guest'; openId?: string; name: string; avatar: string; profile?: 'personal' | 'team'; canToken?: boolean }
export interface ApiToken { id: string; label: string; createdAt: string; lastUsedAt?: string }
