import type { AnswerJob, Course, ProgressItem } from './types.js';
import { count, record } from './ui.js';
import { autoRetryText, stageLabel } from './progress.js';

// What a task record says, read the same way by the desktop client (ui/) and
// the hosted website: its state, what it covers, how far it got and what can
// be done with it. The website draws its cards in hosted-jobs.ts.
export const pendingJob = (job: AnswerJob): boolean => ['queued', 'running', 'waiting', 'processing'].includes(job.status);
export const serviceJob = (job: AnswerJob): boolean => job.request.mode !== 'collect_verified';
// Capability flags come from the session-bound API. Missing flags fail closed.
// An unconfirmed result is an ordinary stop: the only offer is a retry, which
// skips whatever has already been verified.
export const canRetryJob = (job: AnswerJob): boolean => job.can_retry === true && job.request.mode === 'submit' && ['homework', 'course', 'all'].includes(job.request.scope ?? '') && ['failed', 'canceled', 'uncertain', 'interrupted', 'support'].includes(job.status);
export const canCancelJob = (job: AnswerJob): boolean => job.can_cancel === true && job.request.mode === 'submit' && ['homework', 'course', 'all'].includes(job.request.scope ?? '') && pendingJob(job);
function serviceTarget(job: AnswerJob, index: number): string {
  const request = job.request;
  const scope = request.scope;
  // The signed-in API already isolates users. Only the original request defines
  // an arrangement; its last displayed homework or level cannot replace it.
  const course = typeof request.course === 'string' ? request.course.trim() : '';
  const homework = request.homework_id;
  const game = typeof request.game === 'string' ? request.game.trim() : '';
  const exercise = 'exercise_id' in request ? request.exercise_id : undefined;
  if (!['submit', 'selftest', 'generate_only'].includes(request.mode) || !scope || !['all', 'course', 'homework', 'current', 'exercise'].includes(scope) || scope !== 'all' && !course || ['homework', 'current'].includes(scope) && (!Number.isSafeInteger(homework) || !homework || homework < 1) || scope === 'current' && !game || scope === 'exercise' && (!Number.isSafeInteger(exercise) || !exercise || exercise < 1)) return `record:${index}`;
  return JSON.stringify([request.mode, scope, scope === 'all' ? '' : course, ['homework', 'current'].includes(scope) ? homework : 0, scope === 'current' ? game : '', scope === 'exercise' ? exercise : 0]);
}
export function partitionServiceJobs(jobs: AnswerJob[], historicalIds?: ReadonlySet<string>): { current: AnswerJob[]; history: AnswerJob[] } {
  const ordered = jobs.filter(serviceJob).map((job, index) => ({ job, index, target: serviceTarget(job, index) })).sort((a, b) => {
    const created = Date.parse(b.job.created_at) - Date.parse(a.job.created_at);
    return (Number.isFinite(created) ? created : 0) || a.index - b.index;
  });
  const activeTargets = new Set(ordered.filter(item => pendingJob(item.job)).map(item => item.target));
  const current: AnswerJob[] = [], history: AnswerJob[] = [], seen = new Set<string>();
  for (const { job, target } of ordered) {
    if (historicalIds?.has(job.id) && !pendingJob(job) && job.request.scope !== 'exercise') {
      history.push(job); seen.add(target); continue;
    }
    const status = serviceStatus(job);
    // The current view is deliberately actionable: it contains work that is
    // still running, waiting for a result, or needs a user/service follow-up.
    // Completed tasks always move to history so the page answers one
    // question at a time: “what needs attention now?”
    const active = pendingJob(job) || status === 'support' || canRetryJob(job) || status === 'submitted' || status === 'awaiting_review';
    const currentAttempt = pendingJob(job) || active && !seen.has(target) && !activeTargets.has(target);
    if (active && currentAttempt) current.push(job); else history.push(job);
    seen.add(target);
  }
  return { current, history };
}
export const currentServiceJobs = (jobs: AnswerJob[], historicalIds?: ReadonlySet<string>): AnswerJob[] => partitionServiceJobs(jobs, historicalIds).current;
export type ServiceStatus = 'waiting' | 'processing' | 'support' | 'completed' | 'stopped' | 'submitted' | 'awaiting_review' | 'graded';
export function serviceStatus(job: AnswerJob): ServiceStatus {
  const publicStatus = record(job.result).service_status ?? record(job.progress).service_status;
  if (job.request.scope === 'exercise') {
    if (job.status === 'queued' || job.status === 'waiting') return 'waiting';
    if (job.status === 'running' || job.status === 'processing') return 'processing';
    if (record(job.result).submitted === true) return record(job.result).score_known === true ? 'graded' : publicStatus === 'submitted' ? 'submitted' : 'awaiting_review';
    if (['submitted', 'awaiting_review', 'graded'].includes(String(publicStatus))) return publicStatus as ServiceStatus;
    if (['submitted', 'awaiting_review', 'graded'].includes(job.status)) return job.status as ServiceStatus;
    if (job.status === 'canceled') return 'stopped';
    return 'support';
  }
  if (job.status === 'queued' || job.status === 'waiting') return 'waiting';
  if (job.status === 'running' || job.status === 'processing') return 'processing';
  if (job.status === 'canceled') return 'stopped';
  if (['failed', 'uncertain', 'interrupted', 'support'].includes(job.status)) return 'support';
  if (job.status === 'succeeded' || job.status === 'completed') return 'completed';
  if (job.status === 'submitted' || job.status === 'awaiting_review' || job.status === 'graded') return job.status;
  if (publicStatus === 'support' || publicStatus === 'completed' || publicStatus === 'submitted' || publicStatus === 'awaiting_review' || publicStatus === 'graded') return publicStatus;
  return 'support';
}
export function jobTitle(job: AnswerJob, courses: Course[] = []): string {
  const result = record(job.result);
  if (job.request.scope === 'all') return '全部课程';
  const course = courses.find(item => item.identifier === job.request.course);
  const resultTitle = typeof result.title === 'string' ? result.title : '';
  if (job.request.scope === 'exercise') return resultTitle || '在线考试';
  if (job.request.scope === 'course') return course?.name ?? '课程作业';
  return resultTitle || (course ? `${course.name}的作业` : '一份作业');
}
export function jobProgress(job: AnswerJob): { completed: number; total: number; unit: string; percent: number } {
  const data = { ...record(job.result), ...record(job.progress) };
  const homeworks = count(data.total_homeworks);
  const questions = count(data.total_questions);
  const exercise = job.request.scope === 'exercise';
  const total = exercise ? questions : homeworks || count(data.total_levels);
  const completed = Math.min(total, exercise ? count(data.completed_questions) : homeworks ? count(data.completed_homeworks) : count(data.completed_levels));
  return { completed, total, unit: exercise ? '道题' : homeworks ? '份作业' : '关', percent: total ? Math.round(completed / total * 100) : ['completed', 'graded', 'submitted', 'awaiting_review'].includes(serviceStatus(job)) ? 100 : 0 };
}
/**
 * jobHomeworks returns one assignment list for a job whatever its state: the
 * live snapshot while it runs, the stored outcome once it has settled. Both
 * publish the same shape, so the pages share a single progress renderer.
 */
export function jobHomeworks(job: AnswerJob): ProgressItem[] {
  const live = job.progress?.homeworks;
  if (Array.isArray(live) && live.length) return live;
  const result = record(job.result);
  const rows = Array.isArray(result.homeworks) ? result.homeworks : Array.isArray(result.levels) ? result.levels : [];
  return rows.map(row => record(row) as ProgressItem);
}
/** currentStage names the step the job is on, e.g. "第 3 关 · 公开自测". */
export function currentStage(job: AnswerJob): string {
  if (!pendingJob(job)) return '';
  const progress = record(job.progress);
  const position = count(progress.current_position);
  const level = typeof progress.current_level === 'string' ? progress.current_level.trim() : '';
  const stage = stageLabel(typeof progress.stage === 'string' ? progress.stage : '');
  return [position ? `第 ${position} 关` : '', level, stage].filter(Boolean).join(' · ');
}
/** autoRetryNotice renders the automatic retry the backend has scheduled. */
export function autoRetryNotice(job: AnswerJob): string {
  return autoRetryText(job.result?.auto_retry);
}
