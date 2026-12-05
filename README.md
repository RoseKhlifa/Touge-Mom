# 头歌妈妈

帮你完成头歌（Educoder）课程作业的开源工具。它会读取你的课程和作业，优先使用已经验证过的答案；题库里没有的题，用你自己配置的大模型生成答案，然后自测、提交，并核对每一关是否拿到分数。

> [!NOTE]
> 桌面客户端（Windows、macOS）还在开发中，发布后会在本仓库的 Releases 提供安装包。
> 不想自己配置 API key 的同学，可以使用 [touge.mom](https://touge.mom) 的网页版。

## 仓库内容

| 目录 | 内容 |
| --- | --- |
| `internal/educoder` | 头歌协议客户端：登录、课程、作业、编程题、选择题、终端题、图形题 |
| `internal/solver`、`internal/answer`、`internal/problem` | 求解：先查题库，再调用模型生成，自测、正式评测、按反馈修复 |
| `internal/questionbank` | 本地题库引擎（SQLite） |
| `internal/taskservice`、`internal/jobs` | 整份作业、整门课程的调度和进度 |
| `internal/web`、`web/` | 本地服务接口和界面 |
| `cmd/educoder` | 命令行工具 |
| `docs/` | 头歌各类题型的协议说明 |

## 客户端的隐私原则

- 你的头歌账号、密码和 API key 只保存在你自己的电脑上，不发送给我们。
- 模型请求从你的电脑直接发给你配置的模型服务。
- 做通过的答案默认匿名回传到共享题库，帮助后面的同学少花模型费用；回传内容只有答案和评测结果，不含账号、姓名、课堂信息。设置里可以关闭。

## 从源码构建

需要 Go 1.25+ 和 Node.js 25+。

```bash
go build ./...
go vet ./...
go test ./...

npm ci --ignore-scripts
npm test
npm run typecheck
```

命令行工具：

```bash
go run ./cmd/educoder --help
```

## 参与贡献

见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。

## 许可证

本项目以 [GPL-3.0](LICENSE) 发布。界面字体霞鹜文楷（LXGW WenKai）以 SIL Open Font License 1.1 发布，许可证见 `web/fonts/lxgw-wenkai/OFL.txt`。

## 声明

本项目与头歌（Educoder）平台没有任何关联。使用前请了解你所在学校和平台的规定，使用风险由你自己承担。
