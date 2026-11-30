# coco-launcher

本项目是一个 Linux 下的轻量化 Windows 游戏启动器，基于 umu-launcher，使用 Go + [MyGo](https://github.com/egoist/mygo) 开发，使用 Nix + Flake 管理依赖。

1. 不写测试：本项目处于快速原型阶段，不要编写 `*_test.go` 或测试脚本（除非明确要求）。
2. 不兼容旧版本：变更 `config.json`、`games.json` 或数据结构时直接修改字段与默认值，不保留旧版本迁移或兼容垫片。
3. 保持模块化：按职责拆分代码，不把逻辑全堆回 `config` 或单个 UI 文件。
4. UI 约定：游戏概览页只读；界面避免出现 `bwrap` 等底层实现词；少用冗余 toast，优先在对应控件上内联反馈状态。
5. Git：仅在用户明确要求时创建本地 commit，不要主动 `git push`。

## 构建与验证

宿主默认无 `go`，通过 `direnv exec .` 运行检查：

```bash
direnv exec . go vet ./...
direnv exec . go build ./...
nix build --no-link --print-out-paths
```
