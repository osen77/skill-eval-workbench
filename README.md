# Skill 评测工作台

给 Agent skill 做版本评测的本地平台：登记 skill 版本，用同一用例跑出产物，逐页对比、写评价、让裁判 skill 打分，再把意见整理成修改提案，批准后生成候选版本。

支持的产物：PPTX、XLSX、图片、Markdown / HTML。后端 Go，前端 React，评测执行用 [Promptfoo](https://github.com/promptfoo/promptfoo) 和 Claude Agent SDK。

## 启动

需要 Node ≥ 22.22、pnpm 10、Go ≥ 1.25、Python 3。Python 测试和表格渲染另需 Pillow、openpyxl，XLSX 截图还需 LibreOffice。

```sh
make install
make build
make start
```

打开 http://127.0.0.1:4783 。首次启动是空平台，数据存在 `.data/`，不进 Git。

生成目录默认为 `~/skill-eval-work`，放在项目之外是为了不让生成会话加载你的个人 `CLAUDE.md`。换位置用 `make start WORK_ROOT=/path/to/dir`。

开发前端：另开终端运行 `make dev`，地址 http://127.0.0.1:4784 。检查：`make check`，不调用模型。

## 用法

1. 在网页新建项目和用例，在「版本」页登记 skill 目录，平台会存一份冻结快照。
2. 登记一个裁判 skill，在「设置」里选中。评价规则全部来自裁判 skill。
3. 在「设置」打开真实生成后发起运行，或者用 CLI 导入已有产物。
4. 在看片台勾选两次运行进入对比，逐页评价；「改进」页处理提案。

也可以让 Claude Code 操作：在「设置 → 平台 skill」下载 zip，解压到 `~/.claude/skills/`。命令见 `python3 scripts/skill_eval.py --help`。

## 执行环境

- **本机 Claude Code**：复用当前用户的 Claude 登录。
- **本机 API 网关**：走 `http://127.0.0.1:8317`，密钥放 `.data/cpa.json`（`{"apiKey":"..."}`，权限 0600）。模型别名映射写在 `internal/workbench/execution.go`，按你的网关修改。
- **豆包**：依赖作者自用的 `doubao`、`ph-task` 两个 skill，仓库不包含，没有它们时这条链路不可用。

本机生成的预检查目前面向 PPT 场景，要求已装 bun、lark-cli 和 `images-gen` skill。用不到时可以在别处跑完，再用 `import-local` 导入。PPTX 补图需要本机 Chrome 开启 9222 调试端口，以及 `~/.openclaw/node_modules/playwright-core`。

## 团队服务

`-profile team` 启动团队形态：服务器不调用模型，成员在自己电脑上生成和裁判，再用 CLI 上传。`make bundle-team` 打部署包。登录配置写在 `.data/auth.env`：

| 字段 | 用途 |
|---|---|
| `PUBLIC_URL` | 对外 HTTPS 地址，团队形态必填 |
| `OWNER_OPEN_ID` | 管理员的用户 ID |
| `SSO_PUBKEY` / `SSO_AUD` / `SSO_ORIGIN` / `SSO_PREFIXES` | 前置 SSO broker 的验签配置，头格式见 `internal/workbench/dlsso.go` |

取舍见 [ADR 0001](docs/adr/0001-team-service.md)，整体结构见 [docs/architecture.md](docs/architecture.md)。

## 安全

- 这不是沙箱。本机生成会用完整 Bash 和 `bypassPermissions` 执行被测 skill，**只登记你信任的 skill**。真实生成默认关闭。
- 服务默认只监听 127.0.0.1，本机访问者一律是管理员，不要直接暴露到公网。
- `.data/` 里有任务日志、附件和凭据，不要分享。

第三方来源与许可证见 [docs/upstream.md](docs/upstream.md)。
