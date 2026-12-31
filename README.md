# gitea-ext

面向 Gitea 的轻量无状态 DAG 依赖图可视化与 `ready` 任务队列服务（Go 单二进制 + `go:embed` React Flow 前端）。

## 功能

- **实时拉取 Gitea 原生数据**：无数据库，直接调用 Gitea REST API v1 读取 Issues、`/dependencies`、Projects 列。
- **自动状态分类**：`done`（已关闭）、`blocked`（`status:blocked` / `blocked` 标签或 `Blocked` / `阻塞` 列）、`doing`（`In Progress` / `进行中` / `doing` 列）、`ready`（所有前置依赖均已关闭且非阻塞/非进行中）、`todo`（仍有未完成前置依赖）。
- **环检测**：自动标记循环依赖节点并顶部告警。
- **AI 调度接口**：`GET /api/v1/ready?owner=<o>&repo=<r>&project=<id>` 直接返回当前可并行启动的任务列表。
- **同源无侵入嵌入 Gitea**：内置 `gitea-ext inject` 子命令自动写入 `footer.tmpl` 与 `gitea-ext-embed.js`，在 Gitea 看板/工单页挂载「依赖图」切换按钮，支持 `?view=dag` 刷新不 404，并支持从 DAG 节点拖线新建 Issue 后自动补绑依赖。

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
$env:BASE_PATH = "/_ext/dag"
$env:GITEA_BASE_URL = "https://git.example.com"
$env:GITEA_PUBLIC_URL = "https://git.example.com"
$env:GITEA_TOKEN = "<你的只读 Personal Access Token>"
.\gitea-ext.exe
```

浏览器打开：
- http://127.0.0.1:8080/_ext/dag/?owner=alice&repo=demo&project=1
- http://127.0.0.1:8080/_ext/dag/api/v1/ready?owner=alice&repo=demo&project=1

## 环境变量

| 变量 | 默认值 | 说明 |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | 监听地址 |
| `BASE_PATH` | `/_ext/dag` | 挂载路径前缀（服务同时兼容直接访问 `/` 与带前缀访问） |
| `GITEA_BASE_URL` | `http://gitea:3000` | 后端请求 Gitea API 的地址（集群内网地址） |
| `GITEA_PUBLIC_URL` | 同 `GITEA_BASE_URL` | 点击节点跳转 Gitea Issue 使用的公网地址 |
| `GITEA_TOKEN` | 空 | 可选静态 Token；为空时自动透传浏览器的 `Cookie`/`Authorization`（不缓存以防串权） |
| `GITEA_CLI_PATH` | 空 | 可选本机已登录 `gt` CLI 路径（仅限本地免 Token 只读预览） |
| `INJECT_CUSTOM_DIR` | 空 | 可选；设置后启动服务前自动执行一次 `inject` |
| `CACHE_TTL_SECONDS` | `30` | 仅在配置 `GITEA_TOKEN` 或 `GITEA_CLI_PATH` 时生效的内存缓存秒数 |
| `WEBHOOK_SECRET` | 空 | 可选 Gitea Webhook HMAC-SHA256 签名密钥 |
| `DEFAULT_OWNER` / `DEFAULT_REPO` / `DEFAULT_PROJECT` | 空 | API 省略查询参数时的默认值 |

## 嵌入 Gitea（生产部署参考）

1. 将 `deploy/k8s-gitea-ext.yaml` 中的域名、命名空间和镜像按需替换后部署到集群（`HTTPRoute` 将 `git.example.com/_ext/dag` 转发到 `gitea-ext:8080`）。
2. 在 Gitea StatefulSet 中添加 `initContainer`（见 `deploy/k8s-gitea-ext.yaml` 底部示例），通过 `gitea-ext inject --custom-dir /var/lib/gitea/custom` 自动幂等写入 `footer.tmpl` 与 `gitea-ext-embed.js`（也可手动挂载 `deploy/footer.tmpl` 与 `deploy/gitea-ext-embed.js`）。
3. 重启一次 Gitea Pod 使 `footer.tmpl` 生效；之后访问 `https://git.example.com/alice/demo/projects/1` 即可点击顶部「依赖图」无缝切换至 `?view=dag`。
4. 如需实时刷新缓存，可在 Gitea 仓库中添加 Webhook 指向 `https://git.example.com/_ext/dag/api/v1/webhook`（勾选 Issues 事件）。
