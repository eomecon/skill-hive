# Skill Hive

个人技能包库，用于集中沉淀与版本管理常用技能：

- `external/`：从外部仓库或社区导入的技能包（保留上游结构与许可证）
- `custom/`：自行编写或定制维护的技能包

## 目录结构

```text
skill-hive/
├── README.md
├── go.mod
├── cmd/skill-hive/          # CLI 入口
├── pkg/hive/                # 技能管理核心包
├── skills.manifest.json     # 技能清单（来源、版本、上游 commit 等元信息）
├── external/                # 外部导入技能
│   ├── design-taste-frontend/
│   └── taste-copywriting/
└── custom/                  # 自建技能
```

## CLI 维护工具 (`skill-hive`)

```bash
go build -o bin/skill-hive ./cmd/skill-hive
./bin/skill-hive list
./bin/skill-hive doctor
./bin/skill-hive import https://www.tasteskill.dev/guide
./bin/skill-hive update
./bin/skill-hive new my-skill --desc "My custom skill"
./bin/skill-hive link --agents
./bin/skill-hive sync --push
```

默认远端仓库：`git@github.com:eomecon/skill-hive.git`。

## 已收录技能

### 外部技能 (`external/`)

| 技能名 | 路径 | 版本 / 来源 | 说明 |
| --- | --- | --- | --- |
| `design-taste-frontend` | [external/design-taste-frontend](external/design-taste-frontend/SKILL.md) | `2.6.0` · [Leonxlnx/taste-skill](https://github.com/Leonxlnx/taste-skill) ([Guide](https://www.tasteskill.dev/guide)) | 网站、落地页、产品页、作品集与仪表盘的端到端设计与浏览器自检技能 |
| `golang-dependency-management` | [external/golang-dependency-management](external/golang-dependency-management/SKILL.md) | `1.3.1` · [samber/cc-skills-golang](https://github.com/samber/cc-skills-golang) | Go 依赖管理、MVS、replace/exclude/retract、govulncheck 与 workspace 规范 |
| `golang-modernize` | [external/golang-modernize](external/golang-modernize/SKILL.md) | `1.5.1` · [samber/cc-skills-golang](https://github.com/samber/cc-skills-golang) | Go 新版本语法、标准库升级、测试与工具链现代化指南 |
| `taste-copywriting` | [external/taste-copywriting](external/taste-copywriting/SKILL.md) | `2.6.0` · [Leonxlnx/taste-skill](https://github.com/Leonxlnx/taste-skill) | 网站与界面文案撰写/改写技能，可独立使用 |

### 自建技能 (`custom/`)

暂无，后续自建技能可放入 `custom/<skill-name>/` 并同步更新 `skills.manifest.json`。

## 本地挂载示例

可将需要的技能软链接到 Agent 技能目录（例如 `~/.agents/skills/` 或 `~/.claude/skills/`）：

```bash
ln -s "$(pwd)/external/design-taste-frontend" ~/.agents/skills/design-taste-frontend
ln -s "$(pwd)/external/taste-copywriting" ~/.agents/skills/taste-copywriting
```
