---
name: gitea-ext-planner
description: Use when planning projects, breaking down requirements into milestones/tasks/DAG dependencies, inspecting project progress or rulings, or applying task plans to a Gitea repository managed by gitea-ext via its MCP tools (`get_project_graph`, `list_rulings`, `list_agents`, `preview_plan`, `apply_plan`).
---

# gitea-ext 项目规划与任务编排指南

本技能用于指导外部 AI Agent 通过 `gitea-ext` MCP 服务，与用户协作完成需求拆解、依赖编排、难度分级与幂等落地。

## 1. 连接方式（零密钥）

`gitea-ext` 提供本地 stdio MCP 桥接，自动复用用户本机的 `gt auth token`（无需在配置中存放明文密钥）：

```json
{
  "mcpServers": {
    "gitea-ext": {
      "command": "gitea-ext",
      "args": ["mcp", "--host", "https://your-gitea.example.com"]
    }
  }
}
```

- 如果返回 `401`，提示用户在本机运行 `gt auth login` 刷新登录态即可，不要尝试索要密码或绕过鉴权。
- 所有写操作均以当前登录用户身份执行，受 Gitea 仓库权限保护。

## 2. 可用 MCP 工具一览

| 工具名 | 必填参数 | 用途 |
|---|---|---|
| `get_project_graph` | `owner`, `repo` | 读取仓库当前 DAG 任务图、里程碑、各状态工单数与依赖边 |
| `list_rulings` | `owner`, `repo`（可选 `status`：`pending` / `resolved`） | 查看该仓库已有裁决与待拍板事项 |
| `list_agents` | 无 | 查看已配置的智能体（角色、承接难度、绑定的 Gitea 账号）及在线 Harness |
| `preview_plan` | `owner`, `repo`, `tasks`（可选 `milestones`） | 校验环路与参数，预览将新增/更新的里程碑、工单与依赖边（**不写入**） |
| `apply_plan` | `owner`, `repo`, `tasks`（可选 `milestones`） | 幂等落地里程碑、工单、难度标签与依赖关系，并自动触发 `status/*` 状态对账 |

## 3. 标准工作流（严格遵守）

### 第一步：先读后写，摸清上下文
在提出或修改任何任务计划之前，**先并行读取现状**：
1. 调用 `get_project_graph(owner, repo)`：了解已存在的里程碑、工单编号（`#N`）、已完成/进行中/阻塞任务以及现有依赖关系。
2. 调用 `list_rulings(owner, repo)`：确认历史裁决与架构约束，**新规划不得推翻已解决的裁决**；若存在阻塞相关需求的 `pending` 裁决，先向用户指出。
3. （按需）调用 `list_agents()`：了解团队当前配置的执行者/审查者/裁决者及各难度档位覆盖情况，以便合理分配 `tier`。

### 第二步：拆解任务与编写高质量任务书
与用户对齐需求后，将工作拆解为清晰、可独立验证、可独立提 PR 的任务节点（`tasks`）：

- **`key`（必填）**：稳定、唯一的任务标识（如 `T1`、`T2` 或 `AUTH-1`）。重复提交同一 `key` 时 `apply_plan` 会幂等更新对应工单，不会重复建单。
- **`title`（必填）**：简洁明确的任务标题（建议动词开头，说明要交付什么）。
- **`milestone`（选填）**：对应里程碑标题（如 `REQ-001 注册与登录`）；若里程碑尚不存在，一并在 `milestones` 数组中声明。
- **`tier`（选填，默认 `medium`）**：按复杂度与风险合理分级，用于自动路由到不同能力的执行智能体：
  - `simple`：单文件或局部改动、文案/样式调整、常规单测补全、明确的小修复。
  - `medium`：常规功能开发、跨模块接口联调、带单测/集成测的标准需求。
  - `hard`：核心架构设计、并发/事务/安全敏感逻辑、复杂跨系统改造。
- **`depends_on`（选填）**：前置依赖列表，支持两种写法：
  - 同次计划中的任务 `key`（如 `["T1", "T2"]`）；
  - 仓库里已存在的 Gitea 工单号（如 `["#4", "#9"]`）。
  - 严禁形成循环依赖（`preview_plan` 会自动检测环路并报错）。
- **`body_md`（强烈建议填写）**：执行智能体会直接阅读 `body_md` 作为任务书，请写清：
  1. **目标与范围**：要做什么、不做什么；
  2. **关键约束**：涉及的文件/接口/协议/已有裁决；
  3. **验收标准（Checklist）**：可自动化验证的测试要求与边界条件。
- **`labels`（选填）**：可附带普通业务标签，但**严禁手动传入任何 `status/*` 标签**（如 `status/ready`、`status/todo`、`status/doing`、`status/done`、`status/blocked`）——所有状态标签均由 `gitea-ext` 根据工单开闭、依赖关系和裁决状态自动计算和维护。

### 第三步：先预览、后确认、再落地（铁律）
1. **必须先调用 `preview_plan`**，将预览结果（新增里程碑、新增任务、更新任务、新增依赖边）整理成清晰摘要展示给用户。
2. **等待用户明确确认后，再调用 `apply_plan`**。
3. 落地成功后，向用户汇报 `key_to_issue` 映射（任务 key → 真实工单号 `#N`）以及哪些无前置依赖的任务已自动进入 `status/ready`（若仓库未暂停派发，调度器会自动将 `status/ready` 任务入队执行）。

## 4. `preview_plan` / `apply_plan` 请求示例

```json
{
  "owner": "org-name",
  "repo": "project-name",
  "milestones": [
    {
      "title": "REQ-003 订单结算",
      "description": "实现跨服商店下单与幂等扣款"
    }
  ],
  "tasks": [
    {
      "key": "T20",
      "title": "定义订单表结构与迁移脚本",
      "milestone": "REQ-003 订单结算",
      "tier": "simple",
      "depends_on": ["#4"],
      "body_md": "## 目标\n新增 orders 表及索引。\n\n## 验收标准\n- 迁移脚本可重复执行通过\n- 补充表结构单测"
    },
    {
      "key": "T21",
      "title": "实现幂等下单与余额扣减事务",
      "milestone": "REQ-003 订单结算",
      "tier": "hard",
      "depends_on": ["T20"],
      "body_md": "## 目标\n在同一事务内完成余额检查、扣款与订单落库。\n\n## 验收标准\n- 并发重复请求仅扣款一次\n- 余额不足时回滚并返回明确错误码"
    }
  ]
}
```

## 5. 禁止事项
- **不要**绕过 `apply_plan` 直接用 `gt issue create` / `curl` 零散建单和手贴 `status/*` 标签，这会导致缺少 `key` 幂等锚点或破坏依赖状态机。
- **不要**未经 `preview_plan` 和用户确认就直接调用 `apply_plan` 批量写入。
- **不要**在 `body_md` 或任务中写入任何明文密钥、Token 或个人隐私路径。
