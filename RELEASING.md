# 发布新版本

已经装了头歌妈妈的电脑会自动检查新版本（打开程序时一次，之后每小时一次），有新版本时弹窗提示，学生点“立即更新”后下载，下好后点“立即安装并重启”。新版本从 Cloudflare R2（`update.touge.mom`）分段同时下载，走系统设置里的代理或者直连，哪条快用哪条；R2 连不上时从 GitHub 下载。

客户端只安装用发版钥匙签过名的版本：先读更新清单（版本、更新说明、每个文件的大小和 SHA-256），用内置的公钥核对清单的签名，再核对下载的文件。签名或文件对不上就不安装。

## 一次性配置

### 1. R2 存储

1. Cloudflare 控制台 → R2 → 创建存储桶 `touge-mom`。
2. 存储桶的“设置” → “自定义域” → 连接 `update.touge.mom`。
3. R2 → “管理 API 令牌” → 创建令牌：权限选“对象读和写”，只允许这个存储桶。记下账户 ID、访问密钥 ID 和机密访问密钥。
4. 本仓库 → Settings → Secrets and variables → Actions → Secrets，添加：
   - `R2_ACCOUNT_ID`
   - `R2_ACCESS_KEY_ID`
   - `R2_SECRET_ACCESS_KEY`

存储桶或域名换了名字的话，在同一页的 Variables 里设 `R2_BUCKET`、`R2_PUBLIC_BASE_URL`，并改 `internal/release/manifest.go` 里的 `DefaultBaseURL`。

### 2. 发版钥匙

一共两把钥匙，都用 ECDSA P-256：

- 主钥匙：CI 用它给每个版本签名。
- 备用钥匙：只离线保存。主钥匙泄露或丢失时，用备用钥匙签名，客户端照样认。

在仓库以外的文件夹里生成（Windows 上用 Git Bash）：

```bash
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out update-signing-main.pem
openssl pkey -in update-signing-main.pem -pubout -out update-signing-main.pub.pem
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out update-signing-backup.pem
openssl pkey -in update-signing-backup.pem -pubout -out update-signing-backup.pub.pem
```

- 把 `update-signing-main.pem` 的全部内容（包括 BEGIN 和 END 两行）添加为 Secret `TOUGEMOM_UPDATE_SIGNING_KEY`。
- 两个私钥（不带 `.pub` 的文件）各自离线保存一份，比如放进密码管理器，然后从电脑上删掉。GitHub 的 Secret 存进去以后读不出来。
- 私钥不要提交到任何仓库，也不要发给任何人，包括 AI 助手。
- 两个公钥（`.pub.pem`）写进 `internal/release/keys.go` 的 `trustedKeyPEMs`，主钥匙在前，然后发一个新版本。客户端里没有公钥时不会自动更新，设置里显示“这个版本不会自动更新”。

### 3. 换钥匙

主钥匙泄露时：

1. 把 `TOUGEMOM_UPDATE_SIGNING_KEY` 换成备用钥匙，发一个新版本。客户端认得备用钥匙，会正常更新。
2. 再生成一把新的备用钥匙，在 `keys.go` 里删掉泄露的公钥、加上新的备用公钥，再发一个版本。

两把私钥都丢了，老客户端就不能自动更新了，只能请大家到发布页下载新版本。

## 每次发布

1. 在 `internal/release/history.md` 最上面写这个版本的更新说明（格式写在文件开头），和代码一起提交。客户端的“版本历史”、更新窗口和官网的版本历史都读这里；更新清单带着最近 30 个版本的，所以老版本更新时能看到中间每一版改了什么。
2. 用同一段说明推一个带说明的版本标签：

   ```bash
   (cd desktop && go run ./cmd/update-manifest notes --version 0.1.210) > notes.md
   git tag -a v0.1.210 --cleanup=whitespace -F notes.md
   git push origin v0.1.210
   ```

   客户端提示更新时最上面一版显示的就是这段说明。`--cleanup=whitespace` 不能省：git 默认把 `#` 开头的行当成注释删掉，Markdown 标题就没了。
3. “构建”工作流会测试、编译 Windows 和 macOS 版，然后正式发布这个版本。发布页上的说明是标签里的说明，后面自动加上下载说明。附带的文件：
   - `TougeMom-版本号-windows-setup.exe`：安装程序；
   - `TougeMom-版本号-windows-amd64.exe`、`TougeMom-版本号-windows-arm64.exe`：免安装版，也是自动更新替换的文件；
   - `TougeMom-版本号-macos.dmg`：安装包；
   - `TougeMom-版本号-macos.zip`：自动更新替换的 `头歌妈妈.app`；
   - `SHA256SUMS.txt`。
4. 发布后，“构建”工作流接着启动“在线更新”工作流：
   - 下载发布的文件，按 `SHA256SUMS.txt` 核对；
   - 上传到 R2 的 `touge-mom/releases/版本标签/`，再从 `update.touge.mom` 核对一遍大小；
   - 用这个版本的源码编译清单工具 `desktop/cmd/update-manifest`，生成更新清单，用 `TOUGEMOM_UPDATE_SIGNING_KEY` 签名，再用这个版本内置的公钥核对签名，核对不过就停下；
   - 先上传签名、再上传清单（`touge-mom/stable/manifest.json` 和 `manifest.json.sig`）；已经发布的清单版本更高时保持不变；
   - 把同一份清单附到 GitHub 发布里（`update-manifest.json` 和 `.sig`），R2 连不上时客户端从这里读；
   - R2 里只保留最近 5 个版本，正在使用的清单指向的版本一直保留。保留几个由 Variable `R2_KEEP_RELEASES` 决定，0 表示全部保留。
5. 打开 <https://update.touge.mom/touge-mom/stable/manifest.json>，确认版本号对了。客户端的“设置 → 关于与更新”里可以点“检查更新”立即检查。

想先看一眼再发布的话，推一个不带说明的标签（`git tag v0.1.210`）：这时只建草稿。在 Releases 里编辑草稿，把更新说明写在 `<!-- install -->` 这一行上面（下面是下载说明，客户端不显示），然后发布；发布后“在线更新”会自动运行。

勾了 Pre-release 的版本只上传文件，不发布清单，客户端不会自动安装它。

## 手动运行

Actions → 在线更新 → Run workflow，填版本标签。勾选“同时发布更新清单”才会改动已经发布的清单。可以用来：

- 把某个版本补传到 R2；
- 配好钥匙以前发布的版本，补发清单；
- 给已经发布的版本改下面这几个选项（同一个版本可以重新发布清单）。

### 分批推送

- 手动运行时，“先推给百分之几的电脑”填 20：只有大约 20% 的电脑会自动收到这个版本的提示。按电脑随机分组，同一台电脑的结果是固定的。自己点“检查更新”的人不受这个限制。
- 没发现问题的话，再手动运行一次，这一项空着，所有电脑都会收到。
- 想让以后每个新版本都先分批推送，就设 Variable `UPDATE_ROLLOUT`（比如 20）。发布时自动按这个比例推送，之后照上面再手动推给全部电脑。

### 最低版本

“最低版本”填 `0.1.210`：低于这个版本的客户端必须更新，提示里没有“稍后”。头歌改了接口、老版本会出错时用。

### 暂停自动安装

“暂停自动安装的电脑”填 `windows-arm64`（可以填几个，用空格分开；`*` 表示全部）：这些电脑不再自动安装这个版本，改为提示到发布页下载。新版本在某种电脑上有问题时用，修好后发一个新版本即可。

## 本机测试

客户端可以改读别的清单（签名在同一地址后面加 `.sig`）：

```bash
# 只读这一份清单，可以是本机的 http://127.0.0.1
TOUGEMOM_UPDATE_URL=http://127.0.0.1:8080/touge-mom/stable/manifest.json ./头歌妈妈
# 不检查更新
TOUGEMOM_UPDATE_URL=off ./头歌妈妈
```

`go run .` 运行的开发版默认不检查更新，设了 `TOUGEMOM_UPDATE_URL` 才检查。用测试钥匙时，在本机临时生成一把，把公钥临时加进 `keys.go`，测完删掉钥匙、改回 `keys.go`，不要提交。

清单工具也可以在本机核对一份清单：

```bash
cd desktop
go run ./cmd/update-manifest verify --in manifest.json --sig manifest.json.sig
```
