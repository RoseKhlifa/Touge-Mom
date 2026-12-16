import type { Homework, LocalAccount, LocalCloudState, ModelTestResult, ReleaseHistoryEntry } from '../../web/src/types';

/** beijing reads the wall clock the service runs on, whatever the computer says. */
export function beijing(now = new Date()): { month: string; day: string; weekday: string; hour: number } {
  const parts = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: 'numeric', day: 'numeric', weekday: 'long', hour: 'numeric', hour12: false }).formatToParts(now);
  const field = (type: string): string => parts.find(part => part.type === type)?.value || '';
  return { month: field('month'), day: field('day'), weekday: field('weekday'), hour: Number(field('hour')) || 0 };
}

/** 12月14日 星期一 */
export function todayLine(now = new Date()): string {
  const day = beijing(now);
  return day.month && day.day ? `${day.month}月${day.day}日 ${day.weekday}` : '';
}

/** The day a record belongs to: 今天, 昨天, or 12月12日, in Beijing time. */
export function dayOf(value: string | undefined, now = new Date()): string {
  const at = value ? Date.parse(value) : NaN;
  if (!Number.isFinite(at)) return '更早';
  const key = (date: Date): string => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit' }).format(date);
  const day = key(new Date(at));
  if (day === key(now)) return '今天';
  if (day === key(new Date(now.getTime() - 86_400_000))) return '昨天';
  const { month, day: date } = beijing(new Date(at));
  return `${month}月${date}日`;
}

/** 2026年12月15日, Beijing time; '' when unknown. */
export function dateOf(value?: string): string {
  const at = value ? Date.parse(value) : NaN;
  if (!Number.isFinite(at)) return '';
  const parts = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: 'numeric', day: 'numeric' }).formatToParts(new Date(at));
  const field = (type: string): string => parts.find(part => part.type === type)?.value || '';
  return `${field('year')}年${field('month')}月${field('day')}日`;
}

/** 2026年12月16日 from a history's 2026-12-16; '' when there is none. */
export function historyDate(date: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
  return match ? `${match[1]}年${Number(match[2])}月${Number(match[3])}日` : '';
}

/** Orders versions like 0.1.99 < 0.1.220: negative when a is older than b. */
export function compareVersions(a: string, b: string): number {
  const left = a.split('.').map(Number), right = b.split('.').map(Number);
  for (let i = 0; i < Math.max(left.length, right.length); i++) {
    const diff = (left[i] || 0) - (right[i] || 0);
    if (diff) return diff;
  }
  return 0;
}

/**
 * The versions the window lists, newest first: those an update brings after
 * the running one, then the history built into the program, each once.
 */
export function mergeHistory(current: string, builtIn: ReleaseHistoryEntry[], newer: ReleaseHistoryEntry[]): ReleaseHistoryEntry[] {
  const seen = new Set<string>(), out: ReleaseHistoryEntry[] = [];
  for (const entry of [...newer.filter(item => !current || compareVersions(item.version, current) > 0), ...builtIn]) {
    if (seen.has(entry.version)) continue;
    seen.add(entry.version);
    out.push(entry);
  }
  return out.sort((a, b) => compareVersions(b.version, a.version));
}

/** 12月15日 09:30:12, Beijing time, for a single call of the model; '' when unknown. */
export function stampOf(value?: string): string {
  const at = value ? Date.parse(value) : NaN;
  if (!Number.isFinite(at)) return '';
  const parts = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }).formatToParts(new Date(at));
  const field = (type: string): string => parts.find(part => part.type === type)?.value || '';
  return `${field('month')}月${field('day')}日 ${field('hour')}:${field('minute')}:${field('second')}`;
}

/** When something went on, Beijing time: 今天 09:30–09:42, or 12月14日 23:50 – 12月15日 00:10. */
export function timeSpan(first?: string, last?: string, now = new Date()): string {
  const start = clockOf(first);
  if (!start) return '';
  const from = `${dayOf(first, now)} ${start}`, end = clockOf(last);
  if (!end || (dayOf(last, now) === dayOf(first, now) && end === start)) return from;
  return dayOf(last, now) === dayOf(first, now) ? `${from}–${end}` : `${from} – ${dayOf(last, now)} ${end}`;
}

/** A count of tokens with thousands marked: 12,345. */
export function tokens(count: number): string {
  return Math.max(0, Math.round(count)).toLocaleString('en-US');
}

/** Whether a model service address is DeepSeek's own, where the model may be left to choose itself. */
export function deepSeekAddress(baseUrl: string): boolean {
  return /^(https:\/\/api\.deepseek\.com\/?)?$/i.test(baseUrl.trim());
}

/** A download's size: 29.0 MB. */
export function megabytes(bytes: number): string {
  return `${(Math.max(0, bytes) / 1048576).toFixed(1)} MB`;
}

/** 16:03, Beijing time. */
export function clockOf(value?: string): string {
  const at = value ? Date.parse(value) : NaN;
  if (!Number.isFinite(at)) return '';
  return new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hour12: false }).format(new Date(at));
}

/** A running time as a stopwatch shows it: 4:39, or 1:02:05 past an hour. */
export function stopwatch(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const hours = Math.floor(total / 3600), minutes = Math.floor(total % 3600 / 60), rest = total % 60;
  const two = (value: number): string => String(value).padStart(2, '0');
  return hours ? `${hours}:${two(minutes)}:${two(rest)}` : `${minutes}:${two(rest)}`;
}

/** Seconds from a recorded moment until now (or until end). */
export function secondsSince(from?: string, end = Date.now()): number {
  const at = from ? Date.parse(from) : NaN;
  return Number.isFinite(at) ? Math.max(0, (end - at) / 1000) : 0;
}

/** The model service's name from its address: DeepSeek unless it is another. */
export function providerName(baseUrl: string): string {
  const address = baseUrl.trim();
  if (!address) return 'DeepSeek';
  try {
    const host = new URL(address).hostname.replace(/^api\./, '');
    return /deepseek/i.test(host) ? 'DeepSeek' : host;
  } catch {
    return '自定义接口';
  }
}

/** The balance the last test read, as 18.40 元; empty when there is none. */
export function balanceText(result: ModelTestResult | null): string {
  if (!result?.ok || !result.balances.length) return '';
  return result.balances.map(item => `${item.total} ${item.currency === 'CNY' ? '元' : item.currency}`).join('、');
}

/**
 * The shared answer bank's state: a word for the status bar, a title for the
 * settings card and what it means for the work.
 */
export function cloudState(cloud: LocalCloudState): { word: string; title: string; detail: string; warn: boolean } {
  if (!cloud.enabled) return { word: '没有接入', title: '没有接入', detail: '这个版本没有配云端题库，每一关都用模型做', warn: true };
  if (cloud.tooOld) return { word: '需要更新', title: '这个版本需要更新', detail: `云端题库不再为这个版本服务，也开始不了新的任务；请更新到 ${cloud.minimumVersion || '最新版本'}`, warn: true };
  if (!cloud.reachable) return { word: '连不上', title: '暂时连不上', detail: '每一关会直接用模型做，连上以后自动恢复', warn: true };
  return { word: '正常', title: '连接正常', detail: '每一关先查这里，有答案的直接用，不花模型的钱', warn: false };
}

/** A classroom deadline as Beijing wall time; undated work has none. */
export function deadlineAt(homework: Pick<Homework, 'deadline'>): number {
  const raw = homework.deadline?.trim() ?? '';
  if (!raw) return NaN;
  const explicit = /^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(?::\d{2})?$/.test(raw) ? `${raw.replace(' ', 'T')}+08:00` : raw;
  return Date.parse(explicit);
}

export function pastDeadline(homework: Homework, now = Date.now()): boolean {
  if (/已截止|已结束|closed|expired/i.test(homework.status)) return true;
  const at = deadlineAt(homework);
  return Number.isFinite(at) && at <= now;
}

/** Every required level of an assignment is passed. */
export function homeworkComplete(homework: Homework): boolean {
  return Boolean(homework.requiredProgressKnown && homework.requiredChallengeCount !== undefined
    && (homework.finishedRequiredChallengeCount ?? 0) >= homework.requiredChallengeCount);
}

/** A course name short enough for the tag in front of an assignment. */
export function shortName(name: string): string {
  const plain = name.replace(/[（(【[].*?[）)】\]]/g, '').trim() || name;
  return [...plain].length > 6 ? `${[...plain].slice(0, 6).join('')}…` : plain;
}

/** The first character of a name, for the round badge beside it. */
export function initial(name: string): string {
  return [...name.trim()][0] ?? '我';
}

/**
 * accountLine is what the account lists show under a name: what the student
 * types to sign in, a phone number mostly, never Educoder's own login, which
 * nobody types. An account known only by WeChat scan says so.
 */
export function accountLine(account: LocalAccount): string {
  return account.account || (account.way === 'wechat' ? '微信扫码登录' : '');
}
