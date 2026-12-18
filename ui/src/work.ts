// What the pages show about courses, assignments and tasks, worked out from
// the course lists and the task records. Nothing here talks to the service.
import type { AnswerJob, Course, Exercise, Homework, ProgressItem } from '../../web/src/types';
import { jobHomeworks, partitionServiceJobs, pendingJob, serviceJob, serviceStatus } from '../../web/src/jobs';
import { knownReasonText, progressTone } from '../../web/src/progress';
import { deadlineAt, homeworkComplete, homeworkOpen } from '../../web/src/homework';

export type MarkState = 'ok' | 'now' | 'warn' | 'todo' | 'past';
export type CellState = 'ok' | 'now' | 'warn' | '';
export interface Cell { state: CellState; title: string; detail: string }

const educoder = 'https://www.educoder.net';

/**
 * whyText says why a level or an assignment is unfinished, in its reason's
 * own line; a reason the page cannot name reads as the generic one. The
 * program is the student's, and no one else looks at its records, so it never
 * says someone is following it up.
 */
export function whyText(item?: Pick<ProgressItem, 'reason' | 'cause'>): string {
  if (!item?.reason && !item?.cause) return '';
  return knownReasonText(item.reason) || knownReasonText('service_followup');
}

/**
 * causeCode is the code behind a reason the run could not name, for a bug
 * report; the line itself (whyText) leaves it out. Only a well-formed code
 * is shown.
 */
export function causeCode(item?: Pick<ProgressItem, 'reason' | 'cause'>): string {
  if (!item?.cause || knownReasonText(item.reason) && item.reason !== 'service_followup') return '';
  return /^[a-z][a-z0-9_]{0,63}$/.test(item.cause) ? item.cause : '';
}

/**
 * jobWhy is the line under a stopped task: why it stopped, in whyText's
 * words, so an unnamed reason gives its code instead of promising a follow-up
 * no one makes. A question conflict says what to wait for.
 */
export function jobWhy(job: AnswerJob): string {
  if (pendingJob(job)) return '';
  const result = job.result ?? {};
  if (serviceStatus(job) === 'support' && result.attention === 'upstream_question_conflict') return knownReasonText('question_conflict');
  return whyText(jobReason(job));
}

/** The reason and cause a stopped task gave, as one level would. */
function jobReason(job: AnswerJob): Pick<ProgressItem, 'reason' | 'cause'> {
  const result = job.result ?? {};
  return { reason: typeof result.reason === 'string' ? result.reason : '', cause: typeof result.cause === 'string' ? result.cause : '' };
}

/** The code behind the line jobWhy gives, when the run could not name the cause. */
export function jobCause(job: AnswerJob): string {
  if (pendingJob(job) || serviceStatus(job) === 'support' && job.result?.attention === 'upstream_question_conflict') return '';
  return causeCode(jobReason(job));
}

/** The tasks on the page now: under way or waiting for the student; the rest is history. */
export const currentJobs = (jobs: AnswerJob[]): AnswerJob[] => partitionServiceJobs(jobs).current;

/** Whether a task under way covers this assignment. */
const covers = (job: AnswerJob, course: string, homeworkId: number): boolean =>
  serviceJob(job) && pendingJob(job) && job.request.scope !== 'exercise'
  && (job.request.scope === 'all' || job.request.course === course
    && (job.request.scope === 'course' || job.request.scope === 'homework' && job.request.homework_id === homeworkId));

/** Whether a row of a task's progress is this assignment; titles match when the row has no id. */
function sameHomework(item: ProgressItem, course: string, homework: Homework): boolean {
  if (item.course && item.course !== course) return false;
  return item.homework_id ? item.homework_id === homework.id : String(item.title ?? '').trim() === homework.name.trim();
}

/** A task under way that covers a whole course (or every course). */
export function courseRunning(jobs: AnswerJob[], course: string): AnswerJob | undefined {
  return jobs.find(job => serviceJob(job) && pendingJob(job) && job.request.scope !== 'exercise'
    && (job.request.scope === 'all' || job.request.course === course));
}

export const anyRunning = (jobs: AnswerJob[]): AnswerJob | undefined =>
  jobs.find(job => serviceJob(job) && pendingJob(job) && job.request.scope !== 'exercise');

/**
 * attention names the assignments a settled task left needing attention, with
 * the reason it gave, so the course page shows the same mark as the task. The
 * consumer record sometimes leaves the assignment id out, so titles match too.
 */
export function attention(jobs: AnswerJob[], course: string): Map<string, string> {
  const marks = new Map<string, string>();
  for (const job of currentJobs(jobs)) {
    if (pendingJob(job) || job.request.scope === 'exercise' || job.request.scope !== 'all' && job.request.course !== course) continue;
    for (const item of jobHomeworks(job)) {
      if (progressTone(item.status) !== 'support') continue;
      if (item.course && item.course !== course) continue;
      const reason = whyText(item) || '这次没做完';
      // A row with an id names its assignment; only one without goes by its
      // title, which another course may share.
      const title = String(item.title ?? '').trim();
      if (item.homework_id) marks.set(`id:${item.homework_id}`, reason);
      else if (title) marks.set(`title:${title}`, reason);
    }
  }
  return marks;
}
export const attentionFor = (marks: Map<string, string>, homework: Homework): string =>
  marks.get(`id:${homework.id}`) ?? marks.get(`title:${homework.name.trim()}`) ?? '';

export { homeworkOpen };

/** Whether one assignment can be started on its own (the server checks again). */
export function homeworkPickable(course: Course, homework: Homework): boolean {
  return !course.ended && homework.homeworkKind !== 'common' && homework.automaticSupported === true && homework.canEnter !== false
    && homework.requiredProgressKnown === true && homework.requiredChallengeCount !== undefined
    && homework.finishedRequiredChallengeCount !== undefined && !homeworkComplete(homework) && homeworkOpen(homework);
}

export interface CourseWork {
  /** The assignment list has been read at least once. */
  ready: boolean;
  shixun: Homework[];
  common: Homework[];
  /** Required assignments still to do, open for work, by deadline. */
  todo: Homework[];
  done: number;
}

export function courseWork(course: Course, homeworks: Homework[] | undefined): CourseWork {
  const list = homeworks ?? [];
  const shixun = list.filter(homework => homework.homeworkKind !== 'common');
  const common = list.filter(homework => homework.homeworkKind === 'common');
  const todo = course.ended ? [] : byDeadline(shixun.filter(homework => !homeworkComplete(homework) && homeworkOpen(homework)));
  return { ready: homeworks !== undefined, shixun, common, todo, done: shixun.filter(homeworkComplete).length };
}

/** Earliest deadline first; undated work after dated work. */
export function byDeadline(list: Homework[]): Homework[] {
  const at = (homework: Homework): number => { const value = deadlineAt(homework); return Number.isFinite(value) ? value : Infinity; };
  return [...list].sort((a, b) => at(a) - at(b));
}

export interface HomeworkView {
  mark: MarkState;
  /** Why it needs attention, from the task that left it so. */
  reason: string;
  /** Required levels passed and in all; undefined until they are known. */
  done?: number;
  total?: number;
}

/** Whether a task that has not listed its work yet says it is on this assignment. */
function startedOn(job: AnswerJob, homework: Homework): boolean {
  const title = job.progress?.current_title?.trim();
  return title ? title === homework.name.trim() : job.request.scope === 'homework' && job.status === 'running';
}

/**
 * homeworkView is what a course page shows for one assignment. The course
 * list is read again only when a task ends, so while a task is under way its
 * own record of the assignment wins: the levels it has passed, the one it is
 * on, or why it moved on. The rest of its queue is work still to do, and the
 * reasons older tasks gave for it no longer apply.
 */
export function homeworkView(course: string, homework: Homework, jobs: AnswerJob[], marks: Map<string, string>): HomeworkView {
  const known = homework.requiredProgressKnown === true && homework.requiredChallengeCount !== undefined && homework.finishedRequiredChallengeCount !== undefined;
  const total = known ? homework.requiredChallengeCount : undefined;
  let done = known ? homework.finishedRequiredChallengeCount : undefined;
  if (homeworkComplete(homework)) return { mark: 'ok', reason: '', done, total };
  const job = jobs.find(value => covers(value, course, homework.id));
  const items = job?.progress?.homeworks ?? [];
  const item = items.find(entry => sameHomework(entry, course, homework));
  if (job && item) {
    if (total !== undefined && done !== undefined) done = Math.max(done, Math.min(total, (item.completed_levels ?? 0) + (item.skipped_levels ?? 0)));
    const tone = progressTone(item.status);
    if (tone === 'completed') return { mark: 'ok', reason: '', done: total, total };
    if (tone === 'processing') return { mark: 'now', reason: '', done, total };
    if (tone === 'support') return { mark: 'warn', reason: whyText(item) || '这次没做完', done, total };
    return { mark: 'todo', reason: '', done, total };
  }
  if (job && !items.length && homeworkOpen(homework)) return { mark: startedOn(job, homework) ? 'now' : 'todo', reason: '', done, total };
  const reason = attentionFor(marks, homework);
  if (reason) return { mark: 'warn', reason, done, total };
  return { mark: homeworkOpen(homework) ? 'todo' : 'past', reason: '', done, total };
}

/**
 * countCells draws an assignment's required levels from its counts alone: as
 * many ticked as are passed. Which levels they are is not known, so the cells
 * carry no numbers and one note covers them all.
 */
export function countCells(view: HomeworkView): { cells: CellState[]; note: string } {
  const { done, total } = view;
  if (done === undefined || total === undefined) return { cells: [], note: '必做几关还没读到' };
  const cells: CellState[] = Array.from({ length: total }, (_, index) => index < done ? 'ok' : '');
  if (done < total && view.mark === 'now') cells[done] = 'now';
  else if (done < total && view.mark === 'warn') cells[done] = 'warn';
  return { cells, note: `必做 ${done} / ${total} 关${view.reason ? ` · ${view.reason}` : ''}` };
}

/** levelCells draws one task's assignment from the levels the task reported. */
export function levelCells(item: ProgressItem, active: boolean): Cell[] {
  const levels = item.levels ?? [];
  if (levels.length) {
    // Where the task stopped, for the levels after it that it never reached.
    const stop = levels.find(level => progressTone(level.status) === 'support' && level.reason !== 'not_reached');
    return levels.map((level, index) => {
      const tone = progressTone(level.status);
      const title = level.title?.trim() || `第 ${level.position ?? index + 1} 关`;
      if (level.reason === 'not_reached') {
        // Not a failure: the task stopped before it, at the level marked.
        return { state: '', title, detail: stop?.position ? `还没做：这次停在了第 ${stop.position} 关` : '这次还没做到这关' };
      }
      const state: CellState = tone === 'completed' ? 'ok' : tone === 'processing' && active ? 'now' : tone === 'support' || tone === 'processing' ? 'warn' : '';
      const detail = state === 'ok' ? (level.status === 'skipped' ? '之前已满分' : '满分') : state === 'now' ? '正在做'
        : state === 'warn' ? whyText(level) || '这次没做完' : '还没做';
      return { state, title, detail };
    });
  }
  const total = item.total_levels ?? 0, done = Math.min(total, (item.completed_levels ?? 0) + (item.skipped_levels ?? 0));
  const tone = progressTone(item.status);
  return Array.from({ length: total }, (_, index) => {
    const state: CellState = index < done ? 'ok' : index === done && tone === 'processing' && active ? 'now' : '';
    return { state, title: '', detail: '' };
  });
}

/** The task's mark for one of its assignments. */
export function itemMark(item: ProgressItem, active: boolean): MarkState {
  const tone = progressTone(item.status);
  if (tone === 'completed') return 'ok';
  if (tone === 'processing') return active ? 'now' : 'warn';
  if (tone === 'support') return 'warn';
  return active ? 'todo' : 'warn';
}

/**
 * The level an assignment's row explains: the first one the task stopped at,
 * or none, when the row speaks for the whole assignment.
 */
function stopLevel(item: ProgressItem): ProgressItem | undefined {
  const level = (item.levels ?? []).find(value => progressTone(value.status) === 'support' && value.reason !== 'not_reached');
  return level?.reason || level?.cause ? level : undefined;
}

/** The first reason a task gave inside one assignment, for its row. */
export function itemReason(item: ProgressItem, active: boolean): string {
  if (active && progressTone(item.status) !== 'support') return '';
  const level = stopLevel(item);
  const reason = whyText(level ?? item);
  if (!reason) return '';
  return level?.position ? `第 ${level.position} 关：${reason}` : reason;
}

/** The code behind the line itemReason gives, when the run could not name the cause. */
export function itemCause(item: ProgressItem, active: boolean): string {
  if (active && progressTone(item.status) !== 'support') return '';
  return causeCode(stopLevel(item) ?? item);
}

export type JobMark = 'run' | 'ok' | 'warn' | 'off';
export function jobMark(job: AnswerJob): JobMark {
  if (pendingJob(job)) return 'run';
  const status = serviceStatus(job);
  if (status === 'completed' || status === 'graded' || status === 'submitted' || status === 'awaiting_review') return 'ok';
  return status === 'stopped' ? 'off' : 'warn';
}

// ------------------------------------------------------------------ Educoder pages

function sameSite(raw: string | undefined, path: string, fallback: string): string {
  try {
    const source = new URL(raw || fallback);
    if (source.protocol === 'https:' && ['www.educoder.net', 'educoder.net'].includes(source.hostname) && !source.username && !source.password && !source.port
      && (source.pathname === path || source.pathname.startsWith(`${path}/`))) return `${source.origin}${source.pathname}${source.search}`;
  } catch { /* The classroom's own route is used. */ }
  return fallback;
}

export const courseUrl = (course: string): string => `${educoder}/classrooms/${encodeURIComponent(course)}`;

export function commonUrl(course: string, homework: Homework): string {
  const path = `/classrooms/${encodeURIComponent(course)}/common_homework/${encodeURIComponent(String(homework.id))}/detail`;
  return sameSite(homework.detailUrl, path, `${educoder}${path}`);
}

export function exerciseUrl(course: string, exercise: Exercise): string {
  const path = `/classrooms/${encodeURIComponent(course)}/exercise`;
  return sameSite(exercise.url, path, `${educoder}${path}`);
}

export function exerciseState(exercise: Exercise): { label: string; mark: MarkState; startable: boolean } {
  if (exercise.submitted) return { label: exercise.scoreKnown ? '成绩已公布' : '已交卷 · 待公布成绩', mark: 'ok', startable: false };
  const code = (exercise.reasonCode || '').toLowerCase().replace(/^exercise_/, '');
  if (!exercise.available || exercise.actionRequired === true || ['locked', 'proctoring_required', 'not_started', 'deadline_passed', 'expired', 'action_required'].includes(code)) {
    return { label: '需在头歌处理', mark: 'warn', startable: false };
  }
  return { label: '待完成', mark: 'todo', startable: true };
}

export function exerciseReason(exercise: Exercise): string {
  if (exercise.submitted) return exercise.scoreKnown && exercise.score !== undefined ? `成绩 ${exercise.score}${exercise.maxScore !== undefined ? ` / ${exercise.maxScore}` : ''}` : '已交卷，成绩公布后可查看';
  switch ((exercise.reasonCode || '').toLowerCase().replace(/^exercise_/, '')) {
    case 'locked': return '考试被锁定，请先在头歌完成解锁';
    case 'proctoring_required': return '考试需要监考或浏览器确认，请在头歌进入';
    case 'not_started': return '考试还没开始';
    case 'deadline_passed':
    case 'expired': return '考试已截止';
    case 'action_required': return '入场事项需要先在头歌确认';
    default: return exercise.available && exercise.actionRequired !== true ? '' : '现在做不了，请在头歌查看';
  }
}
