---
name: skill-eval
description: 操作本机 Skill 评测工作台：登记与比较 skill 版本、让豆包测试指定版本并回填产物、读取用户页级评价、整理修改提案并根据批准状态继续迭代。用户说“评测这个 skill”“交给豆包测这一版”“读取评测台反馈”“比较 skill diff”“把结果放到评测台”时使用。用户只在网页负责看结果、提意见和批准，Claude Code 负责操作流程。
---

# Skill 评测

平台是版本、运行、反馈与审批的事实源。先读取状态，再行动。用现有 CLI，不直接改 `.data/state.json`。

平台目录：`~/skill-eval`

下文的 `scripts/skill_eval.py` 都相对平台目录；从别的 cwd 执行时拼上平台目录的绝对路径。从平台「设置」下载的 skill 包会把上面这一行改成下载时服务所在的目录。

```sh
python3 <平台目录>/scripts/skill_eval.py state
python3 <平台目录>/scripts/skill_eval.py inbox
```

命令不可用先看 `--help`；服务未启动则在平台目录执行 `make start`，不改端口/公网配置。CLI 默认连 `http://127.0.0.1:4783`，服务换了端口时设环境变量 `SKILL_EVAL_URL`。需要给别人发链接时，用 `SKILL_EVAL_PUBLIC_URL` 设置对外地址（`compare` 会按它输出）。

## 版本、diff 与评审

1. 从 state 找真实 revision ID / case ID。平台按项目（`projects`）分开：一个被测 skill 一个项目，用例和版本带 `projectId`，裁判、产物类型、基准版本在项目上；同一次运行的版本和用例必须属于同一项目。有多个项目时 `register`、`create-case` 要带 `--project <项目 ID>`。没有快照时用 `register <目录> --name <版本名>` 登记；`--judge` 登记裁判。不把历史同名目录当作历史运行快照。
2. `diff <旧revision-id> <新revision-id>` 查看完整源目录差异。豆包副本改名属于运行适配，单独记录。
3. `compare <旧run-id> <新run-id>` 返回直达链接；只比较同一案例，报告真实模型/环境差异。
4. 用户在网页选优、提意见。收到“读取我的评价”后读 inbox，把具体页级意见用于修改意图；上传的问题先补输入/预期，经用户确认后再转用例。
5. 用 `proposal --file <JSON>` 提交 `{parentId,runId,caseId,intent,allowedFiles}`。批准只能由用户在平台操作；不能因为用户让你读反馈就代为批准。
6. 平台批准后产出候选；从 inbox 继续接收需要派发的豆包运行。反馈处理完且用户确认后，`ack-feedback <id> --confirm`，仅已读不算已处理。

## 交给豆包测试

先加载当前 `doubao` 和 `ph-task` skill，尤其遵循其权限、幂等和文件交换规则。

1. `prepare-doubao <revision-id> <case-id>` 只做本地准备，返回协议 v2 的运行、副本 ZIP/hash、纯生成 instructions、案例快照。旧 prepared 包不自动升级，重新准备，不改旧记录。豆包同时最多 10 个在途运行，超限会被拒绝；先把卡住的运行标记失败或等它完成，不要绕过。
2. 上传和运行前取得授权：明确 ProtoHub Task 范围、远端电脑环境、可能的模型/飞书费用。平台生成暂停时不自行打开。
3. **脚本安装**：`doubao-install <run-id> --ph-task <真实Task-ID> --confirm`。CLI 上传 ZIP，按真实 task.inputs 的文件名/hash/size 精确匹配 objectId，再调用 install-skill，不调用模型。同一版本打包结果字节一致：同一 Task 已有同 hash 输入时复用 objectId，不再上传；远端同名 skill 最近一次核验安装的 ZIP hash 一致时直接记 installed（回执 `reusedFrom`），不上传不安装，可直接 dispatch。怀疑远端目录被改过时加 `--reinstall`。Task 必须是未完成状态：远端不从已完成的 Task 下载 ZIP（表现为十几秒 no_answer），CLI 会先检查并拒绝；旧 Task 已完成就 `ph-task create --project doubao` 新建一个。
4. Bash 后台运行唯一 `doubao-watch <run-id> --phase install`。只有 installed 的名称、路径和 ZIP hash 匹配才继续；目标是 `~/DoubaoWork/skills/<改名后的frontmatter name>`，不是原版目录名。不同版本用不同安装名；安装不等于模型加载。
5. **独立生成**：`doubao-dispatch <run-id> --confirm`。CLI 新建会话，正文只指定 skill 和制作要求；案例附件由脚本传送，类型或数量不支持即阻塞，不漏发、不让模型搬运。不会塞 Task、安装、上传或交付要求。模型：用户明确指定且 models 返回 selectable=true 时传精确 `--model-id`；不传时 CLI 先读模型目录，把设置 `doubaoModel`（空值为 doubao-2.1-lite）解析成唯一可选项的 model_id 再新建，桥接回报 persisted_model_id 后记为目录里的模型名（回执 `modelCatalog`）。目录里找不到唯一可选项时不指定，沿用客户端默认，平台记为「（默认兜底）」；`--client-default` 强制沿用客户端默认。模型记错时 `set-run-meta <run> --model <名称>` 修正（豆包运行只能改模型名）。
6. Bash 后台运行唯一 `doubao-watch <run-id> --phase generate`。保留真实 generation task 与结果；needs_input/questions 原样交用户，不自动答题或收集。watch_interrupted 只是监听中断，可继续 watch 同 task；任务结果未知不能换 key 重投。旧 doubao-wait 是兼容入口，新流程用 watch。
7. **独立收集**：生成完成且真实 conversation_id 已记录后，`doubao-collect <run-id> --confirm`；Bash 后台 `doubao-watch <run-id> --phase collect`。沿用已授权 Task，原会话续发，只收集已有文件。不重新生成、不重新导出、不补截图；没有文件或上传失败则报告，不能补做。收集失败不能重跑生成。收集以 failed 结束、且消息确实没进会话时，`doubao-collect <run-id> --confirm --retry` 用带时间的新 key 重发，旧尝试留在回执 `attempts.collect`。回执 `notSent=true`（桥接只回 read、到启动期限才结束，即远端没在期限内把消息发进会话）可直接重试；其他 no_answer 可能已经发出，先在豆包会话里确认没有这条消息再加 `--not-delivered`。结果未知、仍在进行时不能重试。同一会话连续 notSent 多半是远端把该会话锁住或隔离了，先让远端排查再重试，否则会再等满 600 秒失败。
8. `collected` 后默认执行 `receive-result <run-id>`：从收集回执找产出 Run，与 ProtoHub submitted Run/Revision 交叉核对，复用完整的本机接收文件，校验 hash 后导入并补图。歧义时传真实 `--ph-run`；指定已有接收记录用 `--receiver-run`。需要新建专用接收 Run 时，在已有授权范围内加 `--confirm`。不自动分享或验收，接收 Run 的收尾按 ph-task 规则处理。
9. 当前自动接收支持唯一 PPTX 单文件交付及同批清单、页图（xlsx 项目支持唯一 .xlsx 单文件交付）。ph-task 只下载最新版；目标 Revision 已非最新且无精确本机缓存时停止。start 结果未知先核对原 operation，不能重复创建 Run。bundle/ZIP 需人工安全展开到新空目录，再用 `import-result <run-id> <目录> --ph-task <Task-ID> --ph-run <产出Run-ID>`。原 collection-manifest 的路径/hash 必须匹配，保持原清单不变。收集失败后手动取回的 PPTX 也用 `import-result` 挂回原豆包运行（收集失败的运行未完成，可以导入；没有清单时「产物收集完整性」记 unknown），再 `render-result` 补图，不要 import-local 成新运行。没有 PPTX、但收集回复里有唯一飞书幻灯片链接时，`receive-result` 自动用本机 lark-cli 逐页截图，以 `slides.json` + `screens/` 导入；链接不唯一或在别处拿到的，用 `--slides-url` 指定。截图是收集后的飞书现状，不是原始交付。
10. 已入库缺图用 `render-result <run-id>`（豆包运行和导入运行都支持），无需打开生成开关。PPT 项目复用本机 Chrome 9222 和已安装的 Playwright，以 @web-ppt/core 渲染；xlsx 项目使用 LibreOffice（`soffice --headless --convert-to pdf` → 逐页 PNG）渲染；只开关自己的页面。脚本核对源文件 hash、生成逐页 PNG 和独立 render-manifest，再调用补图接口。重复执行复用已完成记录，不覆盖原 PPTX/XLSX、原页图或人工评价。回执在 `.data/receive/`。本机渲染不是在线原始截图，也不保证 PowerPoint 保真。

调用证据单独处理：只采信原 generation task → operation/SID → CID 轨迹中可证明的原 turn。子 agent 和 tool-results 只包含被该 turn 明确引用的记录；时间接近、模型自述、事后读取 skill 或当前磁盘 hash 均不能替代原始证据。取证缺失保留 unknown，不收集或补造内部 thinking/reasoning。桥接导出契约以 doubao 当前文档与实际结果为准。人工取证包 `manifest_version=2.0-corrected` 可在审阅绑定、逐 ID 工具返回和缺失项后执行 `attach-evidence <run-id> <证据目录> --reviewed`。接口核对文件 hash、原 job/API operation 的 task/CID/SID 和实际 Read/导出调用，归档原文件并补充检查项。调用验收以原轨迹确认正确名称的 skill 被实际读取或执行为准，满足后标记 `completed`。历史 skill hash 缺失仅作说明，不阻塞完成；仍不宣称冻结文件逐字一致。豆包运行的会话轨迹由 `receive-result` 在入库后自动调用桥接 `trace`（schema 1.0.0）导出并自动核验挂上：绑定、原 turn 记录数、调用逐 ID 配对、原 turn 读取目标 SKILL.md 都满足才记「Skill 调用」pass；导出失败不影响入库，回执里有 `traceError`，用 `fetch-trace <run-id>` 以同一 key 重试，不换 key。
11. 回填成功给 compare 链接。安装、生成、收集耗时分开，含排队与观察延迟，不声称纯模型制作时间；客户端选模不等于后端路由已证实。完整原始返回和幂等 key 保存在 `.data/dispatch/`，不含认证 token。

## 本机生成

本机运行只冻结被测 skill，复用当前用户的 HOME、PATH、Claude 认证环境和 lark-cli 登录，不复制凭据。`local-preflight` 检查 lark-cli 授权、bun、images-gen 与 OpenAI 生图凭据存在性；凭据存在不代表生图服务已验证。生成运行链接本机 images-gen，仅开放被测 skill 与该依赖，记录版本/hash 到 `local-dependencies.json`；不加载全部用户 skills。用户已授权本机生成使用完整 Bash 和 bypassPermissions，裁判保持只读；此授权不扩展到全局设置、分享或凭据修改。

`create-case --name <名称> --prompt <需求>` 登记案例；获授权且真实生成已开启时，`run-local <revision-id> <case-id> --confirm` 发起一次运行。生图走现有 images-gen 的 OpenAI provider，不切换服务；授权失败报告，不重装或复制 Token。要换环境、模型、思考深度或预算时用 `--executor local|local_cpa`、`--model <模型>`、`--effort low|medium|high|xhigh|max`、`--budget <美元>`，只作用于这一次，不改全局设置；思考深度经 `CLAUDE_CODE_EFFORT_LEVEL` 传给 Claude Code，记在运行的 `effort` 和环境说明里。每个任务发起时已拷下设置，有任务在跑（含裁判）也可以改设置、开关生成，不影响在跑的任务；临时开启生成开关的，自己的任务终态后恢复原开关，失败也要恢复。豆包运行（`prepare-doubao` 起）不看生成开关和执行环境设置，不需要先改设置。改设置走 `PUT /api/settings?project=<项目ID>`（多项目后不带 project 会返回 400，请求头要带 `X-Skill-Eval: 1`），改完读 state 确认生效，不能只看命令退出码。不为取证重新生成，不自动跑裁判。生成成功但收集失败（如产物写进了 work/）时用 `recollect <run-id>` 从已有文件重新收集，平台也会自动退到 work/ 收集；不要因此重跑。

## 导入本机历史运行

已在本机跑完、平台外产生的运行（如 单独目录里的干净环境运行），用 `import-local <revision-id> <case-id> <目录> --label <标签> --model <模型> [--created-at --duration-ms --cost --note]` 导入。目录只放 PPTX/XLSX、`screens/pNN.jpg|png` 和 `run-log.md`，先复制到新的精简目录再导入，不直接指向含大量素材的运行目录。版本须是运行当时的 skill 内容：之后改过的，先还原出运行时的副本再 `register`，不挂到新快照名下。同一用例、版本、标签不能重复导入。导入不执行目录内脚本，调用核验标为未知。

改名：`rename-revision <revision-id> <新名称>` 只改版本或裁判的显示名，不动快照与 hash；`edit-case <case-id> --name/--prompt-file` 改用例名称或补回原始 prompt，`--attach <文件>`（可重复）补挂用例附件，传了就整体替换原附件，本机生成时放进 `inputs/`；`set-run-meta <run-id> --model/--label` 改导入运行；豆包运行只能改 `--model`。版本名保持简短，细节写进对应 skill 的 CHANGES。用例放错项目时用 `move-case <case-id> --project <项目 ID> --confirm`：运行和反馈跟着走，原项目的版本会在目标项目登记一条指向同一快照的记录（不复制、hash 不变），有提案的用例不能移。删除版本只在用户明确要求时用 `delete-revision <id> --confirm`；被运行、提案、子版本、基准或裁判引用的版本会被拒绝，删除会连同 `.data/revisions/` 下的快照一起删。快照里混进不该留的文件（如未授权参考图）用 `redact-revision <id> <相对路径>... --reason <原因> --confirm`，平台记录删除前后 hash 并更新版本 hash，不要直接在 `.data/revisions/` 里删。历史导入挂在无快照的占位版本上、后来补登记了快照时，先逐个核对 hash，再用 `set-run-meta <run> --revision <新版本>` 改挂；导入说明写错用 `--note` 覆盖，开始时间用 `--created-at`。补登记历史版本后用 `set-revision-time <id> <RFC3339>` 改成当时的定稿时间。运行用过、但当时的文件已改掉没保留的版本，用 `placeholder-revision --name --source` 登记无快照版本，只挂导入，不要把运行挂到后来的快照上；挂错的导入用 `delete-import <run> --confirm` 删了重导（有评价、裁判、提案引用会被拒绝；截图过期、裁判结果已作废时加 `--with-evaluations` 连同裁判结果一起删）。失败或已取消的生成运行也用 `delete-import <run> --confirm` 删，运行目录一起清掉；完成和在跑的不能删。导入时 `--created-at` 取原会话 jsonl 的第一条时间戳，不用文件 mtime（复制、导出会改掉它）；只有导出文件时用 PDF 的 CreationDate，并在说明里写明。只有 PDF 的交付（豆包线上导出）也能导入：目录放 PDF 和 `screens/pNN.png`，页面以逐页图为准。

## 凭据与执行边界

- `prepare` 不触发真实运行。`--confirm` 只能在用户授权之后使用，平台的暂停设置不得由 Agent 自动打开。
- execution-evidence 要包含实际加载路径、skillName、skillMdSha256 与调用轨迹。平台检查前面三项；调用轨迹仍需核实，不能把 hash 相同当成真正调用成功。
- 评价规则仅由已选裁判 skill 提供，未选择时先让用户指定或登记裁判。`evaluate <run-id> --confirm` 会花模型额度，只在授权后执行。看分不等于用户验收。裁判快照跟随源目录：改了裁判 skill（如 `ppt-judge`）后不用重新登记，下次评价前平台自动登记新快照并切换；报告在评价记录的 `report`（ProtoHub 路径）。裁判模型单独设置（settings 的 `judgeModel`，留空沿用 `model`），PUT 设置是局部更新：只传要改的字段（如 `{"generationEnabled":false}`），没传的保持原值；要清空某项就显式传空值。评价因收卷或出报告出错而失败、但模型已交卷时，修好后用 `refinish-eval <评价ID>` 从已有 results.json 重新收卷，不要重评花钱。评价的完整问题清单和裁判执行过程用 `GET /api/evaluations/<评价ID>/detail` 读，页面上在运行详情弹窗顶部的「裁判」和对比页「裁判与检查」里展开。改进页「裁判评价」页签集中列出评过的 PPT。起草提案（`/proposals/analyze`）会同时读人工反馈和各运行最近一次裁判评价的「先改」与高、中级问题，提案的 `basis` 记录采纳的依据。
- 本轮交付结束只报告真实结果与可打开链接；服务不可用、权限拒绝、未完成或无产物都如实保留。
