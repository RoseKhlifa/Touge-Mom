// When an assignment can still be worked on, read the same way by the web
// workbench and the desktop client. The server lists only the assignments
// that were open when it read the classroom, but a deadline can pass while a
// page stays open, so the pages check the clock again.
import type { Homework } from './types.js';

/** A classroom deadline as Beijing wall time; undated work has none. */
export function deadlineAt(homework: Pick<Homework, 'deadline'>): number {
  const raw = homework.deadline?.trim() ?? '';
  if (!raw) return NaN;
  const explicit = /^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(?::\d{2})?$/.test(raw) ? `${raw.replace(' ', 'T')}+08:00` : raw;
  return Date.parse(explicit);
}

/** Closed by the classroom's own status, or its deadline has passed. */
export function pastDeadline(homework: Pick<Homework, 'deadline' | 'status'>, now = Date.now()): boolean {
  if (/已截止|已结束|closed|expired/i.test(String(homework.status ?? ''))) return true;
  const at = deadlineAt(homework);
  return Number.isFinite(at) && at <= now;
}

/** Open for work now: not past its deadline and not waiting to be published. */
export function homeworkOpen(homework: Pick<Homework, 'deadline' | 'status'>, now = Date.now()): boolean {
  return !pastDeadline(homework, now) && !/未发布|未开始/.test(String(homework.status ?? ''));
}

/** Every required level of an assignment is known to be passed. */
export function homeworkComplete(homework: Homework): boolean {
  return Boolean(homework.requiredProgressKnown && homework.requiredChallengeCount !== undefined
    && (homework.finishedRequiredChallengeCount ?? 0) >= homework.requiredChallengeCount);
}
