# gitea-ext

面向 Gitea 的轻量活动网络图（DAG）可视化与 `ready` 任务队列服务（Go 单二进制 + `go:embed` React Flow 前端）。

## 仓库工作台

打开 `/_ext/dispatch/overview?owner={owner}&repo={repo}` 查看总控面板。根路径默认显示总控面板，活动网络图使用 `/dag`。

- **总控面板** 汇总任务状态、待拍板裁决、里程碑进度和最近五次派发。点击「定位」可在图上高亮任务。
- **活动网络图** 右键 Issue 并选择「查看关联裁决与派发」，可在节点抽屉查看依赖和关联记录，跳转时自动按 Issue 筛选。
- **裁决中心**（`/rulings`）支持新建、拍板和追加更正，原文只读。用 `&ruling=1` 选择记录 ID，或用 `&issue=8` 筛选。
- **派发档案**（`/dispatches`）支持按 Issue、Agent 和状态查询，查看任务书、补充输出并更新状态。
- **仓库设置**（`/settings`）展示配置来源。站点管理员可管理总开关、活动网络图、裁决中心、派发档案和标签守护，也可立即修复标签。

### 裁决与派发 API

以下路径相对于扩展挂载目录。列表查询必填 `owner=alice&repo=demo`，返回对象的 `items` 字段为记录数组。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET / POST | `/api/v1/rulings` | 列表（可选 issue、category、status）或新建裁决 |
| GET | `/api/v1/rulings/{id}` | 裁决详情及更正时间线 |
| POST | `/api/v1/rulings/{id}/decide` | 提交 decision_md，可选 category |
| POST | `/api/v1/rulings/{id}/amendments` | 追加 body_md，可选 author |
| GET / POST | `/api/v1/dispatches` | 列表（可选 issue、agent、status）或新建派发 |
| GET / PATCH | `/api/v1/dispatches/{id}` | 查看详情或更新状态、输出、耗时及结束时间 |

## 功能

- **实时拉取 Gitea 原生数据**：直接调用 Gitea REST API v1 读取 Issues、`/dependencies`、Projects 列。
- **自动状态分类**：已关闭的任务为 `done`。开放任务先看独占标签，再看旧标签和看板列。其余任务有未关闭的前置依赖时为 `todo`，否则为 `ready`。
- **环检测**：自动标记循环依赖节点并顶部告警。
- **AI 调度接口**：`GET /api/v1/ready?owner=<o>&repo=<r>&project=<id>` 直接返回当前可并行启动的任务列表。
- **同源无侵入嵌入 Gitea**：内置 `gitea-ext inject` 子命令自动写入 `footer.tmpl`（附带内容哈希 `?v=<hash>` 防缓存）与 `gitea-ext-embed.js`，在 Gitea 仓库顶栏挂载「调度台」（默认进入总控面板）、在看板工具栏挂载「本看板网络图」按钮，支持 `?view=dispatch` 刷新不 404，并支持从 DAG 节点拖线新建 Issue 后自动补绑依赖。

## 全局仓库管理

仓库管理接口默认仅允许 Gitea 站点管理员访问。请将扩展与 Gitea 部署在同一来源，并让反向代理转发调用者的 Cookie 和 Authorization。提供 Authorization 时优先使用它，验证失败不会回退到 Cookie。服务端 GITEA_TOKEN 不参与调用者鉴权。

查看活动网络图、就绪列表和仓库状态需要仓库可见，公开仓库允许匿名读取。添加依赖还需登录。权限检查结果缓存 15 秒，撤权后可能有相应延迟。健康探针 `/healthz` 公开，公网部署请设置 `WEBHOOK_SECRET` 启用 Webhook 签名校验。

仓库开关只读取 SQLite 的 `repo_configs` 表。未配置的仓库默认关闭。Gitea 站点管理员可以通过以下任一入口开启调度台。

- 在 `alice/demo` 的「设置 → 仓库 → 调度台设置」中勾选「启用调度台」。如果四个子开关都关闭，系统会自动勾选全部子项。按需调整后点击「保存调度台设置」，顶部入口会立即更新。
- 访问 `https://git.example.com/_ext/dispatch/admin`，搜索仓库并开启总开关及所需功能，也可手动输入 `alice` 和 `demo` 添加空仓库。

标签修复失败时，配置仍然保存，可在权限恢复后点击「立即修复标签」。

管理接口合并可访问仓库和全部已保存配置。管理写请求还会校验来源。部署时可在反向代理进一步限制管理页和 `/api/v1/admin/repos` 及其子路径（包括带挂载前缀的路径），仅允许可信管理员访问。使用静态令牌时尤其要限制服务访问范围。

## 目录结构

- `migration/sqlite/` 存放 SQLite 迁移脚本。打开数据库时，goose 自动执行待应用的迁移，并在 `sys_db_version` 表中记录版本。
- `pkg/` 提供配置、SQLite 连接、Gitea 客户端、注入工具和 HTTP 路由。
- `module/repo/` 的 `domain/` 处理仓库状态与标签规则，`infras/` 实现 GORM 存储，`interfaces/` 处理 HTTP 请求，`server/` 负责定时巡检。
- `module/dag/` 的 `domain/` 构建依赖图，`interfaces/` 处理图、就绪队列、依赖和 Webhook 请求，`infras/` 复用 `pkg/gitea/` 访问上游。各模块通过 `di.go` 手动装配。
- `web/src/features/` 分离管理页和活动网络图。

## 标签守护与中文展示

若需自动维护标签，请配置能读取仓库并管理标签的 `GITEA_TOKEN`，并开启仓库总开关和标签守护。

调度台和已启用仓库的 Gitea 页面将 `status/doing`、`status:doing` 显示为「状态 / 进行中」，将 `status/blocked`、`status:blocked` 显示为「状态 / 阻塞」。Gitea 标签名和 API 值保持英文。

服务自动创建或修复两个独占标签，包括名称、颜色、描述、独占和归档状态。给工单选择 `status/doing`（进行中，`#0969da`）或 `status/blocked`（阻塞，`#cf222e`）。若两者同时存在，阻塞优先。没有独占状态标签时，先识别 `status:blocked`、`blocked` 或 Blocked / 阻塞列，再识别 `status:doing`、`doing` 或 In Progress / 进行中 / doing 列。全仓库视图使用主看板列。

配置静态 Token 后，访问仓库状态接口会触发标签检查，成功后同一仓库冷却 60 秒。点击「立即修复标签」可以跳过冷却。

## 本地开发与构建

### 1. 构建前端（必须先生成 `web/dist` 供 `go:embed` 嵌入）

```powershell
cd web
pnpm install
pnpm build
```

### 2. 运行测试与编译单二进制

```powershell
cd ..
go test ./...
go vet ./...
go build -o gitea-ext.exe ./cmd/server
```

### 3. 本地直连 Gitea 预览示例仓库

```powershell
$env:LISTEN_ADDR = ":8080"
$env:BASE_PATH = "/_ext/dispatch"
$env:GITEA_BASE_URL = "https://git.example.com"
$env:GITEA_PUBLIC_URL = "https://git.example.com"
$env:GITEA_TOKEN = "<有标签管理权限的 Personal Access Token>"
.\gitea-ext.exe
```

浏览器打开：
- https://git.example.com/_ext/dispatch/dag?owner=alice&repo=demo&project=1
- https://git.example.com/_ext/dispatch/api/v1/ready?owner=alice&repo=demo&project=1

## 环境变量

| 变量 | 默认值 | 说明 |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | 监听地址 |
| `BASE_PATH` | `/_ext/dispatch` | 挂载路径前缀（服务同时兼容直接访问 `/` 与带前缀访问） |
| `GITEA_BASE_URL` | `容器内服务地址` | 后端请求 Gitea API 的地址（集群内网地址） |
| `GITEA_PUBLIC_URL` | 同 `GITEA_BASE_URL` | 点击节点跳转 Gitea Issue 使用的公网地址 |
| `DISABLE_AUTH` | `false` | 仅 `1`、`true`、`yes`（忽略大小写）跳过登录和权限检查，仅限隔离开发环境 |
| `GITEA_TOKEN` | 空 | 可选静态 Token；为空时自动透传浏览器的 `Cookie`/`Authorization`（不缓存以防串权） |
| `GITEA_CLI_PATH` | 空 | 可选本机已登录 `gt` CLI 路径（仅限本地免 Token 只读预览） |
| `INJECT_CUSTOM_DIR` | 空 | 可选；设置后启动服务前自动执行一次 `inject` |
| `SQLITE_PATH` | `./data/gitea-ext.db` | 仓库配置文件，自动建目录和表。容器部署请挂载持久化目录 |
| `RECONCILE_INTERVAL_SECONDS` | `300` | 非负整数。配置静态 Token 时启动即巡检，首次失败每隔 5 秒重试，最多重试 3 次，之后按此秒数重复。设为 0 关闭后台巡检，保留按需检查 |
| `CACHE_TTL_SECONDS` | `30` | 仅在配置 `GITEA_TOKEN` 或 `GITEA_CLI_PATH` 时生效的内存缓存秒数 |
| `WEBHOOK_SECRET` | 空 | 可选 Gitea Webhook HMAC-SHA256 签名密钥 |
| `DEFAULT_OWNER` / `DEFAULT_REPO` / `DEFAULT_PROJECT` | 空 | API 省略查询参数时的默认值 |

## 嵌入 Gitea（生产部署参考）

1. 将 `deploy/k8s-gitea-ext.yaml` 中的域名、命名空间和镜像按需替换后部署到集群（`HTTPRoute` 将 `git.example.com/_ext/dispatch` 转发到 `gitea-ext:8080`）。
2. 在 Gitea StatefulSet 中添加 `initContainer`（见 `deploy/k8s-gitea-ext.yaml` 底部示例），通过 `gitea-ext inject --custom-dir <custom-dir>` 自动幂等写入 `footer.tmpl` 与 `gitea-ext-embed.js`（也可手动挂载 `deploy/footer.tmpl` 与 `deploy/gitea-ext-embed.js`）。
3. 重启一次 Gitea Pod 使 `footer.tmpl` 生效。开启调度台和活动网络图后，访问 `https://git.example.com/alice/demo/projects/1`，点击「本看板网络图」即可切换至 `?view=dispatch`。
4. 如需实时刷新缓存，可在 Gitea 仓库中添加 Webhook 指向 `https://git.example.com/_ext/dispatch/api/v1/webhook`（勾选 Issues 事件）。

## 计划与远程 MCP

站点管理员或携带 `Authorization: Bearer <RUNNER_TOKEN>` 的调用方可使用以下接口。Runner 模式下服务端需配置有相应权限的 `GITEA_TOKEN`。

- `POST /_ext/dispatch/api/v1/repos/{owner}/{repo}/plan/apply` 接受 `milestones` 和 `tasks` 数组。先设置 `dry_run: true` 查看差异，确认后设为 `false` 应用。
- `POST /_ext/dispatch/mcp` 提供 `get_project_graph`、`list_rulings`、`list_agents`、`preview_plan` 和 `apply_plan`。计划工具在相同请求体中增加 `owner` 和 `repo`，由工具名决定是否写入。

```json
{
  "dry_run": true,
  "milestones": [{"title":"REQ-001","description":"交付目标"}],
  "tasks": [
    {"key":"T1","title":"[T1] 接口设计","milestone":"REQ-001","tier":"simple"},
    {"key":"T2","title":"[T2] 实现接口","body_md":"包含测试","labels":["mod:core"],"depends_on":["T1"]}
  ]
}
```

保留标题中的 `[key]` 前缀可在改名后匹配原 Issue。依赖也可写成 `#123`。未指定难度时使用 `medium`。应用会保留其他自定义标签和已有依赖，并执行一次仓库状态标签同步。多次 Gitea 写入没有事务保证，中断后可再次预览并重试。
