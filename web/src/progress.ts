import { escapeHtml as e, icon } from './ui.js';
import type { AutoRetry, ProgressItem } from './types.js';

// Shared progress vocabulary and renderer. The consumer and operator pages use
// the same component so a job looks the same on both sides, with only the
// operator view falling back to the raw reason code when a label is missing.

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
export const progressReasons: Record<string, string> = {
  service_followup: '这部分要人工核对，我们在跟进',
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
  workspace_changed: '这关的程序会改动头歌代码仓库里的数据文件，这次没能在恢复原样的数据上评测；可以直接重试，会先自动重置代码仓库，也可以先在头歌这一关点“重置代码仓库”',
  model_key_required: '题库里没有这关的答案，需要在设置里填写 API key 后才能做',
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
  quota_reached: '到了本次处理上限，剩下的可以再执行',
  spend_limit_question: '这道题的模型花费到了你设的每题上限，先放下了；在设置里调高每题上限，再执行一次会接着做',
  spend_limit_task: '这次任务的模型花费到了你设的上限；再执行一次会接着做，也可以在设置里调高上限',
  spend_limit_month: '本月的模型花费到了你设的上限；在设置里调高上限，或者下个月再执行，会接着做',
  paused_cooldown: '上次失败后没有新进展，已暂停重试',
  stopped: '已按请求停止，做好的保留',
  interrupted: '处理被中断，可以直接重试',
};

// Retired categories that stored records can still carry. They are read as the
// category that replaced them, so an old row never falls back to a vaguer line.
const retiredReasons: Record<string, string> = { needs_review: 'retry_later', recovery_recheck_required: 'retry_later' };
/** canonicalReason normalizes a stored code and resolves a retired category. */
function canonicalReason(reason?: string): string {
  const code = String(reason ?? '').trim().toLowerCase();
  return retiredReasons[code] ?? code;
}

// historyReasons describe a settled earlier run. The live wording ends with an
// instruction ("可以直接重试"), which applies only to the current record; a
// history view has no such action, so it states what happened instead.
const historyReasons: Record<string, string> = {
  service_followup: '当时要人工核对',
  platform_busy: '当时头歌评测资源紧张',
  platform_unavailable: '当时头歌读不到内容',
  retry_later: '当时结果没有确认',
  answer_unavailable: '当时没能生成通过的答案',
  score_withheld: '当时答案已通过评测，但头歌没给满分',
  resource_gone: '当时题目依赖的网页已经失效',
  workspace_changed: '当时这关的数据文件被程序改过，没能在恢复原样的数据上评测',
  model_key_required: '当时题库里没有答案，也没有填写 API key',
  quota_reached: '当时到了处理上限',
  image_unavailable: '当时题目里的图片没下载下来',
  image_unsupported: '当时题目里的图片读不了',
  environment_limit: '当时图形实验环境到了上限',
  level_mismatch: '当时这关的信息和关卡清单对不上',
  exam_locked: '当时考试被锁定',
  not_started: '当时考试还没开始',
  paper_changed: '当时试卷有变化',
  unanswered: '当时试卷里还有题没作答',
  storage_failed: '当时做题记录没能保存',
  not_reached: '当时还没做到这关',
  spend_limit_question: '当时这道题的模型花费到了每题上限',
  spend_limit_task: '当时这次任务的模型花费到了上限',
  spend_limit_month: '当时本月的模型花费到了上限',
  paused_cooldown: '当时没有新进展，已暂停重试',
  stopped: '当时已按请求停止',
  interrupted: '当时处理被中断',
};
function historyReasonText(reason?: string): string {
  const code = canonicalReason(reason);
  if (!code) return '';
  return historyReasons[code] ?? progressReasons[code] ?? historyReasons.service_followup;
}

const statusTone: Record<string, ProgressStatus> = {
  completed: 'completed', passed: 'completed', skipped: 'completed',
  processing: 'processing', running: 'processing',
  waiting: 'waiting', planned: 'waiting', pending: 'waiting',
};

export const progressTone = (status?: string): ProgressStatus => statusTone[String(status ?? '')] ?? 'support';

const levelLabels: Record<ProgressStatus, string> = { completed: '已完成', processing: '正在处理', waiting: '待处理', support: '待跟进' };
// A settled record states the outcome without the "当次" bookkeeping prefix.
const historyLabels: Record<ProgressStatus, string> = { completed: '已完成', processing: '未完成', waiting: '未开始', support: '未完成' };

export function toneLabel(tone: ProgressStatus, historical = false): string {
  return historical ? historyLabels[tone] : levelLabels[tone];
}
export function progressStatusLabel(status?: string, historical = false): string {
  return toneLabel(progressTone(status), historical);
}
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

/**
 * knownReasonText is a category's own line: '' for none, for a code the page
 * does not know and for the generic follow-up, which a page then words in its
 * own way (the desktop client by the code behind it, see ui/src/work.ts).
 */
export function knownReasonText(reason?: string): string {
  const code = canonicalReason(reason);
  return code && code !== 'service_followup' ? progressReasons[code] ?? '' : '';
}

// reasonText keeps unknown codes out of the consumer page. The operator view
// passes its own vocabulary (admin.ts) and shows a code it has no line for as
// the code itself, so a new state is still traceable without a deploy.
export function reasonText(reason?: string, operator?: Readonly<Record<string, string>>): string {
  const code = canonicalReason(reason);
  if (!code) return '';
  const label = progressReasons[code] ?? operator?.[code];
  if (label) return label;
  return operator ? `原因代码：${code}` : progressReasons.service_followup;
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

export interface ProgressTreeOptions {
  historical?: boolean;
  /** The operator view's vocabulary of reasons (admin.ts); the consumer pages pass none. */
  operatorReasons?: Readonly<Record<string, string>>;
  /** Levels are shown for the job the user opened, not in list cards. */
  levels?: boolean;
  /**
   * parentActive is false once the job itself has stopped. A stored snapshot
   * can still name a level as running; the page must not claim that work is
   * in progress after its job ended.
   */
  parentActive?: boolean;
  emptyText?: string;
}

function levelCountText(item: ProgressItem): string {
  const total = Number(item.total_levels) || 0;
  if (!total) return '';
  const done = Math.min(total, Number(item.completed_levels) || 0);
  const skipped = Number(item.skipped_levels) || 0;
  return `${done} / ${total} 关${skipped > 0 ? ` · ${skipped} 关之前已满分` : ''}`;
}

function currentLevelText(item: ProgressItem): string {
  const title = String(item.current_title ?? '').trim();
  const position = Number(item.current_position) || 0;
  if (!position && !title) return '';
  const stage = stageLabel(item.stage);
  const name = `${position ? `第 ${position} 关` : '当前关卡'}${title ? ` · ${title}` : ''}`;
  return stage ? `${name} · ${stage}` : name;
}

/** marginMark is the teacher's pen in the sheet's red margin. */
export function marginMark(tone: ProgressStatus): string {
  if (tone === 'completed') return `<span class="mark done" aria-hidden="true">${icon('tick')}</span>`;
  if (tone === 'support') return `<span class="mark warn" aria-hidden="true">${icon('bang')}</span>`;
  if (tone === 'processing') return '<span class="mark" aria-hidden="true"><span class="pulse"></span></span>';
  return `<span class="mark todo" aria-hidden="true">${icon('ring')}</span>`;
}

/**
 * renderLevelGrid draws one 田字格 cell per level. The cell carries its state
 * as a shape — a red tick, an orange ring, an orange "!" — and its number in
 * the corner; the title lives in the label, so no status word is repeated on
 * every level. Only the levels that need attention are listed underneath.
 */
function renderLevelGrid(levels: ProgressItem[], historical: boolean, active: boolean, operator?: Readonly<Record<string, string>>): string {
  if (!levels.length) return '';
  // A level is marked "!" and listed only when it carries its own reason. The
  // server reports every unfinished level of a stopped assignment as needing
  // follow-up; the ones that were never attempted are covered by the
  // assignment's own reason and stay blank instead of repeating it 26 times.
  const cellTone = (level: ProgressItem): ProgressStatus => {
    const tone = settledTone(level.status, active);
    return tone === 'support' && !String(level.reason ?? '').trim() ? 'waiting' : tone;
  };
  const cells = levels.map((level, index) => {
    const tone = cellTone(level);
    const position = Number(level.position) || index + 1;
    const title = String(level.title ?? '').trim();
    const cls = tone === 'completed' ? 'done' : tone === 'processing' ? 'run' : tone === 'support' ? 'warn' : '';
    const label = `第 ${position} 关${title ? ` · ${title}` : ''} · ${toneLabel(tone, historical)}`;
    return `<li class="${cls}" title="${e(label)}" aria-label="${e(label)}"><span class="n num">${position}</span></li>`;
  }).join('');
  const notes = levels.map((level, index) => ({ level, tone: cellTone(level), position: Number(level.position) || index + 1 }))
    .filter(row => row.tone === 'support')
    .map(row => {
      const title = String(row.level.title ?? '').trim();
      const reason = historical && !operator ? historyReasonText(row.level.reason) : reasonText(row.level.reason, operator);
      return `<li><b>第 ${row.position} 关</b>${e([title, reason].filter(Boolean).join('：'))}</li>`;
    }).join('');
  return `<ol class="tzg">${cells}</ol>${notes ? `<ul class="level-notes">${notes}</ul>` : ''}`;
}

/**
 * renderProgressTree is the exercise-book sheet: one ruled row per assignment
 * with its mark in the red margin, and its levels as 田字格 cells. It is the
 * single component behind the consumer task sheet and the operator job sheet.
 *
 * A row is open when it is the interesting one — running, or needing
 * attention. That is derived from the data, so a live sheet repainting every
 * second always reopens the same rows instead of collapsing under the reader.
 */
export function renderProgressTree(items: ProgressItem[], options: ProgressTreeOptions = {}): string {
  const { historical = false, operatorReasons: operator, levels = false, parentActive = true } = options;
  if (!Array.isArray(items) || !items.length) {
    return options.emptyText ? `<p class="muted">${e(options.emptyText)}</p>` : '';
  }
  const rows = items.slice(0, 100);
  const interesting = rows.filter(item => ['processing', 'support'].includes(settledTone(item.status, parentActive))).length;
  return `<ul class="hw-list">${rows.map((item, index) => {
    const tone = settledTone(item.status, parentActive);
    const reason = tone === 'completed' && item.reason !== 'already_passed' && item.reason !== 'no_required_levels' ? '' : historical && !operator ? historyReasonText(item.reason) : reasonText(item.reason, operator);
    const counts = levelCountText(item);
    const current = tone === 'processing' ? currentLevelText(item) : '';
    const title = String(item.title ?? '').trim() || `作业 ${index + 1}`;
    const meta = [item.course_name ? String(item.course_name) : '', current].filter(Boolean).join(' · ');
    const children = levels && Array.isArray(item.levels) ? item.levels.slice(0, 100) : [];
    const grid = renderLevelGrid(children, historical, parentActive && tone === 'processing', operator);
    // Open what the reader came for: the live or stalled rows, or everything
    // when nothing stands out.
    const open = grid && (['processing', 'support'].includes(tone) || !interesting);
    const head = `${marginMark(tone)}<span><span class="hw-name">${e(title)}</span>${meta ? `<span class="hw-meta">${e(meta)}</span>` : ''}${reason ? `<span class="hw-reason">${e(reason)}</span>` : ''}</span><span class="hw-count num">${e(counts || toneLabel(tone, historical))}</span>`;
    if (!grid) return `<li class="hw"><div class="hw-row as-row">${head}<span></span></div></li>`;
    return `<li class="hw"><details ${open ? 'open' : ''}><summary class="hw-row">${head}${icon('down')}</summary><div class="levels">${grid}</div></details></li>`;
  }).join('')}</ul>`;
}

/** progressCounts groups a list by display state for the summary lines. */
export function progressCounts(items: ProgressItem[]): Record<ProgressStatus, number> {
  const out: Record<ProgressStatus, number> = { waiting: 0, processing: 0, completed: 0, support: 0 };
  for (const item of Array.isArray(items) ? items : []) out[progressTone(item.status)]++;
  return out;
}
