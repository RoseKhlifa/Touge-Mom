# 头歌妈妈

帮你完成头歌（Educoder）课程作业的开源工具。它会读取你的课程和作业，优先使用已经验证过的答案；题库里没有的题，用你自己配置的大模型生成答案，然后自测、提交，并核对每一关是否拿到分数。

> [!NOTE]
> 安装包在 [touge.mom](https://touge.mom) 下载，那里有放行安装和申请 key 的图文步骤；本仓库的 [Releases](https://github.com/RoseKhlifa/Touge-Mom/releases) 里也有。macOS 版还没有在很多电脑上试过，遇到问题请到 [Issues](https://github.com/RoseKhlifa/Touge-Mom/issues) 反馈。
> 不想自己配置 API key 的同学，可以使用[网页版](https://touge.mom/work)。

## 安装

### Windows 10、11

下载 `TougeMom-版本号-windows-setup.exe`，双击安装。x64 和 ARM 电脑都用这一个；只装给当前用户，不需要管理员权限。装好后开始菜单和桌面上会有“头歌妈妈”。

- 安装包还没有代码签名，Windows 可能提示“Windows 已保护你的电脑”：点“更多信息”，再点“仍要运行”。
- 窗口用微软的 WebView2 显示。Windows 11 自带；少数 Windows 10 电脑没有，安装程序会自动装上。
- 不想安装的话，下载 `TougeMom-版本号-windows-amd64.exe` 直接运行。电脑缺少 WebView2 时，它会提示你下载。
- 卸载：在“设置 → 应用”里找到“头歌妈妈”。你的设置和作业记录会保留下来，不需要的话删掉 `%AppData%\TougeMom`。

### macOS 13 或更新（Intel 和 Apple 芯片通用）

打开 `TougeMom-版本号-macos.dmg`，把“头歌妈妈”拖进“应用程序”。

安装包没有经过苹果公证，第一次打开会被拦下：

- macOS 15 及以上：先双击打开一次，看到提示后进入“系统设置 → 隐私与安全性”，在页面下方点“仍要打开”。
- macOS 14 及以下：在“应用程序”里按住 Control 键点“头歌妈妈”，选“打开”。

也可以在“终端”里执行下面这条命令，之后就能正常打开：

```bash
xattr -dr com.apple.quarantine "/Applications/头歌妈妈.app"
```

## 答案从哪来

每一关都按这个顺序找答案：

1. **先查云端题库。** 同学们做对过的答案都在这里，有就直接用，不花钱。
2. **题库里没有，再请 AI 做。** 用你自己填的模型 API key（推荐 DeepSeek）让 AI 写答案，按用量从你的 key 里扣钱。没填 key 的话，这些关先放着，填了 key 以后再做。
3. **评测结果存进题库。** 交给头歌正式评测过的答案匿名存进云端题库，下一个同学遇到同一关就不用再花钱。设置里可以关掉分享，关掉以后照样能查题库。

不管答案从哪来，都要过头歌的正式评测；没过的关会请 AI 重写。

## 使用

打开后用头歌账号登录，在“设置”里填写你的模型 API key（推荐 DeepSeek），可以先点“测试连接”确认 key 有效。

- 题库里有答案的关卡不需要 key 也能完成；其余的关卡要用 key 调用模型。
- 也可以用其他兼容 OpenAI 接口的模型服务：在“设置 → 模型 → 模型服务”里填它的地址（一般以 `/v1` 结尾）和 key，点“获取模型”从列表里选一个模型，再照它的价目表填价格（用来估算花费）。
- 在“设置 → 花费”里可以限制模型的花费：每道题默认最多 0.5 元，每月默认不限。一道题花到上限还没做出来，就先放下，接着做别的题；本月花到上限，需要模型的关卡都会停下，题库里有答案的关卡照常做完。调高上限后再执行一次（每月的上限也可以等到下个月），会接着做。
- “设置 → 花费”下面有花费记录：每道题调用了几次模型、什么时候、一共花了多少，点开能看到每一次。金额是按用量和模型价格估算的，实际扣多少以模型平台的账单为准。
- 程序开着的时候作业会一直做下去。关闭窗口会暂停正在做的作业（关之前会先问你），下次打开并登录后自动接着做，已经满分的关卡不会重做；一周以前暂停的不再接着做。
- 程序打开时检查一次有没有新版本，之后每小时一次。有新版本会弹出窗口说明改了什么，点“立即更新”开始下载，能看到进度；可以点“后台下载”接着做别的，下好了会提醒你。下好后点“立即安装并重启”就装好了，正在做的作业重启后接着做。下载会走系统设置里的代理（比如 Clash 打开的系统代理），连不上代理就直接连；下载中断了，下次从断的地方接着下。安装前会核对发布签名，对不上的不会安装。不想自动检查的话，在“设置 → 关于与更新”里关掉，需要时点“检查更新”。
  - macOS 要把头歌妈妈放在“应用程序”文件夹里，从那里打开才能自动更新。
  - Windows 免安装版放在没有写入权限的文件夹里时不能自动更新。不能自动更新时，程序会提示你到发布页下载。
- 数据保存在用户配置目录下的 `TougeMom` 文件夹：Windows 是 `%AppData%\TougeMom`，macOS 是 `~/Library/Application Support/TougeMom`。运行日志是其中的 `client.log`。
- API key 保存在系统钥匙串里（Windows 凭据管理器、macOS 钥匙串）。
- 登录过的账号会出现在登录页账号框的下拉列表里，显示名字和登录时填的手机号（或邮箱、学号）；登录以后也可以在右上角的账号菜单里切换。鼠标移到列表里的账号上，右边的 × 可以把它删掉。
  - 登录时可以勾选“记住密码”和“自动登录”，两个默认都不勾。勾了“记住密码”，以后选这个账号，密码会自己填上，切换到这个账号也不用输密码；头歌不认这个密码了（比如改过密码），程序就忘掉它，请你重新输入。没记住密码的账号，切换时要输密码。
  - 勾了“自动登录”，下次打开直接登录这个账号，不用输密码也不用点登录。每次登录都要重新选；点“退出登录”就取消。
  - 这些都加密存在数据目录的 `accounts.bin`，解密用的钥匙在系统钥匙串里；电脑上没有可用的钥匙串时，什么都不记。在别人也用的电脑上，请不要勾选这两项，用完把账号从列表里删掉。
- 程序不在网络上监听任何端口：窗口和服务在同一个程序里直接通信。

## 从源码运行

需要 Go 1.27+ 和 Node.js 25+；macOS 还需要 Xcode 命令行工具（`xcode-select --install`）。

```bash
npm ci --ignore-scripts
npm run ui:build
cd desktop
go run .
```

窗口用 [Wails v3](https://v3.wails.io) 搭建：Windows 上是 WebView2，macOS 上是 WKWebView。加 `-data 目录`（或者设环境变量 `TOUGEMOM_DATA_DIR`）可以换一个数据目录试用。

自己打安装包要先装 Wails 命令行，Windows 还要装 [NSIS 3](https://nsis.sourceforge.io/Download)。结果在 `desktop/bin/`：

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
# Windows（PowerShell）
pwsh desktop/build/windows/package.ps1
# macOS
bash desktop/build/darwin/package.sh
```

## 仓库内容

| 目录 | 内容 |
| --- | --- |
| `internal/educoder` | 头歌协议客户端：登录、课程、作业、编程题、选择题、终端题、图形题 |
| `internal/solver`、`internal/answer`、`internal/problem` | 求解：先查云端题库，再调用模型生成，自测、正式评测、按反馈修复 |
| `internal/questionbank` | 本机的做题记录（SQLite）：断点续做、不重复试已经失败的答案 |
| `internal/cloudbank`、`internal/cloudsync` | 云端题库（api.touge.mom）的接口和客户端的同步：查答案、待分享记录 |
| `internal/taskservice`、`internal/jobs` | 整份作业、整门课程的调度和进度 |
| `internal/web` | 本地服务接口 |
| `ui/` | 客户端界面（React） |
| `web/` | 界面共用的部分：接口调用、做题进度和停止原因的说法、字体和图标 |
| `internal/localapp` | 在自己电脑上运行的单用户版和本机设置 |
| `desktop/` | 桌面客户端：Wails 窗口、在线更新（`desktop/update`），Windows、macOS 的打包脚本（单独的 Go 模块） |
| `internal/release` | 发布清单：每个版本的程序和安装包、签名和客户端信任的公钥；版本历史 `history.md` |
| `cmd/educoder` | 命令行工具 |
| `docs/` | 头歌各类题型的协议说明 |

## 客户端的隐私原则

- 你的头歌登录状态、记住的密码和 API key 只保存在你自己的电脑上，不发送给我们；不勾选“记住密码”，密码只用来登录，不保存。
- 模型请求从你的电脑直接发给你配置的模型服务。
- 每一关先查云端题库，有答案的直接用，不花模型费用。
- 检查更新只下载公开的更新清单和安装文件，不发送账号、安装编号或其他个人信息。
- 正式评测的结果默认匿名分享到云端题库，帮助后面的同学少花模型费用；分享的只有题目、答案和评测结果，不含账号、姓名、课堂信息，代码里出现你的姓名或登录名时不分享。设置里可以关闭，关闭后仍然可以查。

## 开发检查

```bash
go build ./...
go vet ./...
go test ./...

npm ci --ignore-scripts
npm test
npm run typecheck

cd desktop
go vet ./...
go test ./...
```

命令行工具：

```bash
go run ./cmd/educoder --help
```

## 参与贡献

见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。发布新版本的步骤见 [RELEASING.md](RELEASING.md)。问题和建议请提交到 [Issues](https://github.com/RoseKhlifa/Touge-Mom/issues)。

## 许可证

本项目以 [GPL-3.0](LICENSE) 发布。界面字体霞鹜文楷（LXGW WenKai）以 SIL Open Font License 1.1 发布，许可证见 `web/fonts/lxgw-wenkai/OFL.txt`。

## 声明

本项目与头歌（Educoder）平台没有任何关联。使用前请了解你所在学校和平台的规定，使用风险由你自己承担。
