import type { AutoRetry } from './types.js';

// The progress vocabulary the desktop client (ui/) and the hosted website
// share: the step a level is on, a plain line for every reason a run gives,
// and the state a status shows as. How a page draws a task, and what it says
// about a cause the run could not name, is its own: the website's in
// hosted-progress.ts, the client's in ui/src/work.ts.

export type { AutoRetry, ProgressItem } from './types.js';

export type ProgressStatus = 'waiting' | 'processing' | 'completed' | 'support';

// stageLabels name the step a level is on right now. Keys are the execution
// phases the server already reports; an unknown phase shows no step at all
// rather than leaking an internal name.
export const stageLabels: Record<string, string> = {
  queued: '排队中', starting: '准备执行', preparing: '准备执行', preflight: '核对关卡清单',
  initializing: '准备关卡', loading: '读取题目', loading_resources: '读取题目图片',
  bank_lookup: '查询题库答案', bank_saved: '保存已验证答案',
  generating: '生成答案', answering: '生成答案', solving: '生成答案', repairing: '按反馈修复答案',
  validating: '校验答案格式', saving: '保存代码',
  selftesting: '公开自测', selftest: '公开自测', environment_retry: '重试自测环境',
  resetting: '重置代码仓库', submitting: '正式提交', evaluating: '正式评测', polling: '读取评测结果',
  verifying: '核验成绩', verified: '已核验成绩', reconciling: '核对提交结果',
  service_pending: '这关先放下，接着做后面的', running: '正在处理', processing: '正在处理',
  completed: '处理结束', failed: '处理结束', canceled: '已停止', working: '正在处理',
};

// progressReasons explain a non-pass in plain language. Keys are the consumer
// vocabulary the server publishes: a small closed set of categories, never an
// internal execution code. Each line says what happened, not what we feel.
// service_followup is a cause the run could not name; the hosted website
// words it its own way (hosted-progress.ts).
export const progressReasons: Record<string, string> = {
  service_followup: '出错停下了，可以直接重试；还不行请到 GitHub 反馈',
  already_passed: '之前已满分',
  no_required_levels: '没有必做关卡',
  deadline_passed: '已截止，不再处理',
  platform_busy: '头歌评测资源紧张，评测没能开始',
  platform_unavailable: '头歌暂时读不到内容',
  retry_later: '这次结果没有确认，可以直接重试',
  answer_unavailable: '没能生成通过的答案',
  question_conflict: '题目要求和公开样例矛盾，等课程方核对',
  score_withheld: '答案已通过评测，但头歌这关没给满分（例如补交期不计分）',
  resource_gone: '题目依赖的网页已经失效，普通答案过不了这关，需要老师处理',
  workspace_changed: '这关的程序会改动数据文件，这次没能在原样的数据上评测；可以直接重试，会先重置代码仓库',
  model_key_required: '题库里没有这关的答案，设置好模型以后才能做',
  unsupported: '这部分暂不支持自动完成',
  image_unavailable: '题目里的图片没下载下来，没法看图作答，这关先停下了；可以直接重试',
  image_unsupported: '题目里的图片读不了（存放的地方或格式不支持），没法看图作答，这关先跳过了',
  environment_limit: '头歌同时开着的图形实验环境到了上限，先关掉别处开着的图形实验，再重试',
  level_mismatch: '这关在头歌上的信息和作业的关卡清单对不上，为了不把答案交错地方，先跳过了；可以直接重试',
  exam_locked: '考试被锁定了，要先在头歌解锁',
  not_started: '考试还没开始',
  paper_changed: '试卷和刚才读到的不一样了（可能老师改了题），可以直接重试',
  unanswered: '试卷里还有题没作答（比如编程题），为了不丢分没有交卷',
  storage_failed: '做题记录没能保存下来，这关先停下了；可以直接重试',
  not_reached: '这次还没做到这关',
  quota_reached: '这次做到了上限，剩下的可以直接重试',
  spend_limit_question: '这道题的模型花费到了你设的每题上限，先放下了；在设置里调高每题上限，再执行一次会接着做',
  spend_limit_task: '这次任务的模型花费到了你设的上限；再执行一次会接着做，也可以在设置里调高上限',
  spend_limit_month: '本月的模型花费到了你设的上限；在设置里调高上限，或者下个月再执行，会接着做',
  paused_cooldown: '上次失败后没有新进展，已暂停重试',
  stopped: '已经停下，做好的关都保留着',
  interrupted: '做到一半被打断了，可以直接重试',
};

// Retired categories that stored records can still carry. They are read as the
// category that replaced them, so an old row never falls back to a vaguer line.
const retiredReasons: Record<string, string> = { needs_review: 'retry_later', recovery_recheck_required: 'retry_later' };

/** canonicalReason normalizes a stored code and resolves a retired category. */
export function canonicalReason(reason?: string): string {
  const code = String(reason ?? '').trim().toLowerCase();
  return retiredReasons[code] ?? code;
}

const statusTone: Record<string, ProgressStatus> = {
  completed: 'completed', passed: 'completed', skipped: 'completed',
  processing: 'processing', running: 'processing',
  waiting: 'waiting', planned: 'waiting', pending: 'waiting',
};

export const progressTone = (status?: string): ProgressStatus => statusTone[String(status ?? '')] ?? 'support';

/**
 * settledTone keeps a stopped job honest: once the job is no longer active,
 * anything it had not finished is work that still needs attention, never work
 * that is still in progress.
 */
export function settledTone(status: string | undefined, active: boolean): ProgressStatus {
  const tone = progressTone(status);
  return active || tone === 'completed' ? tone : 'support';
}

export function stageLabel(stage?: string): string {
  const key = String(stage ?? '').trim();
  return key ? stageLabels[key] ?? '' : '';
}

/** knownReasonText is a category's own line: '' for none and for a code the page does not know. */
export function knownReasonText(reason?: string): string {
  const code = canonicalReason(reason);
  return code ? progressReasons[code] ?? '' : '';
}

export function clockTime(value?: string): string {
  if (!value) return '';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleTimeString('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hour12: false });
}

// autoRetryText renders a scheduled automatic retry. The server validates the
// schedule, so a missing or unparseable time simply shows nothing.
export function autoRetryText(value?: AutoRetry | null): string {
  if (!value || typeof value !== 'object') return '';
  const at = clockTime(value.next_at);
  if (!at) return '';
  const attempt = Number(value.attempt), max = Number(value.max);
  const round = Number.isSafeInteger(attempt) && attempt > 0 && Number.isSafeInteger(max) && max > 0 ? `（第 ${attempt} 次，共 ${max} 次）` : '';
  return `将于 ${at} 自动重试${round}`;
}
