---
name: skill-eval
description: 操作团队 Skill 评测平台：把自己电脑上生成的 skill 版本和产物上传到平台，用自己的 Agent（Claude Code / Codex / 豆包）当裁判并回填评分，读取同事的页级评价。用户说“把这一版传到评测台”“上传这次产物”“让 Codex 当裁判评一下”“读评测台的反馈”“对比两个版本”时使用。
---

# Skill 评测（团队服务）

平台是版本、运行、评价的事实源，只收、存、看，不在服务器上调用模型。生成和裁判都在你自己的电脑上跑，跑完上传。先读状态，再行动。

平台目录：`~/.claude/skills/skill-eval`

下文的 `scripts/skill_eval.py` 都相对平台目录。服务地址写在平台目录的 `platform.json`，不用另配。

## 第一次使用

1. 打开平台网页，左下角账号 →「CLI Token」生成一个 Token（只显示一次）。
2. `python3 <平台目录>/scripts/skill_eval.py set-token <Token>`，返回里能看到自己的名字就通了。
3. 登录后可新建自己的项目，也能看到同事分享出来的项目。

## 常用流程

```sh
python3 <平台目录>/scripts/skill_eval.py state            # 能看到的项目、用例、版本、运行
python3 <平台目录>/scripts/skill_eval.py create-case --project <项目ID> --name <名称> --prompt <需求>
python3 <平台目录>/scripts/skill_eval.py upload-revision <skill目录> --project <项目ID> --name <版本名> [--parent <父版本ID>]
python3 <平台目录>/scripts/skill_eval.py upload-run <版本ID> <用例ID> <产物目录> --label <标签> --model <模型>
```

- **版本**：上传的是 skill 目录的冻结快照。同内容重传返回已有版本（`existing: true`），不会重复登记。改了 skill 就传新版本，不要把新产物挂到旧版本上。
- **产物**：先在自己电脑上用被测 skill 跑出结果，把交付物复制到一个新的精简目录再上传：PPTX 或 PDF、`screens/p01.png`…（逐页截图，评视觉靠它）、可选 `run-log.md`。不要直接上传整个工作目录。`--model` 写实际用的模型，`--note` 写环境差异。平台不执行包里的任何脚本，调用核验记为未知。
- **对比**：`compare <run-id> <run-id>` 给出网页链接，只比较同一用例。`diff <版本ID> <版本ID>` 看 skill 差异。

## 用自己的 Agent 当裁判

裁判规则由项目选定的裁判 skill 决定，平台已经把材料（裁判 skill 快照、产物、页图拼图、input.json）准备好，你的 Agent 只读评价、交 judgement。

1. `judge-start <run-id> --agent claude-code|codex|doubao|other --model <模型>`：发起评价并把材料包下载到临时目录。返回里有 `directory`、`next`（建议的 Agent 命令）和 `submit`。
2. 照 `next` 让 Agent 在材料目录里按 `JUDGE.md` 评价，最终答复存成 `answer.txt`：
   - Claude Code：在材料目录运行 `claude -p`，只开放 Read、Glob、Grep、WebSearch、WebFetch。
   - Codex：`codex exec -C <目录> --sandbox read-only -o <目录>/answer.txt`。
   - 豆包：用 doubao skill 新建会话，把材料包打成 zip 作附件发出，正文是 `JUDGE.md` 的内容，取回最终答复。
3. `judge-submit <评价ID> <目录>/answer.txt --model <模型>`：平台按裁判 skill 的约定算分、出报告。卷面不合约定会报错并保持等待交卷，修好答复再交，不要重新发起。

裁判要花你自己的模型额度，用户同意后再跑。只有发起人能交卷。材料包放在系统临时目录，不要挪到有个人 CLAUDE.md 的目录里跑，免得裁判读到个人规则。

## 边界

- 网页里同事可以逐页选优、写评价；改设置、选裁判、批准修改提案、删除记录只有管理员能做。
- 读评价：`state` 里的 `feedback` 是页级意见，`evaluations` 是裁判结果。人工意见和裁判结论分开看，看分不等于验收。
- Token 等同你的账号权限，不写进仓库、不发给别人；泄露了在网页删掉重建。
- 如实报告：上传失败、权限拒绝、没有截图、裁判没交卷都照实说，不把“已上传”说成“已验收”。
