# 实现边界

## 技术栈

React 19、TypeScript 5.9、Vite 8、React Router 7、TanStack Query 5、Tailwind 4、`@protohub/ui`；后端 Go / net/http / Gorilla mux。

没有复制 ProtoHub 的 Task、Herdr 或评论协议，也不连接它的生产数据库。单用户元数据通过锁和临时文件原子替换写入 `.data/state.json`；二进制、日志、引擎结果单独存放。

## 评测引擎

Promptfoo 固定为 0.125.1，Claude Agent SDK 固定为 0.3.273，pnpm 锁文件记录依赖。应用通过参数数组调用：

```text
promptfoo eval -c <运行目录>/promptfoo.json -o <运行目录>/results.json --no-cache --no-share -j 1
```

每次进程设置自己的 `PROMPTFOO_CONFIG_DIR`，关闭遥测和更新检查。不运行 Promptfoo 的分享服务。

`execution.go` 将 `local_cpa` 解析为独立的执行配置，复用同一个 Agent SDK provider。CPA Key 从服务数据目录 `cpa.json` 读取，仅保存在执行配置内存并注入子进程；provider 配置只设置 `apiKeyRequired: true`。子进程移除继承的 Anthropic 认证、模型和云平台路由覆盖，固定 `http://127.0.0.1:8317`，保留 HOME/PATH 与生图、飞书依赖。三个已配置的 5.5 原名映射为同档位 5.6 CPA 别名，未知模型拒绝执行。

每阶段启动冻结执行方式和请求模型；批准流程后续生成与裁判复用批准时的 Settings，避免阶段交接时读取新的路由。Run/Evaluation 保存 executor 和实际模型；Proposal 的 model 保留审批输入，与 executor 一起校验审批有效性，实际请求别名见该阶段引擎配置。旧记录不补造认证来源；费用依旧为估值，不是赠送额度扣款证据。CPA 配置不经前端或平台状态返回。

- 生成：原生 Claude Agent SDK provider，固定 model / working_dir / setting_sources / skill，用 `skill-used` 断言记录是否实际调用。
- 评价：`engine/artifact-provider.mjs` 读取既有产物清单作为输出，原生 `agent-rubric` 读取真实 PPTX 与页图。provider 不生成、不打假分。
- 起草/修改：同一引擎调用只读 Claude provider，要求结构化输出。修改阶段返回文档补丁，由 Go 校验后应用，而非让模型直接写源目录。
- 返回：解析 `results.results[]`；保留原始 JSON，费用缺失为未知。执行失败与裁判不通过不是同一状态。

生成、评价、分析、修改任务可以并行，上限按环境分开：本机（Claude Code / CPA）同时最多 10 个任务（`-max-jobs`），豆包同时最多 10 个在途运行（`-max-doubao`，按已准备、未完成、未失败的 Run 计数，超限时 prepare 直接拒绝）。同一个任务不能重复启动；每个任务有独立的运行目录和 Promptfoo 配置目录；每个任务发起时拷下当时的设置（环境、模型、预算、裁判），之后不再读全局设置，所以运行中可以改设置；跑用例的环境和模型可以按次指定（`POST /api/runs` 的 `executor`、`model`），不改全局设置。豆包运行只能经 prepare-doubao 发起，不经 `/api/runs`。单个任务 45 分钟上限，可取消本机进程组。服务重启不自动补跑。中断不保证回滚外部系统已发生的写入。

## 本机运行依赖

`local_dependencies.go` 在生成前检查当前用户的 lark-cli 登录、bun、images-gen 与 OpenAI 凭据存在性，只返回脱敏状态。运行目录保留被测 skill 冻结副本，images-gen 链接到现有用户目录；配置仍使用 project 来源及明确的两个 skill 白名单，不加载全部用户设置。经用户授权，本机生成配置允许完整 Bash，使用用户明确授权的 bypassPermissions；裁判权限保持只读。依赖路径、版本及文件 hash 写入 `local-dependencies.json`，不复制或记录凭据。预检查无法证明图片服务可用，需真实调用确认。

`GET /api/agent/local/preflight` 提供只读预检查；`POST /api/cases` 校验并登记案例，相同名称与提示词重复请求复用案例。生成沿用 `/api/runs`，不伪造反馈来创建用例。服务继承启动环境，不是隔离容器；依赖版本记录用于解释环境差异，不代表依赖被冻结。

## 审批

提案记录父版本 hash、修改意图、允许的文档、案例、裁判版本与模型。批准时重新核对，变化后必须重建提案。新评价必须选择裁判 skill，只使用该 skill 的规则；旧 criteria 字段仅保留历史记录兼容，不再用于新评价或修改提示词。

批准前只读。批准后仅接受 `SKILL.md` 或 `references/` 内已存在的 Markdown，检查每个文件原内容 hash、路径和大小，再创建候选。拒绝越界、重复路径、空补丁和无变化候选。

候选生成后跑原案例，再评价新产物。修改、生成和评价分别计费；任何一步失败在对应记录显示，不用后一步结果掩盖前一步失败。采用只改变本工作台基准指针。

## PPT 与历史结果

页面标题/正文从 PPTX XML 提取，图片优先使用原运行的飞书截图。对比只按原始页码显示，不请求或使用内容配对。同步开启时共享页码，并在等宽聚合列间同步像素滚动位置；关闭后页码和滚动独立。旧配对数据和接口仅保留兼容，新界面不读取，不迁移历史反馈。

PPTX 浏览器预览沿用 ProtoHub 的 `@web-ppt/core`。截图证明在线视觉，PPTX XML 提供原生元素证据；二者不能证明 PowerPoint 实际编辑和保存无误。全文回读没有 lint 报告时显示未知。

首例历史产物引用源文件，不重写源目录、不把原版本标签改成 minimal。导入身份没有完整运行快照，UI 禁止直接重跑。

## 接入 ProtoHub

前端入口 `SkillEvalApp({ apiBase, basename })` 当前提供独立 Router/QueryClient 外壳。集成时把内部 Workspace 放进 PH 现有 Router/QueryClient，保留功能页，避免嵌套 BrowserRouter。共享 UI 已直接使用 PH 源码。

Go `Service.Handler()` 是独立路由边界。挂载到 PH 时由宿主提供用户身份、鉴权、路径隔离与存储适配；不能直接去掉 loopback/同源限制后公开。Run 与 PH TaskRun 的状态不同，需要明确映射，不直接共用 tasks.json。

豆包通过 `internal/workbench/agent.go` 和 `scripts/skill_eval.py` 接入现有 doubao / ph-task。API 只准备、记录与导入；真正的文件上传和派发由 Claude Code 在授权后运行 CLI。`adaptation.json` 记录源 hash、运行副本 hash、改名后的 skill 名称、目标目录。`bridge-receipt.json` 和 CLI receipt 保存幂等 key、桥接 task ID 及 PH Task/Run 关联。远程 running 状态不会因本机服务重启被误判中断。

协议 v2 由 `scripts/doubao_protocol.py` 编排安装、生成、收集三个独立阶段；status 的 phase 将 key/taskId 约束限定在同阶段，Task 仍绑定整个 Run。Run.phases 保存阶段摘要，原响应在 CLI 回执。安装结果校验 frontmatter 名称对应目录及 ZIP hash，不混淆目录 hash；纯生成正文不含交接要求，收集只续发生成结果的真实 conversation_id。CLI 本机文件锁阻止重复监听/提交，结果未知不重投。收集故障不回退生成结果。

导入可核对 collection-manifest.json 中 path/sha256，要求覆盖所有 PPTX/页图；不一致拒绝入库，缺清单只标未知，匹配仅标 recorded。阶段时长从提交到观测终态计算，含排队与观察延迟；Run.durationMs 仅由生成阶段完成更新，不累计安装或收集。旧 prepared/扁平CLI回执需要重新准备，不补造历史阶段数据。

导入检查真实文件及加载证据，状态为 `completed_unverified`，不会把名字/hash匹配当成工具确实调用的证明。调用轨迹仍需核验。

`scripts/result_pipeline.py` 编排本地接收与渲染，回执位于 `.data/receive/`。按产出 Run 的 Revision/object/hash 精确匹配接收 run.json，complete=true 才使用。已入库运行直接复用，不重复 import。`/api/agent/runs/{id}/screenshots` 是独立补充接口：验证源 PPTX hash、完整唯一页码、PNG 可解码、尺寸及大小，再追加缺失页图与 render-manifest；相同清单幂等，不同清单默认拒绝。修复本机渲染时须提供当前清单指纹作并发校验，并保持源 artifact/hash 不变；新图写独立目录、旧文件留档，仅替换本机派生页图指针。原 collection-manifest 不变，生成耗时、身份、反馈及调用待核验状态保留。

`/render` 仅用于本机自动化，使用既有 SVG 清洗逻辑和 @web-ppt/core；脚本阻断外部网络请求，只管理自己创建的浏览器页。本机渲染页图标明来源，不代表在线原图，也不证明 PowerPoint 保真。调用证据只接受原 task/op/SID 与 CID 累计轨迹中原 turn 的明确绑定；子 agent/spill 需原 turn 引用，不凭时间推测，不补造内部思考。

证据补充使用 `/api/agent/runs/{id}/evidence`，对应 `attach-evidence <run> <目录> --reviewed`。只接人工取证 `2.0-corrected` schema；Agent 先审阅 turn 边界，服务再核对文件 hash、原 job/API operation 的 task/CID/SID、唯一工具 ID 与返回、目标 SKILL.md 读取和导出脚本执行。按清单 hash 独立归档，重复提交幂等。只更新证据检查项，不改生成时长、原产物和人工反馈；调用验收只要求原轨迹确认正确名称的 skill 被调用，满足后状态为 `completed`；历史 skill hash 缺失保留说明，不阻塞完成，也不宣称文件逐字一致。不是未来 trace API 的兼容入口。

## Agent 与版本 diff 接口

`RegisterAgentRoutes` 注册 `/api/agent/doubao/prepare`、`/runs/{id}`、`/runs/{id}/status`、`/runs/{id}/import`、`/inbox`、`/feedback/{id}/ack`，沿用已有同源与路径边界。inbox 返回待处理反馈、待确认提案及未完成豆包运行，ack 需要显式 confirmed。

`GET /api/revisions/diff?left=<id>&right=<id>` 比较源快照，不混入豆包改名适配。文本每侧上限 1 MiB，超限只展示 hash/大小；前端使用 jsdiff 的 diffLines，计算有超时上限。图片读取使用 `os.Root` 限制目录，不提供任意本机文件下载。

页面层级：`/` 全部运行表 → 产物预览弹窗 → `/compare?case=&left=&right=` 对比页。`/runs` 管理快照与版本 diff。

## 身份与入口

`auth.go` 按请求的 Host 判断身份：
- 本机 Host（127.0.0.1、localhost，含 ProtoHub 本机服务反代，它会把 Host 改写成 127.0.0.1）一律按管理员处理。
- `PUBLIC_URL` 对应的 Host：经 SSO 入口来的请求按 `X-SSO-Identity` 身份头认人（`dlsso.go`），也认 CLI Token；都没有时 `PUBLIC_AUTH=none` 按匿名访客，否则接口返回 401、页面提示从登录入口进。
- 其他 Host 返回 403。

公网会话里，open_id 等于 `OWNER_OPEN_ID` 的是管理员，其余是访客。访客只放行 GET（`/api/agent/*`、任务日志、skill 打包除外），以及 `POST /api/feedback`、`/api/upload`。前端用 `.owner-only` 隐藏这些按钮，真正的拦截在服务端。

写请求原有的 `X-Skill-Eval` 头和 Origin 校验对两个入口同样生效。

## 项目

一个被测 skill 对应一个项目（`project.go`）。用例和版本带 `projectId`；运行、评价、提案、反馈经由用例间接归属到项目。产物类型、裁判、基准版本存在项目上；模型、预算、执行环境、生成开关属于全局运行环境，仍在 `Settings` 里。

- 需要按用例区分的操作都先调用 `effectiveSettings(st, caseID)`，用全局设置加上所属项目的裁判和产物类型。审批时冻结设置的逻辑不变。
- 运行、提案、豆包准备、本机导入都会校验版本和用例属于同一项目。
- 裁判 skill 是全局池，不属于任何项目。
- 裁判跟随源目录（`judge.go`）：发起评价且未冻结设置时，比较项目裁判的 `source` 目录 hash，变化就登记新快照（`parentId` 指向旧快照，同内容复用已有快照），并把引用旧快照的项目切过去。审批冻结的设置不跟随。
- 评价详情（`evaldetail.go`）：`GET /api/evaluations/{id}/detail` 返回报告目录的 judgement.json、从 work-root 下裁判会话 jsonl 整理的工具调用（只列工具和对象，按 tool_use id 去重）、用时和 token。前端 `JudgePanel` 在对比页和运行详情弹窗共用。
- 裁判模型：`Settings.judgeModel` 只作用于评价（`judgeSettings`），留空沿用 `model`；Evaluation 记录实际裁判模型。提案的 model 仍是分析与修改用的主模型。
- 裁判平台约定（`judge.go`）：评价目录和提案的 `iterations/<id>/analysis|apply` 都在 work-root 下；快照含 `scripts/platform_prepare.sh` 时，模型启动前执行它整理材料；含 `scripts/build_canvas.py` 时，模型在评分 JSON 的 reason 里交 judgement 全文，平台落盘到 `judge-reports/<评价 ID>/`、按脚本算总分（score = 总分 / 4，pass = 总分 ≥ 3），reason 换成摘要，`report` 记 ProtoHub 路径。不按约定交卷记为失败并保留原文。input.json 带用例名称与 prompt。
- 建用例、登记版本、保存设置时，接口带 `projectId`（设置走 `?project=`）。平台只有一个项目时可以省略，兼容旧 CLI。
- 首次启动时把旧数据整体迁入默认项目「PPT Skill」，迁移前把 `state.json` 备份为 `state.json.bak-before-projects-*`。
- 前端仍然拉全量 `/api/state`，由 `scopeState` 按当前项目过滤后交给各页面。当前项目的判断顺序：URL 里的 `case` 所属项目，其次是上次打开的项目（localStorage）。


## 团队服务

`-profile team` 关掉所有在服务器上调用模型的接口（`/api/runs`、`/api/evaluations`、提案分析/批准、豆包准备、本机预检查），统一返回 409。新增的接口对两种形态都开放：

- `GET|POST /api/tokens`、`DELETE /api/tokens/{id}`：个人 CLI Token，请求时用 `Authorization: Bearer`。
- `POST /api/team/revisions`（multipart：file=zip、name、projectId、parentId）：登记冻结快照，同一项目内 hash 相同就复用已有版本。
- `POST /api/team/runs`（multipart：file=zip、meta=JSON）：走 `importLocal` 入库，记上传人和 zip hash。
- `POST /api/team/evaluations` → `GET …/{id}/pack` → `POST …/{id}/submit`：外部裁判。服务端准备材料并算分，模型由提交人在本机调用；评价记录 `executor=external`、`agent`、`createdBy`。

`member` 能读的范围由 `visibleState` 按创建人和分享状态裁剪，按 ID 读取的接口由 `memberCanRead` 核对，按请求体写入的接口在 handler 里核对项目。版本、用例、运行、评价都带 `createdBy` / `creatorId`。决定与取舍见 [adr/0001-team-service.md](adr/0001-team-service.md)。
