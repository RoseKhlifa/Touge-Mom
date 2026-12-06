# 头歌妈妈

帮你完成头歌（Educoder）课程作业的开源工具。它会读取你的课程和作业，优先使用已经验证过的答案；题库里没有的题，用你自己配置的大模型生成答案，然后自测、提交，并核对每一关是否拿到分数。

> [!NOTE]
> Windows、macOS 安装包正在测试，发布后会在本仓库的 Releases 提供。现在可以按下面的步骤从源码运行。
> 不想自己配置 API key 的同学，可以使用 [touge.mom](https://touge.mom) 的网页版。

## 安装

### Windows 10、11

下载 `TougeMom-版本号-windows-amd64.exe`（ARM 电脑用 `arm64` 那个），双击运行，不用安装。

- 安装包还没有代码签名，Windows 可能提示“Windows 已保护你的电脑”：点“更多信息”，再点“仍要运行”。
- 窗口用的是系统自带的 Microsoft Edge WebView2。极少数电脑没有它，这时程序会改用浏览器打开，并给出 WebView2 的下载地址。

### macOS 12 或更新（Intel 和 Apple 芯片通用）

打开 `TougeMom-版本号-macos.dmg`，把“头歌妈妈”拖进“应用程序”。

安装包没有经过苹果公证，第一次打开会被拦下：

- macOS 15 及以上：先双击打开一次，看到提示后进入“系统设置 → 隐私与安全性”，在页面下方点“仍要打开”。
- macOS 14 及以下：在“应用程序”里按住 Control 键点“头歌妈妈”，选“打开”。

也可以在“终端”里执行下面这条命令，之后就能正常打开：

```bash
xattr -dr com.apple.quarantine "/Applications/头歌妈妈.app"
```

## 使用

打开后用头歌账号登录，在“设置”里填写你的模型 API key（推荐 DeepSeek），可以先点“测试连接”确认 key 有效。

- 题库里有答案的关卡不需要 key 也能完成；其余的关卡要用 key 调用模型。
- 程序开着的时候作业会一直做下去。关闭窗口会停止正在做的作业，关之前会先问你。
- 数据保存在用户配置目录下的 `TougeMom` 文件夹：Windows 是 `%AppData%\TougeMom`，macOS 是 `~/Library/Application Support/TougeMom`。运行日志是其中的 `client.log`。
- API key 保存在系统钥匙串里（Windows 凭据管理器、macOS 钥匙串）。
- 程序只监听本机地址 127.0.0.1:11455，并拒绝其他网站发来的请求。

## 从源码运行

需要 Go 1.25+ 和 Node.js 25+；macOS 还需要 Xcode 命令行工具（`xcode-select --install`）。

```bash
npm ci --ignore-scripts
npm run build
go run ./cmd/client
```

会打开一个独立窗口。加 `-ui browser` 改用默认浏览器，加 `-ui none` 只启动服务。

自己打安装包，结果在 `dist-client/`：

```bash
# Windows（PowerShell）
pwsh packaging/windows/build.ps1
# macOS
bash packaging/macos/build.sh
```

## 仓库内容

| 目录 | 内容 |
| --- | --- |
| `internal/educoder` | 头歌协议客户端：登录、课程、作业、编程题、选择题、终端题、图形题 |
| `internal/solver`、`internal/answer`、`internal/problem` | 求解：先查题库，再调用模型生成，自测、正式评测、按反馈修复 |
| `internal/questionbank` | 本地题库引擎（SQLite） |
| `internal/taskservice`、`internal/jobs` | 整份作业、整门课程的调度和进度 |
| `internal/web`、`web/` | 本地服务接口和界面 |
| `internal/localapp`、`cmd/client` | 在自己电脑上运行的单用户版、本机设置和独立窗口 |
| `packaging/` | Windows、macOS 安装包的打包脚本 |
| `cmd/educoder` | 命令行工具 |
| `docs/` | 头歌各类题型的协议说明 |

## 客户端的隐私原则

- 你的头歌账号、密码和 API key 只保存在你自己的电脑上，不发送给我们。
- 模型请求从你的电脑直接发给你配置的模型服务。
- 做通过的答案默认匿名回传到共享题库，帮助后面的同学少花模型费用；回传内容只有答案和评测结果，不含账号、姓名、课堂信息。设置里可以关闭。

## 开发检查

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

见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。问题和建议请提交到 [Issues](https://github.com/RoseKhlifa/Touge-Mom/issues)。

## 许可证

本项目以 [GPL-3.0](LICENSE) 发布。界面字体霞鹜文楷（LXGW WenKai）以 SIL Open Font License 1.1 发布，许可证见 `web/fonts/lxgw-wenkai/OFL.txt`。

## 声明

本项目与头歌（Educoder）平台没有任何关联。使用前请了解你所在学校和平台的规定，使用风险由你自己承担。
