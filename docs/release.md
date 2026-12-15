# Sub2API 维护与发布手册

以下流程按任务分别使用。命令默认从本仓库根目录运行。同步、推送、发版和部署分别按授权执行。

## 个人版本取号

先核对 `git remote -v` 中 `origin` 的读取与推送目标均为 `RainGoal/sub2api`。
`Wei-Shaw/sub2api` 的 `upstream/main` 只提供代码同步基线。上游版本、本地标签列表和 `backend/cmd/server/VERSION` 都不能作为个人版本来源。

以下 PowerShell 片段只读取个人远端。`--refs` 排除附注标签的解引用行。按数字排序，排除预发布、其他版本系列及大小写不符的标签。

```powershell
$refs = git ls-remote --tags --refs origin
if ($LASTEXITCODE -ne 0) { throw '无法读取个人远端标签' }
$patches = foreach ($ref in $refs) {
    if ($ref -cmatch '^[0-9a-f]+\trefs/tags/v0\.1\.([0-9]+)$') {
        [long]$Matches[1]
    }
}
if ($null -eq $patches) { throw '未找到个人版本标签，请先核对 origin' }
$latest = $patches | Sort-Object -Descending | Select-Object -First 1
$currentTag = "v0.1.$latest"
$nextTag = "v0.1.$($latest + 1)"
$currentTag
$nextTag
```

## 发布个人版本

1. 确认 `feat/my-sub` 的待发布提交和工作区状态，记录 `git rev-parse refs/heads/feat/my-sub` 得到的提交哈希为 `$commit`。完成对应提交的发布验证。
2. 临近发版重新取号。用 `git show-ref --verify --quiet "refs/tags/$nextTag"` 检查本地，用 `git ls-remote --exit-code --tags --refs origin "refs/tags/$nextTag"` 检查远端。仅本地返回 1 且远端返回 2 才表示两边都不存在。冲突或查询出错时停止，不移动已有标签。
3. 单独推送分支 `git push --no-follow-tags origin refs/heads/feat/my-sub:refs/heads/feat/my-sub`。确认 `git ls-remote --heads origin refs/heads/feat/my-sub` 的哈希与 `$commit` 相同。
4. 执行 `git tag -a "$nextTag" "$commit" -m "Release $nextTag"`。核对 `git rev-parse "refs/tags/$nextTag^{}"` 为同一提交，再执行 `git push --no-follow-tags origin "refs/tags/$nextTag"`。
5. 用 `git ls-remote --tags origin "refs/tags/$nextTag" "refs/tags/$nextTag^{}"` 查询。核对远端 `^{}` 行的 peeled commit 等于 `$commit`。这一步不能带 `--refs`。
6. 每一步成功后才继续。禁止批量推送标签、覆盖、移动或强推已有标签。记录分支、标签、提交及验证结果。无需改写 AGENTS.md。

## 同步上游

确认工作区干净。`git pull` 通常只拉取跟踪分支。使用未占用的日期分支，将下方 `YYYYMMDD` 替换为实际日期。

```powershell
git switch feat/my-sub
git fetch upstream --prune --no-tags
git switch -c sync/upstream-main-YYYYMMDD
git merge --no-commit --no-ff upstream/main
```

没有新提交时无需创建合并提交。冲突优先保留上游安全修复，再恢复个人定制。核对暂存与未暂存差异，运行相关后端、前端验证和 `git diff --cached --check`。验证通过后按授权执行合并和推送。

```powershell
git commit -m "merge: upstream main"
git switch feat/my-sub
git merge --ff-only sync/upstream-main-YYYYMMDD
git push --no-follow-tags origin feat/my-sub
```

不强制 rebase 或重写共享分支。同步不创建个人标签。

## 完整验证

### 后端

在 `backend/` 执行。仅对实际改动的 Go 文件运行 `gofmt -w`。无标签测试和全包 `unit` 各自执行，不能互相替代。

```powershell
go test ./...
go test -tags=unit ./...
golangci-lint run --timeout=30m ./...
```

后端发布前在 `backend/` 运行 `make test-integration` 或 `go test -tags=integration ./...`。使用 Docker 隔离的 PostgreSQL 和 Redis。缺少本地依赖时记录原因，核实同一提交的完整 CI 及集成测试实际执行结果。未执行、跳过或失败均不能算通过。

### 管理端与内嵌资源

从仓库根目录运行管理端全量检查。按 CI 选择 pnpm 9。构建脚本会再次调用 `pnpm`，确保子进程也能找到它。

```powershell
pnpm --dir frontend run typecheck
pnpm --dir frontend run test:run
```

内嵌资源按以下顺序验证。构建失败时先处理失败，避免用旧资源验证。

1. 在根目录运行 `pnpm --dir frontend run build`，输出到 `backend/internal/web/dist/`。
2. 在 `backend/` 运行 `go test -tags embed ./internal/web`。不提交生成产物。

## 生产部署

- 仅在明确授权后执行。核对目标环境、版本、回滚镜像，备份线上 `docker-compose.yml`，运行 `docker compose config`。不以仓库配置覆盖线上配置。
- 只构建并上传目标应用镜像，使用提交号或明确版本作为镜像标签。切换镜像后执行 `docker compose up -d --force-recreate sub2api`。
- 核对 `docker compose ps`、应用日志和健康接口。按变更检查 OAuth、支付回调、Nginx 路由、管理端入口和内嵌静态资源。
- 禁止 `docker compose down -v`，禁止删除或重建数据卷。遇到异常先保留现场，按授权范围处理回滚。
