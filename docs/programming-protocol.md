# 代码题协议与录制证据

## Linux 实训的延迟关卡与源码换行

运行关卡清单 `myshixuns/:identifier/challenges.json` 中，`status=3` 且
`identifier=null` 表示尚未创建该关运行实例。作业计划保留其经过作业进度和
header 核对的题目 ID、标题、位置与题型；执行到这一必做关时，通过原站任务页
使用的 `GET shixuns/:id/shixun_exec.json`，携带 `id`、`challenge_id` 和
`homework_common_id` 进入。入口返回后重新读取任务，验证完整的作业、课堂、
实训、学生运行实例和关卡身份，再绑定到 solver。源站拒绝跳关或返回另一关时
保留失败，不向返回的其他关卡写答案。选做关卡不创建实例，题库采集也不调用
创建入口。

外部编程答案可能来自启用了 Git `core.autocrlf` 的 Windows 工作树。源站编辑器
保存会将 CRLF 转为 LF，因此外部绑定在创建执行候选前统一 CRLF 为 LF；原始
外部记录、内容与来源哈希不改写。候选哈希及保存后、提交后读回仍使用精确字节
比较，旧 CRLF 候选不会优先复用。缺失或 null 的源码响应字段不再当作空文件；
显式的空字符串仍是合法空文件。源码确认失败保留真实自测结果，诊断只包含长度、
换行计数和哈希，不记录源码或登录材料。

自测返回完整且精确匹配的已知“启动环境失败”响应时，仅用相同候选重试一次；
重复环境故障记为未确认，不写入错误答案记录。模型输出截断后的完整输出配置
会保留到续跑；重复失败源码先升级修复配置，连续三次仍无进展或连续三次返回
不可用输出，返回 `generation_stalled` 并保留原因与费用。该状态不会自动续跑
同一无效生成循环；达到通过状态仍须正式评测和当前关卡满分证据。

本次协议来自本地 `openwork_to_finishwork.har`。录制保持原样且不进入 Git。本文使用路径占位符；认证材料、执行密钥、WebSocket 地址和账号信息不写入文档或测试。分析按 `startedDateTime` 排序，不能按 HAR 数组顺序执行：该录制按连接/路径组织，共 152 条记录，其中 Educoder 相关 68 条（数据接口 62、页面 4、自测 WebSocket 2），其余 84 条排除。

## 支持的题型与上下文

此次仅证实代码题：任务顶层 `st=0`、`challenge.st=0`、`challenge.with_code_file=true`。模块保留题型值，只有符合这组特征的任务进入代码题动作；其他或缺失特征保留为未支持类型。作业 `homework_type=practice` 和 `is_shixun=true` 只表明实训作业，不能单独作为代码题分类。

| 字段 | 用途 |
| --- | --- |
| `homework_common_id` | 串联课堂作业、题目、保存、自测和评测；保存及 extras 中为字符串 |
| `game.identifier` | `/api/tasks/:game` 的路径标识 |
| `game.id` | `update_file.game_id` 的数字 ID |
| `challenge.id` | 保存/评测 extras 和轮询 `challenge_id` |
| `challenge.task_pass` | Markdown 题干，保留原文 |
| `challenge.path` | 本关已知可编辑文件路径，以全角分号分隔，去除空项 |
| `myshixun.identifier` | `/api/myshixuns/:identifier/update_file.json` 路径 |
| `myshixun.id` | 自测 WebSocket 订阅中的数字 `data` |
| `shixun_environments[]` | 运行环境 `shixun_environment_id` 与 `tab_type` |
| `user.user_id` | 保存与正式评测的 `extras.currentUserId` |

`challenge.path` 里的文件不一定都要作答：例如爬虫关卡会把被解析的网页（`test.html`）也放进编辑器。当可编辑文件混用了语言、且其中至少一个带有 `***** Begin *****` / `***** End *****` 作答区标记时，只有带标记的文件保留为可编辑，其余文件作为只读参考交给模型（单个 64 KB、总计 128 KB 以内，超出则不放入上下文），模型不再重复输出这些文件，也不再因 Python 与 HTML 混用而触发 `mixed_language_contract`。2026-11-21 有两关因为被迫重写 17 KB 的网页而在输出上限处截断，正是这个原因。

作业只有两关，任务响应 `game_count=2`；整个实训 `shixun.challenges_count=12`，两关原始 `challenge.position=3/4`。展示与遍历本作业时应使用作业关卡数据和 `next_game`，不能将整个实训数量或原始 position 当作本作业的关卡数量/序号。

## 已观察的请求顺序

下列 entry 均为原始 HAR 的 **0-based** 索引。第一关缺少自测前保存记录，应直接重放已观察的自测，不能补造该次请求。

| 阶段 | 方法与路径 | 第一关 entry | 第二关 entry |
| --- | --- | --- | --- |
| 作业详情/关卡清单 | `GET /api/homework_commons/:homework.json`、`/shixun_challenge_data.json` | 146 / 144 | 共用 |
| 开始挑战 | `GET /api//shixuns/:shixun/shixun_exec.json` | 149（304，无响应体） | 使用 `next_game` |
| 读取题目 | `GET /api/tasks/:game.json` | 120 | 109 |
| 读取代码 | `GET /api/tasks/:game/rep_content.json` | 110 | 97 |
| 自测前保存 | `POST /api/myshixuns/:identifier/update_file.json`，`evaluate=0` | 未记录 | 134 |
| 自测启动 | `POST /api/tasks/:game/log_output` | 111 | 99 |
| 自测输出 | WebSocket `/log` | 0 | 1 |
| 提交前保存 | `POST /api/myshixuns/:identifier/update_file.json`，`evaluate=1` | 133 | 135 |
| 正式评测 | `POST /api/tasks/:game/game_build.json` | 118 | 106 |
| 评测轮询 | `GET /api/tasks/:game/game_status.json` | 113 / 114 / 115 / 116 | 101 / 102 / 103 / 104 |
| 计时上报 | `POST /api/tasks/:game/cost_time.json` | 119 | 107 |
| 离开时保存 | `POST /api/myshixuns/:identifier/update_file.json`，`evaluate=0` | 136 | 137（空响应体） |
| 返回详情确认 | 作业详情、`shixun_challenge_data.json` | 148 / 145（两关汇总） | 共用 |

此次 `shixun_exec` 只有 304，无响应体；沿用现有客户端已验证的进入入口，但本次离线重放从实际录制的 task 响应开始，不为该 304 编造 `game_identifier`。

## 题干与编辑器文件

`rep_content` 的 query 为 `path`、`homework_common_id`，并由已有认证层补充登录提示。路径正常 URL 编码一次，不重复编码。响应结构：

```json
{
  "content": { "content": "BASE64_UTF8_CURRENT_CODE", "size": 0 },
  "language": "cpp",
  "file_type": "txt",
  "filename": "example.cpp"
}
```

`file_type=txt` 不代表文件扩展名为 `.txt`。扩展名应从精确 `filename` 或路径中获取。客户端返回题干、文件路径、文件名、扩展名、语言及解码后的代码。

| 本作业关卡 | 文件路径 | 本次读取到的代码 |
| --- | --- | --- |
| 基于栈的回文字符序列判断 | `242/242基于栈的回文字符序列判断1.0.cpp` | 已含填写的函数，和提交前保存内容一致 |
| 入栈和出栈的基本操作 | `243/243入栈和出栈的基本操作1.0.cpp` | 待填写函数模板，后续保存为编辑后的代码 |

本次只读到这两个 `.cpp` 文件，没有目录树、`.h` 或多文件读取记录；不主动重置仓库来寻找原始模板。模块能保留路径中的后缀及多个已列路径，但多文件保存/评测顺序仍待其他录制核实。

## 保存与自测

保存发送明文代码，保留换行和空格。`evaluate=0` 表示普通保存，`evaluate=1` 表示正式评测前保存。请求包含 `path`、`content`、数字 `game_id`、`tab_type`、`exercise_id:null`、字符串 `homework_common_id`，以及录制中出现的 extras 上下文。

保存响应 `content` 是对象：`{commitID, content, size}`，其中 `content` 为 Base64；`sec_key`、`resubmit`、`content_modified` 要原样关联到本次评测。`content.commitID` 放入 `game_build.extras.commitID`。普通保存可能返回非空 `resubmit`，不能将其固定为空字符串。

自测请求为：

```text
POST /api/tasks/:game/log_output
{test_case_content, shixun_environment_id, tab_type,
 extras:{homework_common_id}}
```

HTTP 响应只给 `data.wss_url`。连接其 `/log`，客户端发送明文 JSON `{tp:"log",data:myshixun.id}`。服务端帧内容采用应用层 Base64 编码，文本帧和二进制帧均按同一编码处理。原始 HAR 及原编译任务页的 `Base64.decode` 证明这不是 HAR 额外编码；本次针对故障任务的线上流核验还确认首个 stdout 帧含 URL-safe 字符 `-`，结束帧仍是 Base64 编码的 `ProcessFinished`。仅使用标准 Base64 解码器会把该合法输出误判为坏帧。

客户端接受标准与 URL-safe Base64、有 padding 或无 padding 的形式，并忽略编码文本中的 ASCII 空白。解码后累积 stdout，只有精确的 `ProcessFinished` 才表示输出完整。普通明文不会作为解码失败后的兜底输出，未编码的结束标记也不当作成功；运行器 JSON 错误帧、无效编码、提前关闭、超时或超出输出限制均保留未完成状态。错误诊断只记录受控原因及帧类型/长度，不保存原始帧或运行地址。完整输出在结束标记后统一校验 UTF-8，以允许一个多字节字符分布在相邻消息中。

两次自测输入均与该关公开 `test_sets[0].input` 一致。stdout 比较先把 CRLF 归一为 LF，再允许一次可选的终止换行，以兼容题目样例缺少最后换行而程序正常输出换行的情况。内部空格、额外空行和输出内容仍严格比较。自测输出相等不等于正式通关，必须继续取得正式评测和当前关卡满分证据。

公开样例仅取 `is_public=true` 的测试。输入与预期输出同时为精确空字符串的条目视为无可观察输出的占位项，不用于自测。有输入、预期输出为空（或只有空白）的样例只给出了输入：平台没有显示这组的预期输出，不等于程序应当什么都不输出。2026-12-14 一门课的 BF、KMP 查询关卡就有这种样例（输入“枝条弯曲”，预期输出为空），打印出对应植物的正确代码因此被判失败。这类样例不用于自测，交给正式评测判定；只因这类样例被判失败的历史答案会重新评测；生成答案时也会告诉模型这组只给了输入。只缺输入的样例仍有效。未公开测试输入/输出以及没有可运行公开样例都不阻止 `submit` 模式继续正式评测；单独请求 `selftest` 模式时，无公开样例返回 `selftest_skipped`。这项规则不会把隐藏的测试结果或不完整的通过证据直接认定为通过。

自测流会把程序和工具在正常输出之外打印的内容一起推送过来，例如 jieba 的启动日志（`Building prefix dict ...`、`Loading model cost ...`）和 javac 的弃用提示（`Note: ... uses or overrides a deprecated API.`）。如果预期输出完整地出现在自测输出末尾、前面只是多了几行，这次自测不算代码失败，直接交给正式评测判定（代码题正式评测不影响成绩）；只因这类多余行被判失败的历史答案也会重新评测。预期结果之后多出来的输出仍算失败。2026-11-27 起；此前一份 jieba 词云关卡用正确代码连续卡住两次，HBase Java 关卡因 javac 提示多花了 5 次模型调用。

环境没启动不算代码错误：除了平台的“启动环境失败”，评测脚本自己输出“Django启动失败”加空日志，说明为关卡提供网页的 Django 服务没起来（2026-11-29 十三分钟内在四个“网页数据解析”关卡出现 8 次，时有时无，同一答案约 20 秒后就通过）。自测遇到时间隔 15 秒用同一份代码最多重试 2 次，正式评测重评 1 次；都记为结果未知，不算答案错误。以前因此被误记为失败的答案（包括正式通过过三次的答案）会重新排进题库候选。

关卡依赖的外部网页已经失效（HTTP 404/410），而且发起请求的是平台测试脚本或题目文件 Begin/End 区域外的固定代码时，普通答案都无法通过：运行以 `upstream_resource_gone` 结束，不再调用模型，页面显示“题目依赖的网页已经失效”。学生自己代码里的 404 仍按普通错误修复。2026-11-29 一份爬虫关卡请求的国防科技大学 2016 年分数线网页返回 404，多位同学因此白花了约 16 次模型调用。

这类关卡并非完全无解：测试脚本先导入学生文件、再自己请求网页，学生文件可以把 `urllib.request.urlopen` 换成返回同样数据的假网页。2026-11-30 有人用这个办法在官方页面通过了这关，答案经采集进入题库后，其他同学直接复用通过。是否让模型自动采用这种办法，尚未决定。

## 提交、评测和通过状态

正式评测请求包含保存响应提供的 `sec_key`、`resubmit`、`content_modified`，以及 `first:1`、环境 ID、`tab_type`、含 `commitID` 的 extras。保存失败则不启动 build。写请求不做自动重试，评测轮询次数/时间有界。

求解器有一个窄范围的环境恢复分支：普通单文件编辑器的正式评测已经完整结束、状态为 0、通过数量为 0，而且反馈只有精确的“启动环境失败，请稍后重试，如问题持续存在，请联系平台人员解决。”及平台编译失败占位测试行时，记录 `formal/unknown`，不把候选作为错误代码交给模型。保存与提交哈希均精确匹配当前候选、且原 `MaxEvaluations` 仍有额度时，等待后用同一候选重试正式评测一次；重试计入额度并在请求前保存检查点。再次启动失败则保留待核验。提交或轮询错误、真实编译诊断、不完整结果、哈希不符及终端任务都不走此分支，历史失败证据保持原样。

`game_build.status=1` 是本样本中的启动状态，不能由通用 API 层按“非零即失败”处理；本样本的 `res.success=false` 与 `res.code=0` 同时出现，也不能据前者直接判定失败。

轮询携带保存返回的执行密钥、build 返回的 port，以及 `time_out=false`、`resubmit`、`challenge_id`、`subject_id`、`homework_common_id`。观察到的顺序：

```text
running_code_status=1 → 304 未更新 → running_code_status=2
→ 最终 status=2 + test_sets[].result=true + sets_error_count=0
```

`running_code_status=2` 仍只是环境启动完成，不代表最终通过。最终响应提供 `last_compile_output`、预期/实际输出、编译状态、耗时和内存。第一关最终 `had_done=0`，第二关为 1，故该字段也不能用来判断单关是否通过。客户端仅对这两个已观察的执行接口采用业务状态解释，其他接口仍保留原有 API 错误处理。

线上故障记录曾出现 `game_status.json: API status 0`，说明通用 API 层过早拒绝该值；它本身没有证明该次评测已结束或属于编译错误。当前针对评测端点单独解析 `status=0`：仍处于 `running_code_status=1/2` 时继续轮询；否则仅在 `sets_error_count>0`，或某条测试明确 `result=false` / `compile_success=0` 时返回“已结束、未通过”，保留反馈供 solver 在原有尝试与费用预算内修复。裸 `status=0`、只有计数/元数据、只有编译输出而没有明确失败判定，都保留未知错误；不能靠放行状态码认定失败或通过。这些失败组合由本次本地合成契约测试覆盖，原始 HAR 只录到了上述成功评测序列。

成功仍需正的完整测试数量、对应每条结果均明确编译成功且通过，随后按精确关卡得分复核。隐藏测试输入/输出不影响这些结果元数据的核验；缺少结果详情或数量矛盾时不会直接判为通过。正式保存或 build 后结果未知，不自动重放写请求；已有只读复核仅在能够绑定原候选源码、正式评测证据及当前满分状态时恢复通过。

返回详情后，`challenge_settings[].passed_status` 从两项 0 变为两项 2，`passed_count` 从 0 变为 2，`evaluate_count` 从 0 变为 2。课堂关卡得分在 `game_score`；评测返回的 `grade` 不作为本题得分。`can_submit=false` 属作业层上下文，在本样本中不妨碍关卡 `game_build`。

老师可以把关卡分值设为 0（`challenge_score` 为 0）。这种关卡只要头歌记为通过（`passed_status=2`）就算完成：课程页计入完成数，课程任务跳过它，不再套用“得分等于正的满分”的规则；没通过时仍然要做。2026-11-30 一份“编程题实训-排序”6 关里有 3 关是 0 分，以前按满分规则永远不算完成，作业一直停在第 2 关，后面的关卡没做。

代码关卡正式评测全部通过、头歌也记为通过，但正的满分没有拿满时，这一关记为 `score_withheld`（页面显示“答案已通过评测，但头歌这关没给满分”），并记下实际得分，作业继续做后面的关卡，不停在这一关。选择题不变：部分得分不进入下一关。

用户自测后约等待 30 秒才点击提交；录制没有额外等待令牌或等待接口，不将这个操作间隔写成协议前提。`cost_time` 为页面计时上报，读取评测结果不依赖它。

## 验证与后续录制边界

当前只维护 Go 协议客户端，复用其签名及内存 CookieJar。单元/集成测试使用虚构上下文和本地 HTTP/WebSocket 服务。早期曾用独立 TypeScript HAR 工具验证录制；该工具已按用户要求删除，本文保留字段结论和录制证据。当前回归命令为 go test ./internal/educoder。

自测报告另保存成功解码的 stdout 帧数、解码输出字节数及是否见到 `ProcessFinished`，不额外保存连接参数或原始流。反馈中的空 stdout 显式写为 `actual_stdout:""`。结束标记本身不证明代码正确。

自测流只有结束标记、没有任何输出（也没有编译或退出状态），而公开样例有预期输出时，这次自测说明不了代码对错：记为 `unknown`，不算代码失败，也不交给模型修复，剩下的公开样例不再自测，直接用同一份代码正式评测，由正式评测判定（代码题正式评测不影响成绩）。2026-11-29 一份 C++ 作业（基于顺序表的图书信息管理）有 9 关对所有答案都这样，包括 6 份同学用来通过这几关的答案，以前每关都花光模型调用后停下。以前只因这种空自测被判失败的答案会重新评测，旧记录不改写。终端脚本不走这条规则。

有些关卡的程序会改动它读的数据文件，例如增加或删除一条记录。这些文件在这门实训的代码仓库里，自测和正式评测都在它上面运行：同一组样例自测时已经改过数据，几秒后的正式评测再跑就会失败。改动会一直留在仓库里，不会因为闲置而恢复（2026-12-15 查到一个账号前一天被改的数据第二天仍是改过的；v0.1.212 以为头歌闲置约一小时会恢复，这个判断是错的）。只有任务页的“重置代码仓库”能恢复：它把这门实训所有关卡的文件（代码和数据）还原成初始状态，不影响通关状态和成绩；课程自己也提示“评测不通过请重置代码仓库”。2026-12-14 一门课的“增加/删除植物信息”关卡就是这样：自测加入了迎春花，正式评测再加就输出“增加失败”，正确答案被判失败，还白白调用模型去“修复”。

重置代码仓库的接口取自原站任务页的编译代码（`p__tasks__index` 包）：`POST /api/myshixuns/{myshixun}/reset_repository.json`，请求体 `{challenge_id, homework_common_id}`。原站在两种情况下拒绝重置：顶层 `status:-5`（实训用在已交卷的考试里）和 `data.status:7` 带 `data.message`（作业设置了截止后禁止作答）；`Client.ResetRepository` 把这两种都当作失败。重置会改写编辑器里的代码文件，执行适配器重置后立即读回并绑定这些文件，下一次保存前的并发修改检查以它为准。

判定依据：正式评测失败的每一组都是公开样例，而且同一份代码自测时对这些样例的输出完全一致，那么变的是数据，不是代码。此后：

- 这次失败不算代码的错：记为结果未知，不上报云端题库。同一次运行接着重置代码仓库，再用同一份代码正式评测一次（还有评测次数时）。
- 这道题以后跳过自测，每次正式评测前先重置代码仓库，评测结果照常判定：通过就通过，失败就算代码的错、上报云端题库，同一次运行里接着请模型修改，修改后的代码评测前同样先重置。重置后的评测记录带 `repository_reset`。
- 重置失败（接口报错、作业截止等）时不评测、不调用模型，运行停下（状态 `workspace_changed`），提示学生可以在头歌这一关点“重置代码仓库”后再执行。
- 重置之后，如果失败的公开样例仍然是这份代码自测通过过的，说明重置没有把数据恢复：同样记为结果未知、不上报，运行停下（`workspace_changed`），不调用模型。
- 这类关卡里，没有先重置就评测失败的记录（包括 2026-12-15 以前所有的失败）都不算数：被它们判为失败的答案会重新评测，在重置后的评测判定之前一直如此。

正式评测满分通过过这道题的代码（本机的记录，或者云端题库确认过的答案）直接正式评测，不先自测，也就没有自测结果可以对照。它自己的通过记录是同样的证据：还没重置就评测失败，而且失败的每一组都是公开样例（这些组它都通过过），这次失败同样不算代码的错，记为结果未知、不上报，接着重置代码仓库，用同一份代码再评测一次。重置后仍然失败就照常判定（头歌的环境变了，以前对的代码也可能出错），上报云端并请模型修改。这条证据不会把这道题标成“以后每次先重置”：新账号的仓库没被改过，用不着重置；下次再遇到被改过的仓库，照样先评测，失败了再重置。2026-12-15 客户端用一个新账号做这门课的 21 关，云端确认过的答案每关仍先跑 2–3 次自测，自测占了 13.7 分钟里的一半多；增加、删除两关正是自测先改了数据，各多花一次评测和一次重置。

重置会把这门实训其他关卡编辑器里的代码也还原成初始代码；通关状态和成绩不受影响，原站的“加载上次通过的代码”可以找回。同一个实验的各关共用仓库里的文件，一关的程序改了数据，也可能影响另一关读到的数据（这门课的增加、删除两关都读写 `data_edit/plant.txt`）；只有本关自己运行时的失败能被识别。

此次可以验证题型分类、两关题干/文件、代码解码、普通保存、两次自测输出、提交前保存参数传递、两次 build、304/运行状态/最终结果和详情通过状态。没有生成答案。

该原始 HAR 未覆盖其他题型、完整目录树/`.h`/多文件、多环境、失败/编译错误/排队、实际非空 resubmit 的重新 build。本次线上另核验了 URL-safe 自测帧，并结合线上 `status=0` 错误迹象补充本地失败组合测试；这些合成响应、超时和异常测试不等于原始 HAR 或线上完整录到了相应失败分支。

## 平台繁忙时的拒绝与排队（2026-11-20 线上观察）

测试账号在平台资源紧张时段实测，并对照原站任务页编译代码（`p__tasks__index` 包）确认：

| 信号 | 含义 | 当前处理 |
| --- | --- | --- |
| `log_output` 返回 `status:0`、无 `data.wss_url`，`data.error_msg` 为“当前平台资源紧张…” | 平台未启动自测运行，代码没有执行 | `SelfTestRefusedError`：15/45 秒退避重试同一候选，仍未恢复记 `resource_unavailable`，作业延后该关 |
| `game_build` 返回 `status:-2` | 原站客户端遇到 -2 直接结束评测、不轮询 `game_status`，即评测未启动 | `EvaluationRefusedError`：正式验证记 `error`（非 `unknown`），运行记 `resource_unavailable`，作业延后该关 |
| `game_build` 响应 `data.data_list` 非空 | 账号同时开启的实验环境已满（原站弹出关闭环境列表） | **已处理（v0.1.145）**：先于状态码检查（与原站顺序一致），记 `EvaluationRefusedError{Kind:environment_quota}`，正式验证记 `error`，作业延后该关；不替用户关闭其他环境 |
| `game_build` 响应 `res.data.queueCode === 1` | 评测已受理但需排队：原站轮询 `GET /api/game_queues/get_rank.json`（参数 `tpi_id`=运行实例数字 ID、`homework_common_id`、`exercise_id`），`data.status` 为 1 时每 1.3 秒继续轮询并显示 `data.rank`，为 2 时开始评测，其他值视为未进行；取消为 `POST /api/game_queues/queue_evaluate_cancel.json {tpi_id}`，返回 `status:0` 为成功 | **已处理（v0.1.145，编程题）**：按原站节奏轮询；`status 2` 后进入原有 `game_status` 轮询；其他值不做推断，同样交给 `game_status` 观察真实结果；排队超过 15 分钟、任务被取消或连续 3 次读取失败时主动取消排队，取消确认则记“评测未启动”（`queue_canceled`，延后重试），取消未确认则记结果未知。图形题的 `game_build` 仍走原有等待逻辑 |

`-2` 之后平台关卡显示 `evaluate_count` 加 1、`passed_status=1`，但没有任何测试结果（`game.status=0`，测试结果为空），与“评测未启动”一致。原站的“评测”按钮流程是 `update_file(evaluate=1)` → `game_build`，并不要求先自测；当晚的 `-2` 与同一时段所有自测请求返回的“资源紧张”一致。

同日 11:10 白天复测：平台恢复后，对一个从未自测过的运行实例直接执行 `update_file(evaluate=1)` → `game_build`，结果如下：

- `game_build` 返回 `status:1`，`res.data` 包含 `msg`（评测完成）、`queueCode:0`、`waitNum:0`、`ableToCreate:1`、`costTime`；
- `game_status` 随后正常完成；
- 全程 9 秒。

这证实正式评测不依赖先自测，`-2` 来自平台资源拒绝。`waitNum`、`ableToCreate` 与 `queueCode` 同在 `res.data` 中，可作为后续实现排队处理时的字段依据。

## 选择题链路（独立题型）

头歌有时不给正确答案计分：2026-11-27 一份补交期的客观题，同一题目、同样的选项，11-07 时这组答案得了 25/25，这次提交只得 0/25，学生在官方页面手动提交同样是 0 分。头歌页面在这份作业上盖“截止后通关”章：4 关“已提交”、已通过数 4，每关 0.00。作业列表中的 `student_passed_time`（学生完成全部关卡的时间）晚于 `end_time`，就是截止后通关。这种作业里“已提交”且得分正好为 0 的关卡视为已完成（`ChallengeProgress.Settled`）：课程任务直接跳过，不再重做；页面计入完成数，并显示“截止后通关”。截止后通关但只得部分分的关卡仍会重试。只读采集仍要求满分，0 分的截止后通关不能证明答案正确。此时换答案也拿不到分，所以出现以下任一情况时，运行以 `score_withheld` 结束，不再调用模型：平台在 `choose_correct_num` 中判定全部正确却未满分；或平台不给出该计数，而首次提交的正是这组题目曾经满分的题库答案，结果得 0 分。用户端显示“答案已核对正确，但头歌这关没给分”。

随后对同一课程中的 `客观题测试-第5章树和二叉树` 实测确认：选择题不属于代码题的文件编辑协议。任务详情响应使用 `st=1`、`challenge.st=1`，并提供非空 `chooses` 数组；本次一关含 10 道题。每项包含 1-based `position`、`subject`、`question_type`、`category` 和 `challenge_question` 选项数组；选项保存 0-based `position` 与 `option_name`。`category=1` 表示单选，前端提交一个字母；其他已观察 category 使用排序去重后的多字母字符串。

选择题提交请求为：

```text
POST /api/tasks/:game/choose_build.json
query: homework_common_id（以及页面存在时的题目上下文参数）
body: {answer:["A", "BC", ...], challenge_id, subject_id, exercise_id,
       competition_entry_id, smart_plan_page_item_bank_id, ip}
```

响应包含 `choose_correct_num`、`challenge_chooses_count`、`test_sets`、`next_game` 和游戏状态字段。部分作业关闭公开正确数时，`choose_correct_num` 可能为空；客户端无论是否公开正确数都重新读取目标关卡进度，只有非负 `game_score` 与正的 `challenge_score` 精确相等才报告通过。JSON 数值 `13.3` 与字符串 `"13.30"` 均按原始十进制值比较，不经过 float64。公开正确数或题目总数若与满分证据矛盾，则仍保留未确认状态。`game_original_status=2` 和 `passed_status=2` 只是上下文，不能替代满分比较；部分得分不得进入下一关。它不调用 `update_file`、`log_output`、`game_build` 或代码 WebSocket。

模型使用单独的 objective prompt 和 `{kind:"objective",answers:[...]}` JSON 契约，选项题干与选项文本进入白名单快照。选择题题库候选和正式验证记录仍需单独扩展，不能把源码 `solution_files` 当作选择题答案。

排序候选 `ranked_answers` 的每一项在提示词里写明为 `{question_position, choices, confidence}`，不能有别的字段；模型写成别的形状被拒时，诊断记下第一项的字段名和 JSON 类型（不含任何值）。2026-11-29 起；此前两周有 6 次排序候选因形状不符被拒，每次白花约 3 分钟推理，且没有记录模型写成了什么样。

满分核验结果包含 `score`、`max_score`、`score_known`、`score_check` 和脱敏诊断。`full_score` 为已确认满分，`not_full_score` 为分值明确但非满分，`unconfirmed` 为分值缺失、读取失败或证据矛盾。JSON 模式保留报告，并与普通模式一样对未通过结果返回失败；输出 JSON 本身不等于答题通过。
