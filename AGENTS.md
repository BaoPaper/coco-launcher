# coco-launcher

本项目是一个 Linux 下的轻量化 Windows 游戏启动器，基于 umu-launcher，使用 Go + [MyGo](https://github.com/egoist/mygo) 开发，使用 Nix + Flake 管理依赖。

1. 不写测试：不要编写 `*_test.go` 或测试脚本（除非明确要求）。
2. 边界兼容与迁移：变更 `config.json`、`games.json` 等持久化结构时需避免破坏已有用户配置，但禁止在业务与 UI 代码中散落兼容判断；旧字段迁移与默认值补全统一收口在 `internal/config` 加载边界一次性规范化为最新结构，内部代码与接口重构仍不保留兼容垫片。
3. 保持模块化：按职责拆分代码，不把逻辑全堆回 `config` 或单个 UI 文件。
4. UI 约定：游戏概览页只读；界面避免出现 `bwrap` 等底层实现词；少用冗余 toast，优先在对应控件上内联反馈状态。
5. Git：仅在用户明确要求时创建本地 commit，不要主动 `git push`。
6. MyGo 文档：查阅 MyGo（`github.com/egoist/mygo`）API 时优先使用 `direnv exec . go doc` 获取准确的本地文档。

## 代码结构规范

1. 包分层与依赖：保持单向无环依赖，`cmd` 只做参数解析与命令分发，`internal/app` 只做 UI 展示与交互编排，具体能力下沉到各自领域包；跨包传参使用轻量结构体，避免底层领域包反向依赖 `config` 或 `app`。
2. 文件拆分：单个 `.go` 文件控制在 200–500 行以内，新增大块功能时按职责拆出独立文件，不把业务编排和视图渲染堆在同一文件中，也不在多个文件中复制同一套查找或任务调度逻辑。
3. 状态收口：弹窗、表单草稿和子功能模块的临时状态集中放到独立子结构体中，不直接在 `app.State` 顶层平铺。
4. 日志与错误：命令行运行日志统一通过 `internal/applog` 输出到 `stderr`，保持 `stdout` 只输出 CLI 子命令结果；持久化或系统对话框失败时必须记录日志并反馈给用户，不静默忽略。
5. 注释：只保留导出类型和函数的简洁 docstring，以及解释“为什么”的必要注释，不写复述代码动作的注释。

## 构建与验证

宿主默认无 `go`，通过 `direnv exec .` 运行检查：

```bash
direnv exec . go vet ./...
direnv exec . go build ./...
nix build --no-link --print-out-paths
```
