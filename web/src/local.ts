// The desktop client's own screens: the settings page, the first-run notice
// and the reminder to add a model key. The hosted web version never shows
// them; it has no /api/local endpoints.
import type { LocalModel, LocalSettings, LocalSpending, LocalUpdate, ModelTestResult, QuestionSpending } from './types.js';
import { escapeHtml as e, icon } from './ui.js';

/** The client serves its page from this computer; touge.mom never does. */
export function isLocalHost(hostname: string): boolean {
  const host = hostname.toLowerCase();
  return host === '127.0.0.1' || host === 'localhost' || host === '[::1]' || host === '::1' || host.endsWith('.localhost');
}

export interface LocalSettingsUi { saving: boolean; testing: boolean; test: ModelTestResult | null; error: string; limitError: string; restarting: boolean; models: string[]; serviceError: string }

/** Every release, for a version this program cannot install itself. */
export const releasesPage = 'https://github.com/RoseKhlifa/Touge-Mom/releases';

/** One line about updates for the settings page. */
export function updateText(u: LocalUpdate): { text: string; warn: boolean } {
  const percent = u.total > 0 ? `：${Math.min(100, Math.floor(u.written * 100 / u.total))}%` : '';
  switch (u.state) {
    case 'off': return { text: '这个版本不会自动更新，新版本请到发布页下载。', warn: false };
    case 'idle': return { text: '还没有检查过更新。', warn: false };
    case 'checking': return { text: '正在检查更新……', warn: false };
    case 'up_to_date': return { text: '已经是最新版本。', warn: false };
    case 'available': return { text: `有新版本 ${u.version}，可以下载更新。`, warn: false };
    case 'downloading': return { text: `正在下载新版本 ${u.version}${percent}`, warn: false };
    case 'ready': return { text: `新版本 ${u.version} 已经下载好，重启一下就能用。`, warn: false };
    case 'manual': return { text: `有新版本 ${u.version}，但这里没法自动更新：${u.reason}。`, warn: true };
    case 'error': return { text: `${u.reason || '更新出了问题，稍后会自动再试'}。`, warn: true };
  }
}

/** The release notes, as written, for a version not yet installed. */
function renderReleaseNotes(u: LocalUpdate): string {
  const notes = u.notes.trim();
  return notes ? `<details class="local-release-notes"><summary>${e(u.version)} 更新了什么</summary><div>${e(notes)}</div></details>` : '';
}

function renderUpdateCard(s: LocalSettings, ui: LocalSettingsUi): string {
  const u = s.update;
  if (!u) return `<section class="card local-settings"><h2>关于</h2><p class="subtext">版本 ${e(s.version)} · 数据保存在 ${e(s.dataDir)}</p></section>`;
  const line = updateText(u);
  const busy = u.state === 'checking' || u.state === 'downloading' || ui.restarting;
  const page = u.releasePage || releasesPage;
  const actions = [
    u.state === 'ready' ? `<button class="btn red" type="button" data-action="update-apply" ${ui.restarting ? 'disabled' : ''}>${ui.restarting ? '正在重启…' : '重启并更新'}</button>` : '',
    u.state === 'available' || (u.state === 'error' && u.stage === 'download') ? '<button class="btn red" type="button" data-action="update-download">下载更新</button>' : '',
    u.state !== 'off' ? `<button class="btn" type="button" data-action="update-check" ${busy ? 'disabled' : ''}>检查更新</button>` : '',
    u.state === 'manual' || u.state === 'off' || u.state === 'error' ? `<a class="btn ghost" href="${e(page)}" target="_blank" rel="noopener">打开发布页</a>` : '',
  ].join('');
  const auto = u.state === 'off' ? '' : `<label class="local-check"><input type="checkbox" id="local-auto-update" data-action="local-auto-update" ${s.autoUpdate ? 'checked' : ''} ${ui.saving ? 'disabled' : ''}><span>自动检查更新</span></label>
    <p class="subtext">打开程序时检查一次，之后每小时一次。下载好以后点“重启并更新”才会安装，正在做的作业会在重启后接着做。安装前会核对发布签名，对不上的不会安装。</p>`;
  return `<section class="card local-settings" aria-labelledby="local-update-title">
    <h2 id="local-update-title">版本和更新</h2>
    <p>当前版本 ${e(u.current || s.version)}。</p>
    <p class="local-note ${line.warn ? 'warn' : 'ok'}" role="status">${e(line.text)}</p>
    ${u.state === 'available' || u.state === 'ready' || u.state === 'manual' ? renderReleaseNotes(u) : ''}
    <div class="local-actions">${actions}</div>
    ${auto}
    <p class="subtext">数据保存在 ${e(s.dataDir)}</p>
  </section>`;
}

/** What the notice above the work tracks: a restart under way, the version put off with 稍后, and whether the last restart's result was read. */
export interface UpdateNoteUi { restarting: boolean; later: string; resultSeen: boolean }

/**
 * The notice above the work: an update downloaded and waiting for a restart,
 * one that must be installed by hand, or how the last restart into an update
 * went. Empty when there is nothing to say.
 */
export function renderUpdateNote(u: LocalUpdate, busy: boolean, ui: UpdateNoteUi): string {
  const note = (text: string, buttons: string): string => `<div class="sticky-note local-update-note" role="status">${icon('bang')}<div>${text}</div>${buttons ? `<div class="local-update-actions">${buttons}</div>` : ''}</div>`;
  const later = (show: boolean): string => show ? '<button class="btn ghost sm" type="button" data-action="update-later">稍后</button>' : '';
  const page = (href: string): string => `<a class="btn ghost sm" href="${e(href || releasesPage)}" target="_blank" rel="noopener">打开发布页</a>`;
  if (ui.restarting) return note('正在重启到新版本……', '');
  if (u.result && !ui.resultSeen) {
    const seen = '<button class="btn sm" type="button" data-action="update-result-seen">知道了</button>';
    return u.result.ok
      ? note(`已经更新到 <b>${e(u.result.version)}</b>。`, seen)
      : note(`更新到 ${e(u.result.version)} 没有成功，还在用 ${e(u.result.from)}。可以到发布页下载安装包手动更新。`, page(releasesPage) + seen);
  }
  const stale = u.required ? '这个版本太旧了，需要更新后才能继续用。' : '';
  const shown = u.required || ui.later !== u.version;
  if (u.state === 'ready' && shown) {
    return note(`${stale}头歌妈妈 <b>${e(u.version)}</b> 已经下载好，重启一下就能用${busy ? '；正在做的作业会在重启后接着做' : ''}。`,
      `<button class="btn red sm" type="button" data-action="update-apply">重启并更新</button>${later(!u.required)}`);
  }
  if (u.state === 'manual' && shown) {
    return note(`${stale}头歌妈妈有新版本 <b>${e(u.version)}</b>，这里没法自动更新：${e(u.reason)}。`, page(u.releasePage) + later(!u.required));
  }
  if (u.state === 'downloading' && u.required) return note(`${stale}正在下载新版本 ${e(u.version)}……`, '');
  return '';
}

/** yuan writes an amount in fen as yuan: whole yuan plainly, else to the fen. */
export function yuan(fen: number): string {
  return fen % 100 === 0 ? String(fen / 100) : (fen / 100).toFixed(2);
}

/**
 * liText writes an amount in li (0.001 yuan) as yuan: to the fen when it is
 * whole fen, else to the li, which single calls of the model often come to.
 */
export function liText(li: number): string {
  return li % 10 === 0 ? yuan(li / 10) : (li / 1000).toFixed(3);
}

/** limitValue is a limit as its input shows it: empty for no limit. */
export function limitValue(fen: number): string {
  return fen > 0 ? yuan(fen) : '';
}

/**
 * parseYuan reads a limit typed in yuan and returns it in fen: empty is no
 * limit (0), otherwise 0 to 10000 yuan with at most two decimals. It returns
 * null for anything else.
 */
export function parseYuan(raw: string): number | null {
  const text = raw.trim().replace(/元$/, '').trim();
  if (text === '') return 0;
  const match = /^(\d{1,5})(?:\.(\d{1,2}))?$/.exec(text);
  if (!match) return null;
  const fen = Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0'));
  return fen <= 1_000_000 ? fen : null;
}

/** One line about this month's spending for the settings page. */
export function spendingText(s: LocalSpending): { text: string; warn: boolean } {
  if (s.monthSpentFen === null) return { text: '暂时读不到本月的花费。', warn: false };
  const spent = `本月已花约 ${yuan(s.monthSpentFen)} 元`;
  if (s.monthLimitFen <= 0) return { text: `${spent}，每月不设上限。`, warn: false };
  if (s.monthSpentFen >= s.monthLimitFen) return { text: `${spent}，已到每月上限 ${yuan(s.monthLimitFen)} 元：需要模型的关卡会停下，下个月或调高上限后恢复。`, warn: true };
  return { text: `${spent}，每月上限 ${yuan(s.monthLimitFen)} 元。`, warn: false };
}

export function modelTestText(result: ModelTestResult): string {
  if (result.ok && result.listed) {
    return result.missing ? `连上了，但这个服务列出的 ${result.models} 个模型里没有你选的模型：检查模型名` : '连接正常，这个服务有你选的模型';
  }
  if (result.ok) {
    const money = result.balances.map(item => `${item.total} ${item.currency === 'CNY' ? '元' : item.currency}`).join('、');
    return money ? `连接正常，账户余额 ${money}` : '连接正常';
  }
  switch (result.error) {
    case 'not_configured': return '还没有填写 API key';
    case 'model_required': return '还没选模型：在“模型服务”里点“更改…”选一个';
    case 'unauthorized': return result.listed ? 'API key 无效：检查 key 是不是这个服务的、有没有复制完整' : 'API key 无效：请检查是否复制完整，或在模型平台重新创建一个';
    case 'payment_required': return '账户余额不足：请到模型平台充值';
    case 'unsupported': return result.listed ? '这个服务没有模型列表，没法验证 key，但不影响使用' : '这个接口地址不支持查询余额，无法验证 key，但不影响使用';
    default: return '连接不上模型服务：请检查网络后再试';
  }
}

/** The model the client asks for: DeepSeek's own choice, or the one chosen. */
export function modelChoiceText(model: LocalModel): string {
  return model.model || '自动：按题目难度选 DeepSeek 的模型';
}

/**
 * questionName names a question of the spending log: a title, and a line
 * saying which homework and level or exam paper it is.
 */
export function questionName(q: QuestionSpending): { title: string; where: string } {
  if (q.kind === 'level') {
    const level = q.position > 0 ? `第 ${q.position} 关` : '';
    return { title: q.title || level || '没记下名字的一关', where: (q.homework ? `《${q.homework}》` : '') + (q.title ? level : '') };
  }
  if (q.kind === 'exercise') return { title: q.title || '没记下名字的试卷', where: '考试' };
  return { title: '没记下是哪道题', where: '较早版本记的花费' };
}

/** One line about the shared answer bank for the settings page. */
export function cloudStateText(s: LocalSettings): { text: string; warn: boolean } {
  const c = s.cloud;
  if (!c.enabled) return { text: '这个客户端没有连接云端题库，每一关都用模型做。', warn: true };
  if (c.tooOld) return { text: `这个版本的客户端太旧，云端题库已不再为它服务，也不能开始新的任务：请更新到 ${c.minimumVersion || '最新版本'}。`, warn: true };
  if (!c.reachable) return { text: '现在连不上云端题库：每一关会直接用模型做，连上后自动恢复。', warn: true };
  const waiting = s.uploadAnswers && c.pending > 0 ? `，还有 ${c.pending} 份结果等待分享` : '';
  return { text: `云端题库连接正常${waiting}。`, warn: false };
}

export function renderLocalSettings(s: LocalSettings, ui: LocalSettingsUi): string {
  const model = s.model, cloud = cloudStateText(s), spending = spendingText(s.spending);
  const status = model.configured
    ? `<span class="state done">${icon('tick')}已填写 ${e(model.keyHint)}</span>`
    : `<span class="state run">${icon('bang')}还没有填写</span>`;
  const store = s.secretStore === 'memory'
    ? '<p class="local-note warn" role="note">这台电脑没有可用的系统钥匙串，key 只在本次运行期间有效，关闭后需要重新填写。</p>'
    : '<p class="subtext">key 保存在系统钥匙串里，不会发送给头歌妈妈的服务器。</p>';
  return `<section class="page-head local-settings-head"><h1>设置</h1><p class="subtext">这些设置只保存在这台电脑上。</p></section>
  <section class="card local-settings" aria-labelledby="local-model-title">
    <h2 id="local-model-title">模型 API key</h2>
    <p>云端题库里没有答案的关卡要调用大模型来做，费用从你自己的 key 里扣。推荐 DeepSeek：在 platform.deepseek.com 注册并充值，创建 API key 后粘贴到下面。</p>
    <p class="subtext">当前：${status}</p>
    ${store}
    <div class="local-field"><input id="local-api-key" type="password" autocomplete="off" spellcheck="false" placeholder="sk-…" aria-label="API key"><button class="btn red" type="button" data-action="local-save-key" ${ui.saving ? 'disabled' : ''}>保存</button></div>
    <div class="local-actions"><button class="btn" type="button" data-action="local-test-model" ${!model.configured || ui.testing ? 'disabled' : ''}>${ui.testing ? '正在测试…' : '测试连接'}</button>${model.configured ? `<button class="btn ghost" type="button" data-action="local-clear-key" ${ui.saving ? 'disabled' : ''}>清除 key</button>` : ''}</div>
    ${ui.test ? `<p class="local-note ${ui.test.ok ? 'ok' : 'warn'}" role="status">${e(modelTestText(ui.test))}</p>` : ''}
    ${ui.error ? `<p class="local-note warn" role="alert">${e(ui.error)}</p>` : ''}
  </section>
  <section class="card local-settings" aria-labelledby="local-spend-title">
    <h2 id="local-spend-title">花费上限</h2>
    <p>只管调用模型的花费，云端题库有答案的关卡不花钱。一道题花到上限还没做出来，就先放下，接着做别的题；本月花到上限，需要模型的关卡都会停下。</p>
    <p class="local-note ${spending.warn ? 'warn' : 'ok'}" role="status">${e(spending.text)}</p>
    <div class="local-limits">
      <label class="local-limit"><span>每道题最多花</span><input id="local-question-limit" type="text" inputmode="decimal" autocomplete="off" spellcheck="false" value="${e(limitValue(s.spending.questionLimitFen))}" placeholder="不限"><span>元</span></label>
      <label class="local-limit"><span>每月最多花</span><input id="local-month-limit" type="text" inputmode="decimal" autocomplete="off" spellcheck="false" value="${e(limitValue(s.spending.monthLimitFen))}" placeholder="不限"><span>元</span></label>
      <button class="btn" type="button" data-action="local-save-limits" ${ui.saving ? 'disabled' : ''}>保存</button>
    </div>
    <p class="subtext">空着表示不限。金额是按用量估算的，实际扣多少以模型平台的账单为准。</p>
    ${ui.limitError ? `<p class="local-note warn" role="alert">${e(ui.limitError)}</p>` : ''}
  </section>
  <section class="card local-settings" aria-labelledby="local-login-title">
    <h2 id="local-login-title">登录</h2>
    <p class="subtext">${s.secretStore === 'memory'
      ? '这台电脑没有可用的系统钥匙串，记不住登录，每次打开都要重新登录。'
      : '登录以后，下次打开会自动登录；点右上角的退出登录，下次就要重新登录。'}</p>
  </section>
  <section class="card local-settings" aria-labelledby="local-share-title">
    <h2 id="local-share-title">云端题库</h2>
    <p class="local-note ${cloud.warn ? 'warn' : 'ok'}" role="status">${e(cloud.text)}</p>
    <p class="subtext">每一关先查云端题库，有答案的直接用，不花模型费用。</p>
    <label class="local-check"><input type="checkbox" id="local-upload" data-action="local-upload" ${s.uploadAnswers ? 'checked' : ''} ${ui.saving ? 'disabled' : ''}><span>把正式评测的结果匿名分享到云端题库</span></label>
    <p class="subtext">只分享题目、答案和评测结果，不含账号、姓名和课堂信息；代码里出现你的姓名或登录名时不分享。关掉以后仍然可以查云端题库。</p>
  </section>
  <details class="card local-settings" ${model.baseUrl || model.model ? 'open' : ''}>
    <summary>高级：模型服务</summary>
    <p class="subtext">默认使用 DeepSeek，按题目难度自动选模型。用其他兼容 OpenAI 接口的服务时，填它的地址（一般以 /v1 结尾），先在上面保存这个服务的 key，再获取模型、选一个；地址留空恢复 DeepSeek。</p>
    <div class="local-field"><input id="local-base-url" type="url" spellcheck="false" value="${e(model.baseUrl)}" placeholder="https://api.deepseek.com" aria-label="模型接口地址"><button class="btn" type="button" data-action="local-list-models" ${ui.saving ? 'disabled' : ''}>获取模型</button></div>
    <div class="local-field"><input id="local-model" type="text" spellcheck="false" autocomplete="off" list="local-model-list" value="${e(model.model)}" placeholder="空着：自动选 DeepSeek 的模型" aria-label="模型"><datalist id="local-model-list">${ui.models.map(name => `<option value="${e(name)}"></option>`).join('')}</datalist></div>
    ${ui.models.length ? `<p class="subtext">这个服务有 ${ui.models.length} 个模型，点上面的输入框可以选。</p>` : ''}
    <div class="local-limits">
      <label class="local-limit"><span>输入每百万 token</span><input id="local-model-input" type="text" inputmode="decimal" autocomplete="off" spellcheck="false" value="${e(model.priced ? yuan(model.inputFen) : '')}" placeholder="10"><span>元</span></label>
      <label class="local-limit"><span>输出每百万 token</span><input id="local-model-output" type="text" inputmode="decimal" autocomplete="off" spellcheck="false" value="${e(model.priced ? yuan(model.outputFen) : '')}" placeholder="30"><span>元</span></label>
      <button class="btn" type="button" data-action="local-save-model" ${ui.saving ? 'disabled' : ''}>保存</button>
    </div>
    <p class="subtext">价格只对 DeepSeek 以外的模型有用，用来估算花费、执行上限；空着按输入 10 元、输出 30 元算。</p>
    ${ui.serviceError ? `<p class="local-note warn" role="alert">${e(ui.serviceError)}</p>` : ''}
  </details>
  ${renderUpdateCard(s, ui)}`;
}

export function renderFirstRun(title = '欢迎使用头歌妈妈'): string {
  return `<h2 id="modal-title">${e(title)}</h2>
  <ul class="local-first-run">
    <li>你的头歌登录状态和模型 API key 只保存在这台电脑上（密码不保存），不会发送给头歌妈妈的服务器。下次打开会自动登录，可以在“设置”里关闭。</li>
    <li>每一关先查云端题库，有答案的直接完成；没有的，用你自己的 API key 调用大模型来做。</li>
    <li>正式评测的结果默认匿名分享到云端题库（只含题目、答案和评测结果），可以在“设置”里关闭。</li>
    <li>本项目与头歌平台没有关联，使用前请了解你所在学校和平台的规定。</li>
  </ul>
  <div class="dialog-actions"><button class="btn red" type="button" data-action="modal-confirm">我知道了</button></div>`;
}

export function renderKeyMissingNote(): string {
  return `<div class="sticky-note local-key-note" role="note">${icon('bang')}<div>还没有填写模型 API key：云端题库里有答案的关会照常完成，其余的会停下等你填写。</div><button class="btn sm" type="button" data-nav="settings">去设置</button></div>`;
}
