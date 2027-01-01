# Agent Runner 与三环调度架构设计

本文档沉淀基于 Gitea 与 `gitea-ext` 调度台的多 Agent 协作闭环设计，供后续按阶段迭代落地参考。

---

## 1. 总体定位与分层原则

核心原则是 **「控制面与执行面彻底分离」**：

| 层次 | 所在位置 | 职责 | 明确边界（不碰什么） |
|---|---|---|---|
| **控制面（Gitea + `gitea-ext`）** | 服务端 / K8s | 工单、DAG 依赖图、五态独占标签双向同步、智能体配置、裁决中心、派发档案 | 不保存、不接触任何大模型 API Key 或 OAuth 登录态 |
| **调度层（主代理 / 自动调度器）** | 聊天主代理或轻量服务 | 查询 `ready` 任务与空闲并发容量、入队/派发、验收推进 | 不直接编写大段业务代码 |
| **执行面（Agent Runner）** | 开发机 / 容器 / K8s Job | 领单占槽、准备隔离工作区、通过统一 Adapter 调用 CLI、执行确定性收尾（commit/push/PR/写裁决） | 外层持有对应角色的 Gitea Token；子代理沙箱不接触 Gitea Token |
| **Agent 实例（CLI）** | 独立 worktree / 容器 | 在受限工作区内完成编码、测试、审查或只读裁决 | 不直接操作其他任务目录，不靠 prompt 保证 PR 与状态流转 |

---

## 2. 三环核心闭环

整套流程由 **大调度 Loop**、**执行小 Loop** 与 **裁决小 Loop** 咬合而成：

### 2.1 大调度 Loop（规划 → 状态机 → 派发 → 闭环）

```mermaid
flowchart TD
    Human["1. 人类 + 规划 Agent（聊需求、拆任务）"] -->|"创建 Milestone / Issue / 依赖连线"| Gitea["2. Gitea + 调度台（唯一真值）"]
    Gitea -->|"自动推导无未完成前置任务为 可执行"| Scheduler["3. 调度器"]

    Scheduler -->|"查询 /api/v1/ready 与空闲并发容量"| Dispatch["占槽 + 指派 agent-xxx + 挂 进行中 + 记派发档案"]
    Dispatch -->|"开独立 worktree / 容器"| Worker["4. 执行小 Loop（Agent Runner）"]

    Worker -->|"验收通过并合并 PR"| Done["Gitea 自动关单 -> Webhook 翻 已完成 & 解锁下游"]
    Done --> Scheduler

    Worker -->|"遇阻 / 疑问 / 连续失败"| Arbiter["5. 裁决小 Loop（只读裁决者）"]
    Arbiter -->|"自行裁决"| Scheduler
    Arbiter -->|"需人类拍板（工单挂 阻塞）"| WaitHuman["调度台红点 -> 人类提交拍板 -> 自动解锁 可执行"]
    WaitHuman --> Scheduler
```

**Gitea 五态独占标签双向同步（已实现）**：
- 标签组：`status/done`、`status/doing`、`status/ready`、`status/blocked`、`status/todo`（均为 Gitea `exclusive: true` 独占标签）。
- **工单/依赖 → 标签**：关闭工单自动翻 `status/done` 并解锁下游 `status/todo -> status/ready`；重开自动翻回 `ready/todo`；新增依赖自动回退下游为 `todo`。
- **标签 → 工单**：仅在 `label_updated` / `labeled` Webhook 触发时生效——对打开工单挂 `status/done` 自动关闭，对已关闭工单改挂非完成状态标签自动重新打开；二次对账幂等零写入，防止死循环。

### 2.2 执行小 Loop（确定性收尾 + 幂等状态机）

**核心规则**：Agent CLI 只负责改代码与跑通本地测试；`commit`、`push`、创建/复用 PR、关联工单、更新派发状态全部由外层 Runner 以确定性代码执行。

每个任务使用固定分支名 `agent/<agent_name>/issue-<N>`，按阶段推进：

```mermaid
flowchart LR
    A["1. coding（Agent 改代码 + 本地测试）"] -->|"测试失败 / 无改动"| F1["failed（不推代码，写失败评论）"]
    A -->|"测试通过"| B["2. pushing（外层 commit & push 分支）"]
    B -->|"网络失败可重试"| C["3. pr_creating（先查后建 PR，正文带 Closes #N）"]
    C -->|"失败可续跑（不重跑 Agent）"| D["4. pr_open（记录 pr_number，释放并发容量）"]
    D -->|"CI 失败 / Review 打回"| A
    D -->|"PR 合并"| E["Gitea 自动关单 -> Webhook 翻 已完成 & 解锁下游"]
```

关键兜底设计：
- **提交信息与 PR 正文分工**：Agent 在结束输出中按约定提供 `COMMIT_MESSAGE: <type>: <摘要>` 与改动摘要；外层 Runner 校验合法后采用（缺失或超长/格式异常时自动回退到工单标题模板），并由外层确定性拼装 PR 正文的 `Closes #N` 与最终 Squash Merge 提交标题，既保留 Agent 总结能力又确保 100% 触发自动关单。
- **幂等建 PR**：创建前先按分支名查询是否已有打开的 PR，已存在则直接复用其 `pr_number`。
- **提 PR 不等于完成**：PR 提交后立即释放 Agent 并发容量，但工单不提前标 `done`；只有 PR 真正合并后，由 Gitea 原生 `Closes #N` 自动关单并触发 Webhook 解锁下游，防止半成品提前放行下游任务。
- **返工复用分支**：CI 失败或 Review 打回时，在同一分支追加 commit 推送，原 PR 自动更新，不产生孤儿 PR。
- **租约防卡死**：运行中的 `dispatch_run` 定期发送心跳，超时未续租自动标 `failed` 并释放并发容量。

### 2.3 裁决小 Loop（只读隔离 + 拍板自动解锁 + 熔断）

```mermaid
flowchart TD
    Trigger["触发：验收有疑问 / Agent 声明遇阻 / 连续失败"] --> Claim["领只读裁决者并发容量（并发 1）"]
    Claim --> Run["只读沙箱运行（输入工单 + diff/日志 + 历史裁决）"]
    Run --> Write["外层写入裁决中心生成不可篡改 R# + 工单贴摘要评论"]
    Write --> Judge{"能否自行裁决？"}

    Judge -->|"能（且未超同单上限）"| Self["标 自行裁决 -> 释放并发容量 -> 带 R# 上下文重新入队"]
    Judge -->|"不能 / 触及需确认事项 / 同单超 2 次裁决"| NeedUser["标 待我拍板（红点 +1）+ 工单自动挂 阻塞"]

    NeedUser -->|"人类在裁决中心提交拍板"| Decide["裁决标 已采纳 -> 撤掉 阻塞 -> 自动重算翻回 可执行"]
    Decide --> Requeue["大 Loop 带 R# 拍板结论重新派发"]
```

硬护栏：
- 裁决者严格只读，不可修改代码或推送分支；裁决原文 `body_md` 只读不可回改，补充说明仅追加 `ruling_amendments`。
- **熔断防踢皮球**：同一工单连续触发裁决超过阈值（如 2 次）仍未闭环，强制升级为 `待我拍板` 并挂 `阻塞`。

### 2.4 PR 质检、自动返工与全自动合并闭环

面向长耗时大型项目，系统采用 **「默认全自动推进，仅异常卡死时才升级人工」** 的原则，不按任务难度拦截人工确认，而是通过 **CI + 异构审查者 + 自动返工 + 单提交可回滚** 保障无人值守持续推进：

```mermaid
flowchart TD
    PR["PR 已创建（pr_open）"] --> CI{"Gitea Actions CI 是否通过？"}
    CI -->|"失败"| ReworkCheck{"返工轮数 < 仓库上限（默认 3）？"}
    CI -->|"通过"| Review["派发异构 reviewer（只读，避开原 executor）"]

    Review --> ReviewRes{"审查结论"}
    ReviewRes -->|"REQUEST_CHANGES"| ReworkCheck
    ReviewRes -->|"APPROVE"| AutoMerge{"仓库启用自动合并？"}

    AutoMerge -->|"是（默认）"| MergeQueue["串行合并队列：Squash Merge（1 任务 = 1 Commit）"]
    AutoMerge -->|"否"| WaitMerge["保留待人工合并"]

    MergeQueue -->|"合并成功"| Closed["Closes #N 自动关单 -> Webhook 翻 已完成 & 解锁下游"]
    MergeQueue -->|"合并冲突（409 / mergeable=false）"| RebaseCheck{"返工轮数 < 上限？"}

    ReworkCheck -->|"是"| Rework["同 PR 分支自动返工（注入 CI 日志 / Review 意见）"] --> PR
    ReworkCheck -->|"否"| Arbiter["升级裁决者（arbiter）"]

    RebaseCheck -->|"是"| Rebase["同 PR 分支自动 rebase origin/main 解冲突"] --> PR
    RebaseCheck -->|"否"| Arbiter

    Arbiter -->|"升档改判难度（tier/*）或精确点名智能体"| ReDispatch["清零返工计数 -> 重新派发"]
    Arbiter -->|"无法裁决"| HumanBlock["标 阻塞 + 写裁决中心（待我拍板）"]
```

关键机制：
- **异构审查（`reviewer`）**：CI 绿后，控制面自动选择拥有 `reviewer` 角色且尽量避开原 `executor` 的空闲智能体；Runner 以只读模式拉取 PR diff 与关联 Issue 验收要点，产出结构化结论并直接写入 Gitea PR Review（`APPROVE` / `REQUEST_CHANGES`）。
- **仓库级策略（`repo_settings`）**：支持按仓库配置 `auto_merge`（默认开启）、`max_rework_rounds`（默认 `3` 轮）、`merge_style`（默认 `squash`）。
- **串行合并 + 自动解冲突**：同一仓库一次只 Squash Merge 一个 PR；若遇合并冲突，Runner 自动在原 PR 分支 `git fetch origin main && git rebase origin/main`（无冲突直接 `--force-with-lease` 推送重跑 CI；有冲突交由智能体解决并跑测试后推送）。
- **裁决者动态调档 / 点名重派**：返工超限转交 `arbiter` 后，裁决结论可携带结构化动作——**改判任务难度（`tier/simple -> tier/medium -> tier/hard`）** 触发按难度路由换高配池，或**精确指定执行智能体（`preferred_agent`）** 接手重做；只有裁决者仍无法拍板时才挂 `status/blocked` 等待人类处理。
- **事后可回滚底气**：强制 `1 Issue = 1 Squash Commit` 进主干，并在派发档案中记录执行者、CI 状态、审查者、返工轮数与合并 Commit SHA，事后发现偏差可精准 `git revert` 单个提交。

---

## 3. 身份、角色与能力模型

### 3.1 Gitea 独立账号（按 Agent 角色，不按模型版本）
- 为固定常驻 Agent 建立独立 Gitea 账号（如 `agent-codex`、`agent-kimi`、`agent-claude`、`agent-agy`、`arbiter-copilot`），不随模型版本升级而重建账号。
- 收益：原生「指派人（Assignee）」可直接映射并发容量占用；评论、PR、Commit 审计时间线天然清晰；裁决者账号在平台层只授予只读代码 + 评论权限。
- 各个 Agent 对应的 Gitea PAT 由外层调度器 / Runner 代管，不暴露给子代理沙箱。

### 3.2 声明式角色与能力表（`role` + Capabilities）

不在接口中写死 `read_only` 布尔值，而是使用可扩展的 `role` 映射到声明式能力，方便后续新增角色：

| 角色 (`role`) | 工作区写权限 | 运行测试/命令 | 外层确定性收尾动作 |
|---|---|---|---|
| `executor` | 可写 | 允许 | commit + push + 幂等提 PR |
| `arbiter` | 只读 | 禁止 / 仅只读检查 | 写入裁决中心 `R#` + 工单评论 + 按需挂阻塞 |
| `reviewer` | 只读 | 可选 | 提交 PR Review 意见（approve / request changes） |
| `planner` | 只读 | 禁止 | 批量创建 Milestone / Issue / 依赖连线 |

---

## 4. 三层模型：运行器（Runner）→ Harness → 智能体（Agent）

系统彻底拆分 **物理机器（Runner）**、**底层工具壳（Harness）** 与 **数字员工身份（Agent / Gitea 账号）**，三者状态持久化在 `gitea-ext` 的 SQLite 中：

- **运行器（Runner，`agent_runners`）**：
  - 每个 `gitea-ext-runner` 守护进程启动时向控制面注册自身 `runner_id` 与本机已安装的 **Harness 清单**（`name`、`adapter`、`max_concurrency`、自动探测的 `available_models` 与 `available_efforts`），并定期心跳保活。
  - **部署拓扑完全自由、支持混部**：本机 Runner 与 K8s 容器 Runner 可同时在线，各自只声明自己装了哪些 Harness，不关心业务角色、难度或 Gitea 账号。
- **Harness（运行壳，如 `codex` / `claude` / `opencode` / `agy`）**：
  - 由在线 Runner 聚合出当前可用的 Harness 列表、总并发容量与各 Harness 专属的可选模型/强度列表（不同 Harness 可选模型互相隔离）。
- **智能体（Agent，`agents` 表，对应 Gitea 账号）**：
  - 每个智能体对应一个 Gitea 账号身份（`gitea_username`），在网页端配置：选用的 `harness`、从该 Harness 可选列表中级联选择的 `model` 与 `effort`、承担的 `roles`（执行者/审查者/裁决者/规划者）、承接的 `tiers`（简单/中等/困难）、`max_concurrency`、`priority` 与 `enabled`。
  - 同一个在线 Harness（例如 `opencode`）可同时派生多个不同 Gitea 账号的智能体（例如便宜模型的简单执行者 + 旗舰模型的困难审查者）。
- **原子领单占槽**：Runner 仅上报本机当前仍有空闲并发的 Harness 列表；控制面在 SQLite 事务内匹配已启用且有空闲并发、角色/难度/Harness 均吻合的智能体（按 `priority DESC, name ASC`），原子占槽后下发对应的 `harness`、`model`、`effort` 给 Runner 执行。

---

## 5. 统一 `AgentRunner` 防腐层与适配器接口

`gitea-ext-runner` 作为极薄的常驻守护进程，在内部拆出两层防腐边界：**CLI 适配器（Adapter）** 与 **执行器后端（Executor）**，使上层三套 Loop 与具体 Agent CLI、底层运行形态完全解耦：

- **CLI 适配器（Adapter）**：屏蔽不同 CLI（`codex` / `claude` / `kimi` / `copilot` / `agy` 等）的命令参数、输出解析与限流报错格式。
- **执行器后端（Executor）**：屏蔽底层启动方式——可先用 `LocalProcessExecutor`（本机 `worktree` 直接拉起 CLI），后续平滑切换为 `DockerExecutor`（按任务启动、跑完即杀 + 共享依赖缓存卷）或 `K8sJobExecutor`，守护进程、领单协议与 PR/裁决收尾逻辑零改动。

### 5.1 统一入参（`TaskRequest`）
- `work_dir`：已隔离好的工作目录（独立 `git worktree` 或容器挂载路径）
- `role`：本次任务角色（`executor` / `arbiter` / `reviewer` / `planner` 等）
- `prompt`：外层拼装的完整任务上下文（工单正文、依赖状态、关联裁决 `R#`、验收标准）
- `model` / `effort`（可选）：目标模型与思考强度
- `timeout`：单次执行超时时间

**模型与思考强度三层覆盖优先级**：
1. 智能体配置（`agents.model` / `agents.effort`）
2. 角色或任务档位策略（可选）
3. 单次派发显式指定（最高优先级）

实际执行的 `agent_name`、`role`、`model`、`effort` 最终全部回写到 `dispatch_runs` 派发档案。

### 5.2 统一出参（`TaskResult`）
- `outcome`：`succeeded` | `blocked` | `quota_exceeded` | `failed`
- `summary`：结构化执行摘要（用于写工单评论与 PR 正文）
- `ruling`（裁决角色返回）：`can_rule`、裁决正文与备选方案
- `duration_ms` / `tokens` / `log_path`：耗时、消耗统计与原始日志路径

---

## 6. 并发隔离与凭据方案

### 6.1 并发工作区隔离
- **本地/宿主机模式**：每个并发任务现拉独立 `git worktree` + 独立构建目录（避免构建缓存争锁）+ CLI 工作区沙箱；合并后自动清理 worktree。
- **强隔离模式**：每个任务运行在独立容器 / Docker Sandboxes (`sbx`) / K8s 一次性 Job Pod 中，按模块标签优先并行派发不同模块的任务以降低合并冲突。

### 6.2 模型凭据隔离
- **订阅 OAuth 类 CLI**：利用单 Agent 并发为 1 的特性，在宿主机按 Agent 维护独立认证目录，任务容器仅挂载自身目录（无 refresh token 并发冲突，换号仅切换目录/软链）。
- **API Key 类 CLI（两档）**：
  - **基础档**：每个任务容器仅注入自身所需的 1 个 API Key 环境变量，不挂宿主机敏感目录与其他凭据。
  - **进阶档（代理网关 + 虚拟 Key）**：真实 API Key 仅存放在外部轻量代理网关（如 LiteLLM 或自定义反向代理）；任务容器只拿到指向内网代理的 `BASE_URL` + 单任务短效带预算虚拟 Key（任务结束即作废），配合网络策略限制仅可访问内网代理，同时自动产出每次派发的 Token/费用统计。

---

## 7. 分阶段落地路线

- **Phase 1（已完成）**：Gitea + `gitea-ext` 调度台、活动网络图、五态独占标签双向自动同步、裁决中心、派发档案。
- **Phase 2（控制面补齐）**：`agents` 智能体表与管理接口、原子占槽/领单/心跳 API、总控面板并发容量状态卡片、裁决中心「提交拍板」自动撤掉工单阻塞并触发重算。
- **Phase 3（执行面 MVP）**：轻量 `AgentRunner`（先支持本机 `git worktree` + 统一 Adapter + 幂等 push/PR 收尾小 Loop + 额度耗尽自动暂停并发容量）。
- **Phase 4（按需增强）**：容器 / K8s 一次性 Job 执行后端、API 代理网关与短效虚拟 Key、单任务费用统计与自动调度开关。
