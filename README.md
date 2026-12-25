# Skill Hive

轻量级个人技能包仓库：通过 `skills.manifest.json` 集中登记、分组与版本锁定常用外部技能及自建技能，避免将大量上游技能正文直接塞入 Git 仓库。

- **`skills.manifest.json`**：唯一真相源（SSOT），记录技能名、分组（`group`）、版本、上游仓库与锁定 commit
- **`external/`**（默认 `.gitignore` 忽略，按需缓存）：本地按需从上游拉取的外部技能目录
- **`custom/`**（Git 追踪）：自行编写或定制维护的技能包

## 目录结构

```text
skill-hive/
├── README.md
├── skills.manifest.json     # 技能清单（86 个外部技能元信息、分组与锁定 commit）
├── cmd/skill-hive/          # CLI 入口
├── pkg/hive/                # 技能登记、按需安装、清理、校验与软链核心包
├── external/                # 本地缓存目录（不入库，按需 install / clean）
└── custom/                  # 自建技能（Git 追踪）
```

## 快速开始

### 构建 CLI

```bash
go build -o bin/skill-hive ./cmd/skill-hive
```

### 常用命令

```bash
# 1. 查看清单中的全部技能或按分组筛选
./bin/skill-hive list
./bin/skill-hive list --group go

# 2. 仅登记上游技能元信息到 manifest（不在本地保留 external/ 文件）
./bin/skill-hive register https://github.com/owner/repo --group workflow

# 2.5 不注册、直接从任意 git 仓库下载技能（支持自建 GitLab/Gitea/SSH/本地仓库）
./bin/skill-hive fetch https://git.example.com/team/skills.git --out ./downloaded
./bin/skill-hive fetch git@git.example.com:team/skills.git --branch main --path skills/foo --skill foo

# 3. 按需拉取外部技能到本地 external/ 缓存
./bin/skill-hive install golang-concurrency
./bin/skill-hive install --group docs-meta
./bin/skill-hive install --all

# 4. 软链挂载到 Agent 技能目录（若本地缓存缺失会自动按需 install）
./bin/skill-hive link --agents golang-concurrency
./bin/skill-hive link --agents --group ui

# 5. 清理本地 external/ 缓存（不删除 manifest 记录）
./bin/skill-hive clean golang-concurrency
./bin/skill-hive clean --all

# 6. 校验清单与本地目录健康状态
./bin/skill-hive doctor
./bin/skill-hive doctor --verify-disk   # 同时校验已缓存到磁盘的 SKILL.md

# 7. 新建自建技能 & 同步提交
./bin/skill-hive new my-skill --desc "My custom skill" --group workflow
./bin/skill-hive sync --push
```

默认远端仓库：`git@github.com:eomecon/skill-hive.git`。

## 已登记技能清单（共 86 个外部技能）

所有外部技能均已锁定上游仓库、子路径与 commit SHA，本地不强制保存文件，需要时通过 `skill-hive install` 或 `skill-hive link` 按需获取。

### 1. `go`（30 个 · [samber/cc-skills-golang](https://github.com/samber/cc-skills-golang)）

覆盖 Go 工程全生命周期规范与排障：
`golang-benchmark`、`golang-cli`、`golang-code-style`、`golang-concurrency`、`golang-context`、`golang-continuous-integration`、`golang-data-structures`、`golang-database`、`golang-dependency-injection`、`golang-dependency-management`、`golang-design-patterns`、`golang-documentation`、`golang-error-handling`、`golang-gopls`、`golang-how-to`、`golang-lint`、`golang-modernize`、`golang-naming`、`golang-observability`、`golang-performance`、`golang-pkg-go-dev`、`golang-popular-libraries`、`golang-project-layout`、`golang-refactoring`、`golang-safety`、`golang-security`、`golang-stay-updated`、`golang-structs-interfaces`、`golang-testing`、`golang-troubleshooting`

### 2. `workflow`（26 个）

| 来源仓库 | 数量 | 技能列表 |
| --- | --- | --- |
| [mattpocock/skills](https://github.com/mattpocock/skills) | 22 | `ask-matt`、`code-review`、`codebase-design`、`diagnosing-bugs`、`domain-modeling`、`grill-me`、`grill-with-docs`、`grilling`、`handoff`、`implement`、`implement-spec`、`improve-codebase-architecture`、`pr`、`prototype`、`research`、`retro`、`tdd`、`to-spec`、`to-tickets`、`triage`、`wayfinder`、`writing-for-agents` |
| [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 4 | `afk`、`break`、`state-machine`、`upskill` |

### 3. `ui`（20 个）

| 来源仓库 | 数量 | 技能列表 |
| --- | --- | --- |
| [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 13 | `better-accessibility`、`better-colors`、`better-interface`、`better-layout`、`better-motion`、`better-typography`、`better-ui`、`better-writing`、`build-design`、`explain-interface`、`interface-review`、`variant`、`viewport-audit` |
| [vercel-labs/agent-skills](https://github.com/vercel-labs/agent-skills) | 3 | `vercel-composition-patterns`、`vercel-react-best-practices`、`web-design-guidelines` |
| [Leonxlnx/taste-skill](https://github.com/Leonxlnx/taste-skill) | 2 | `design-taste-frontend`、`taste-copywriting` |
| [pbakaus/impeccable](https://github.com/pbakaus/impeccable) | 1 | `impeccable` |
| [vercel-labs/agent-browser](https://github.com/vercel-labs/agent-browser) | 1 | `agent-browser` |

### 4. `docs-meta`（9 个）

| 来源仓库 | 数量 | 技能列表 |
| --- | --- | --- |
| [upstash/context7](https://github.com/upstash/context7) | 3 | `context7-cli`、`context7-mcp`、`find-docs` |
| [anthropics/skills](https://github.com/anthropics/skills) | 3 | `mcp-builder`、`skill-creator`、`webapp-testing` |
| [obra/superpowers](https://github.com/obra/superpowers) | 3 | `diagnosing-superpowers`、`writing-plans`、`writing-skills` |

### 5. `security`（1 个）

| 来源仓库 | 数量 | 技能列表 |
| --- | --- | --- |
| [cloudflare/security-audit-skill](https://github.com/cloudflare/security-audit-skill) | 1 | `security-audit` |

### 自建技能 (`custom/`)

暂无，后续自建技能可放入 `custom/<skill-name>/`（或运行 `./bin/skill-hive new <name>`），并同步更新 `skills.manifest.json`。

## DSH 插件与生态备忘

本仓库面向多 Agent 技能复用；若使用 DeepSeek Harness (DSH)，内置推荐的官方扩展包（`session-search` / `timeline` / `forge`）可在 Plugins 页面启用，社区插件建议先审阅源码与 `engines.dsh` 兼容性后再按需安装。
