// What the desktop client (ui/) says about its own settings: updates, money,
// the model test and the spending log. The hosted web version has no
// /api/local endpoints and shows none of it.
import type { LocalSpending, LocalUpdate, ModelTestResult, QuestionSpending } from './types.js';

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
  if (s.monthSpentFen >= s.monthLimitFen) return { text: `${spent}，已到每月上限 ${yuan(s.monthLimitFen)} 元：要请 AI 做的关会停下，下个月或调高上限以后接着做。`, warn: true };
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
