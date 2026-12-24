# 开源与本地组件复用

| 来源 | 本项目实际使用 | 版本/依据 |
|---|---|---|
| [Promptfoo](https://github.com/promptfoo/promptfoo) | 真实执行 CLI、Claude Agent SDK provider、skill-used、agent-rubric、JSON 结果 | 0.125.1，源码核查 204cf8f2，MIT |
| [Claude Agent SDK](https://github.com/anthropics/claude-agent-sdk-typescript) | 经 Promptfoo 调用本机 Claude Code | 0.3.273，保留其独立许可与服务条款，不由 Promptfoo MIT 覆盖 |
| ProtoHub `frontend/ph-ui` | 直接引入 Button、Input、Textarea、Select 等及共享样式 | `frontend/ph-ui/`，去掉了测试文件 |
| ProtoHub `PptxViewer.tsx` | 适配 `@web-ppt/core` 的 parse/slideToSvgFile 和 SVG 清洗 | 见 `frontend/src/features/PptxPreview.tsx`，移除宿主鉴权/i18n，额外去掉 SVG style 节点 |
| `@web-ppt/core` | 实际 PPTX 浏览器解析与 SVG 展示 | 0.4.5，锁文件固定 |
| [Agent Eval Harness](https://github.com/fullsend-ai/agent-eval-harness) | 参考产物对比与逐案例反馈的组织方式，没有安装或复制执行器 | 核查 2bf6a11，Apache-2.0 |
| [skill-creator](https://github.com/anthropics/skills/tree/main/skills/skill-creator) | 参考人工反馈进入下一轮、基线与盲评方法，没有将整仓当运行依赖 | 该子目录 Apache-2.0 |

`frontend/ph-ui/` 为 Apache-2.0，许可证见该目录 `LICENSE`。

## 选择依据

Agent Eval Harness 的 `eval-optimize` 会直接编辑并重跑，没有后端强制的人工审批状态；它的执行脚本还依赖准备好的中间目录。当前没有同时装两套引擎。

Promptfoo 提供清晰的配置和结果接口，适合在自己的 UI 后面运行。PPT 展示、版本快照、用户反馈和审批由工作台完成。这些应用逻辑没有被冒充为 Promptfoo 内置功能。

## 文档入口

- [skill 版本对比示例](https://github.com/promptfoo/promptfoo/tree/204cf8f2/examples/claude-agent-sdk/skill-comparison)
- [Claude Agent SDK provider](https://github.com/promptfoo/promptfoo/blob/204cf8f2/site/docs/providers/claude-agent-sdk.md)
- [Agent rubric](https://github.com/promptfoo/promptfoo/blob/204cf8f2/site/docs/configuration/expected-outputs/model-graded/agent-rubric.md)

安装时有上游 peer dependency 版本告警。当前离线引擎检查、前端类型检查和构建通过；尚不能据此声称所有 Promptfoo provider 已兼容，尤其真实模型链路仍需单独启动验收。
