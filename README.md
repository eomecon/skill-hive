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
| `afk` | [external/afk](external/afk/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 界面开发与交互实验技能（来自 `jakubkrehel/skills`） |
| `better-accessibility` | [external/better-accessibility](external/better-accessibility/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | WCAG 2.2 键盘、焦点、ARIA 与无障碍审查与修复 |
| `better-colors` | [external/better-colors](external/better-colors/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 色彩体系、语义 Token、格式转换与对比度校验 |
| `better-interface` | [external/better-interface](external/better-interface/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 聚合 `better-*` 维度的一体化界面审查 |
| `better-layout` | [external/better-layout](external/better-layout/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 分组、对齐、阅读顺序、响应式布局与多语言适配 |
| `better-motion` | [external/better-motion](external/better-motion/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 动效、过渡、拖拽与布局动画规范与性能优化 |
| `better-typography` | [external/better-typography](external/better-typography/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 字阶、行距、字体特性、断行与排版细节 |
| `better-ui` | [external/better-ui](external/better-ui/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 表面质感、圆角、阴影、图标状态与交互打磨 |
| `better-writing` | [external/better-writing](external/better-writing/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 界面文案、错误提示与空状态撰写/审查 |
| `break` | [external/break](external/break/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 常见边界与破坏性交互场景排查 |
| `build-design` | [external/build-design](external/build-design/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 按 Figma 或设计稿基于现有组件与 Token 还原 UI |
| `design-taste-frontend` | [external/design-taste-frontend](external/design-taste-frontend/SKILL.md) | `2.6.0` · [Leonxlnx/taste-skill](https://github.com/Leonxlnx/taste-skill) ([Guide](https://www.tasteskill.dev/guide)) | 网站、落地页、产品页、作品集与仪表盘的端到端设计与浏览器自检技能 |
| `explain-interface` | [external/explain-interface](external/explain-interface/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 拆解并解释现有界面结构、状态与交互效果 |
| `golang-dependency-management` | [external/golang-dependency-management](external/golang-dependency-management/SKILL.md) | `1.3.1` · [samber/cc-skills-golang](https://github.com/samber/cc-skills-golang) | Go 依赖管理、MVS、replace/exclude/retract、govulncheck 与 workspace 规范 |
| `golang-modernize` | [external/golang-modernize](external/golang-modernize/SKILL.md) | `1.5.1` · [samber/cc-skills-golang](https://github.com/samber/cc-skills-golang) | Go 新版本语法、标准库升级、测试与工具链现代化指南 |
| `interface-review` | [external/interface-review](external/interface-review/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 面向界面实现与变更的系统化界面审查 |
| `state-machine` | [external/state-machine](external/state-machine/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | UI 状态机设计与状态切换梳理 |
| `taste-copywriting` | [external/taste-copywriting](external/taste-copywriting/SKILL.md) | `2.6.0` · [Leonxlnx/taste-skill](https://github.com/Leonxlnx/taste-skill) | 网站与界面文案撰写/改写技能，可独立使用 |
| `upskill` | [external/upskill](external/upskill/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 技能编写、来源整理与优化辅助 |
| `variant` | [external/variant](external/variant/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 组件与界面多变体探索和对比选择 |
| `viewport-audit` | [external/viewport-audit](external/viewport-audit/SKILL.md) | `main@2c72762` · [jakubkrehel/skills](https://github.com/jakubkrehel/skills) | 多视口浏览器测量、溢出与响应式回归审计 |

### 自建技能 (`custom/`)

暂无，后续自建技能可放入 `custom/<skill-name>/` 并同步更新 `skills.manifest.json`。

## 本地挂载示例

可将需要的技能软链接到 Agent 技能目录（例如 `~/.agents/skills/` 或 `~/.claude/skills/`）：

```bash
ln -s "$(pwd)/external/design-taste-frontend" ~/.agents/skills/design-taste-frontend
ln -s "$(pwd)/external/taste-copywriting" ~/.agents/skills/taste-copywriting
```
