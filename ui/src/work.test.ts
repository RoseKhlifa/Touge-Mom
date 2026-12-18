import { describe, expect, it } from 'vitest';
import type { AnswerJob, Course, Exercise, Homework, ProgressItem } from '../../web/src/types';
import { knownReasonText as reasonText, progressReasons, stageLabel } from '../../web/src/progress';
import {
  attention, causeCode, commonUrl, countCells, courseWork, exerciseState, exerciseUrl, homeworkPickable, homeworkView, itemCause, itemReason, jobCause, jobMark, jobWhy, levelCells, whyText,
} from './work';

const course: Course = { identifier: 'abc123', name: '示例课程' };
const homework = (id: number, fields: Partial<Homework> = {}): Homework => ({
  id, name: `实验 ${id}`, status: '进行中', homeworkKind: 'shixun', automaticSupported: true, canEnter: true,
  requiredProgressKnown: true, requiredChallengeCount: 4, finishedRequiredChallengeCount: 1, deadline: '2099-12-20 23:59', ...fields,
});
const job = (fields: Partial<AnswerJob> = {}): AnswerJob => ({
  id: 'job-1', status: 'running', phase: 'running', kind: 'answer', request: { scope: 'course', course: 'abc123', mode: 'submit' },
  created_at: '2026-12-14T10:00:00Z', updated_at: '2026-12-14T10:05:00Z', ...fields,
});
const item = (homeworkId: number, status: string, fields: Partial<ProgressItem> = {}): ProgressItem => ({
  course: 'abc123', homework_id: homeworkId, title: `实验 ${homeworkId}`, status, total_levels: 4, ...fields,
});
const none = new Map<string, string>();

describe('homeworkView', () => {
  it('ticks a finished assignment whatever is running', () => {
    const view = homeworkView('abc123', homework(1, { finishedRequiredChallengeCount: 4 }), [job()], none);
    expect(view).toEqual({ mark: 'ok', reason: '', done: 4, total: 4 });
  });

  it('marks only the assignment a task is on as under way', () => {
    const running = job({ progress: { homeworks: [item(1, 'completed', { completed_levels: 3 }), item(2, 'processing', { completed_levels: 2 }), item(3, 'waiting')] } });
    expect(homeworkView('abc123', homework(1), [running], none)).toEqual({ mark: 'ok', reason: '', done: 4, total: 4 });
    expect(homeworkView('abc123', homework(2), [running], none)).toEqual({ mark: 'now', reason: '', done: 2, total: 4 });
    expect(homeworkView('abc123', homework(3), [running], none)).toEqual({ mark: 'todo', reason: '', done: 1, total: 4 });
  });

  it('drops an older reason while a task does the assignment again', () => {
    const running = job({ progress: { homeworks: [item(2, 'processing'), item(3, 'waiting')] } });
    const marks = new Map([['id:3', reasonText('platform_busy')]]);
    expect(homeworkView('abc123', homework(3), [running], marks)).toMatchObject({ mark: 'todo', reason: '' });
    expect(homeworkView('abc123', homework(3), [], marks)).toMatchObject({ mark: 'warn', reason: reasonText('platform_busy') });
  });

  it('shows why a running task moved past an assignment', () => {
    const running = job({ progress: { homeworks: [item(3, 'support', { reason: 'platform_busy', completed_levels: 2 }), item(4, 'processing')] } });
    expect(homeworkView('abc123', homework(3), [running], none)).toEqual({ mark: 'warn', reason: reasonText('platform_busy'), done: 2, total: 4 });
  });

  it('follows the current title before a task lists its work', () => {
    const starting = job({ progress: { current_title: '实验 5' } });
    expect(homeworkView('abc123', homework(5), [starting], none).mark).toBe('now');
    expect(homeworkView('abc123', homework(6), [starting], none).mark).toBe('todo');
  });

  it('finds a one-assignment task by the id its row carries, before the row has a name', () => {
    const one = job({ request: { scope: 'homework', course: 'abc123', homework_id: 8, mode: 'submit' }, progress: { current_title: '第一关', homeworks: [item(8, 'processing', { title: '本次作业', completed_levels: 1 })] } });
    expect(homeworkView('abc123', homework(8), [one], none)).toEqual({ mark: 'now', reason: '', done: 1, total: 4 });
  });

  it('treats a one-assignment task as on it once it runs', () => {
    const one = (status: AnswerJob['status']) => job({ status, request: { scope: 'homework', course: 'abc123', homework_id: 8, mode: 'submit' } });
    expect(homeworkView('abc123', homework(8), [one('running')], none).mark).toBe('now');
    expect(homeworkView('abc123', homework(8), [one('queued')], none).mark).toBe('todo');
    expect(homeworkView('abc123', homework(9), [one('running')], none).mark).toBe('todo');
  });

  it('leaves alone what a task does not cover', () => {
    const elsewhere = job({ request: { scope: 'course', course: 'other', mode: 'submit' }, progress: { homeworks: [item(2, 'processing', { course: 'other' })] } });
    expect(homeworkView('abc123', homework(2), [elsewhere], none).mark).toBe('todo');
    const listed = job({ progress: { homeworks: [item(2, 'processing')] } });
    const marks = new Map([['id:7', '这次没做完']]);
    expect(homeworkView('abc123', homework(7), [listed], marks)).toMatchObject({ mark: 'warn', reason: '这次没做完' });
    expect(homeworkView('abc123', homework(7, { deadline: '2020-01-01 00:00' }), [], none).mark).toBe('past');
  });

  it('matches by title when the record has no assignment id', () => {
    const running = job({ progress: { homeworks: [{ title: ' 实验 2 ', status: 'running' }] } });
    expect(homeworkView('abc123', homework(2), [running], none).mark).toBe('now');
  });

  it('knows no counts before Educoder reports them', () => {
    expect(homeworkView('abc123', homework(1, { requiredProgressKnown: false }), [], none)).toEqual({ mark: 'todo', reason: '', done: undefined, total: undefined });
  });
});

describe('countCells', () => {
  it('ticks the passed levels and marks the next one', () => {
    expect(countCells({ mark: 'now', reason: '', done: 2, total: 4 })).toEqual({ cells: ['ok', 'ok', 'now', ''], note: '必做 2 / 4 关' });
    expect(countCells({ mark: 'warn', reason: '这次没做完', done: 1, total: 3 })).toEqual({ cells: ['ok', 'warn', ''], note: '必做 1 / 3 关 · 这次没做完' });
    expect(countCells({ mark: 'ok', reason: '', done: 2, total: 2 }).cells).toEqual(['ok', 'ok']);
  });

  it('draws nothing while the counts are unknown', () => {
    expect(countCells({ mark: 'todo', reason: '' })).toEqual({ cells: [], note: '必做几关还没读到' });
  });
});

describe('courseWork', () => {
  const list = [
    homework(1, { deadline: '2099-12-25 23:59' }),
    homework(2, { finishedRequiredChallengeCount: 4 }),
    homework(3, { deadline: '2099-12-21 08:00' }),
    homework(4, { deadline: '2020-01-01 00:00' }),
    homework(5, { deadline: undefined }),
    homework(6, { homeworkKind: 'common' }),
  ];

  it('lists open unfinished work by deadline, undated last', () => {
    const work = courseWork(course, list);
    expect(work.ready).toBe(true);
    expect(work.todo.map(item => item.id)).toEqual([3, 1, 5]);
    expect(work.shixun).toHaveLength(5);
    expect(work.common.map(item => item.id)).toEqual([6]);
    expect(work.done).toBe(1);
  });

  it('has nothing to do in an ended course, and nothing known before the list is read', () => {
    expect(courseWork({ ...course, ended: true }, list).todo).toEqual([]);
    expect(courseWork(course, undefined)).toMatchObject({ ready: false, todo: [] });
  });
});

describe('homeworkPickable', () => {
  it('allows only open, unfinished, automatic assignments', () => {
    expect(homeworkPickable(course, homework(1))).toBe(true);
    expect(homeworkPickable(course, homework(1, { homeworkKind: 'common' }))).toBe(false);
    expect(homeworkPickable(course, homework(1, { automaticSupported: false }))).toBe(false);
    expect(homeworkPickable(course, homework(1, { finishedRequiredChallengeCount: 4 }))).toBe(false);
    expect(homeworkPickable(course, homework(1, { deadline: '2020-01-01 00:00' }))).toBe(false);
    expect(homeworkPickable(course, homework(1, { status: '未发布' }))).toBe(false);
    expect(homeworkPickable(course, homework(1, { requiredProgressKnown: false }))).toBe(false);
    expect(homeworkPickable({ ...course, ended: true }, homework(1))).toBe(false);
  });
});

describe('attention', () => {
  const settled = job({ id: 'job-0', status: 'failed', result: { homeworks: [item(3, 'support', { reason: 'platform_busy' }), item(4, 'completed'), { title: '实验 9', status: 'failed' }] } });

  it('keeps the reasons a settled task gave, by id and by title', () => {
    const marks = attention([settled], 'abc123');
    expect(marks.get('id:3')).toBe(reasonText('platform_busy'));
    expect(marks.has('id:4')).toBe(false);
    expect(marks.get('title:实验 9')).toBe('这次没做完');
  });

  it('ignores tasks still under way and other courses', () => {
    expect(attention([{ ...settled, status: 'running' }], 'abc123').size).toBe(0);
    expect(attention([settled], 'other').size).toBe(0);
  });

  it('gives a row with an id to that assignment only, not to one of the same name', () => {
    const all = job({ id: 'job-2', status: 'failed', request: { scope: 'all', mode: 'submit' }, result: { homeworks: [item(3, 'support', { course: 'abc123', title: '实验一' })] } });
    const marks = attention([all], 'abc123');
    expect(marks.get('id:3')).toBe('这次没做完');
    expect(marks.has('title:实验一')).toBe(false);
    expect(homeworkView('abc123', homework(7, { name: '实验一' }), [], marks).reason).toBe('');
  });
});

describe('whyText', () => {
  const unnamed = '出错停下了，可以直接重试；还不行请到 GitHub 反馈';
  it('words every reason itself and never promises a follow-up', () => {
    expect(whyText({ reason: 'platform_busy' })).toBe(reasonText('platform_busy'));
    expect(whyText({ reason: 'service_followup', cause: 'brand_new_code' })).toBe(unnamed);
    expect(whyText({ reason: 'some_future_category' })).toBe(unnamed);
    expect(whyText({ reason: 'service_followup', cause: '<b>x</b>' })).not.toContain('<b>');
    expect(whyText({})).toBe('');
    for (const reason of ['service_followup', 'needs_service', 'failed']) expect(whyText({ reason })).not.toMatch(/跟进|人工/);
  });
  it('keeps the code behind an unnamed cause out of the line, for a bug report', () => {
    expect(causeCode({ reason: 'service_followup', cause: 'brand_new_code' })).toBe('brand_new_code');
    expect(causeCode({ reason: 'some_future_category', cause: 'brand_new_code' })).toBe('brand_new_code');
    expect(causeCode({ reason: 'platform_busy', cause: 'brand_new_code' })).toBe('');
    expect(causeCode({ reason: 'service_followup', cause: '<b>x</b>' })).toBe('');
    expect(causeCode({ reason: 'service_followup' })).toBe('');
  });
});

describe('the reasons the client shows', () => {
  it('never say that someone is following them up', () => {
    for (const [code, line] of Object.entries(progressReasons)) expect(line, code).not.toMatch(/跟进|人工|我们|服务人员/);
  });
});

describe('jobWhy', () => {
  const stopped = (result: AnswerJob['result']): AnswerJob => job({ status: 'failed', phase: 'completed', result });
  it('says why a task stopped in the same words as a level, never promising a follow-up', () => {
    expect(jobWhy(stopped({ service_status: 'support', reason: 'platform_busy' }))).toBe(reasonText('platform_busy'));
    expect(jobWhy(stopped({ service_status: 'support', reason: 'service_followup', cause: 'brand_new_code' }))).toBe('出错停下了，可以直接重试；还不行请到 GitHub 反馈');
    expect(jobCause(stopped({ service_status: 'support', reason: 'service_followup', cause: 'brand_new_code' }))).toBe('brand_new_code');
    expect(jobCause(stopped({ service_status: 'support', reason: 'platform_busy', cause: 'brand_new_code' }))).toBe('');
    expect(jobWhy(stopped({ service_status: 'support', reason: 'service_followup' }))).not.toMatch(/跟进|人工/);
    expect(jobWhy(stopped({ service_status: 'support', attention: 'upstream_question_conflict' }))).toBe(reasonText('question_conflict'));
    expect(jobWhy(stopped({ service_status: 'completed' }))).toBe('');
    expect(jobWhy(job())).toBe('');
  });
  it('names the step a level is left at without promising a follow-up', () => {
    expect(stageLabel('service_pending')).not.toMatch(/跟进|人工/);
  });
});

describe('levelCells', () => {
  it('draws the levels a task reported', () => {
    const cells = levelCells(item(1, 'processing', { levels: [
      { status: 'completed' }, { status: 'skipped' }, { status: 'processing', title: '建表' }, { status: 'support', reason: 'platform_busy', position: 4 }, { status: 'waiting' },
    ] }), true);
    expect(cells.map(cell => cell.state)).toEqual(['ok', 'ok', 'now', 'warn', '']);
    expect(cells.map(cell => cell.detail)).toEqual(['满分', '之前已满分', '正在做', reasonText('platform_busy'), '还没做']);
    expect(cells[2].title).toBe('建表');
    expect(cells[3].title).toBe('第 4 关');
  });

  it('leaves the levels a stopped task never reached as not done, saying where it stopped', () => {
    const stopped = item(1, 'support', { reason: 'image_unavailable', levels: [
      { status: 'completed', position: 1 }, { status: 'support', reason: 'image_unavailable', position: 2 },
      { status: 'support', reason: 'not_reached', position: 3 }, { status: 'support', reason: 'not_reached', position: 4 },
    ] });
    const cells = levelCells(stopped, false);
    expect(cells.map(cell => cell.state)).toEqual(['ok', 'warn', '', '']);
    expect(cells[1].detail).toBe(reasonText('image_unavailable'));
    expect(cells[3].detail).toBe('还没做：这次停在了第 2 关');
    expect(itemReason(stopped, false)).toBe(`第 2 关：${reasonText('image_unavailable')}`);
    expect(itemCause(stopped, false)).toBe('');
    const unnamed = item(1, 'support', { levels: [{ status: 'support', reason: 'service_followup', cause: 'brand_new_code', position: 3 }] });
    expect(itemReason(unnamed, false)).toBe('第 3 关：出错停下了，可以直接重试；还不行请到 GitHub 反馈');
    expect(itemCause(unnamed, false)).toBe('brand_new_code');
  });

  it('turns an unfinished level into attention once the task has stopped', () => {
    expect(levelCells(item(1, 'support', { levels: [{ status: 'processing' }] }), false)[0].state).toBe('warn');
  });

  it('counts levels when the task listed none', () => {
    const cells = levelCells(item(1, 'processing', { total_levels: 5, completed_levels: 2, skipped_levels: 1 }), true);
    expect(cells.map(cell => cell.state)).toEqual(['ok', 'ok', 'ok', 'now', '']);
  });
});

describe('jobMark', () => {
  it('reads a task as running, done, stopped or needing attention', () => {
    expect(jobMark(job())).toBe('run');
    expect(jobMark(job({ status: 'succeeded' }))).toBe('ok');
    expect(jobMark(job({ status: 'canceled' }))).toBe('off');
    expect(jobMark(job({ status: 'failed' }))).toBe('warn');
  });
});

describe('Educoder pages', () => {
  const common = (detailUrl?: string) => commonUrl('abc123', homework(12, { homeworkKind: 'common', detailUrl }));
  const fallback = 'https://www.educoder.net/classrooms/abc123/common_homework/12/detail';

  it('keeps a same-site address the course list gave', () => {
    expect(common('https://www.educoder.net/classrooms/abc123/common_homework/12/detail?tab=1')).toBe(`${fallback}?tab=1`);
  });

  it('falls back to the classroom route for anything else', () => {
    expect(common()).toBe(fallback);
    expect(common('https://evil.example/classrooms/abc123/common_homework/12/detail')).toBe(fallback);
    expect(common('https://www.educoder.net:8443/classrooms/abc123/common_homework/12/detail')).toBe(fallback);
    expect(common('https://someone@www.educoder.net/classrooms/abc123/common_homework/12/detail')).toBe(fallback);
    expect(common('http://www.educoder.net/classrooms/abc123/common_homework/12/detail')).toBe(fallback);
    expect(common('https://www.educoder.net/classrooms/other/common_homework/12/detail')).toBe(fallback);
  });

  it('opens exams on the classroom exam page', () => {
    const exam = (url?: string): Exercise => ({ id: 3, name: '期中测验', status: '进行中', submitted: false, scoreKnown: false, available: true, url });
    expect(exerciseUrl('abc123', exam())).toBe('https://www.educoder.net/classrooms/abc123/exercise');
    expect(exerciseUrl('abc123', exam('https://www.educoder.net/classrooms/abc123/exercise/3/users'))).toBe('https://www.educoder.net/classrooms/abc123/exercise/3/users');
  });
});

describe('exerciseState', () => {
  const exam = (fields: Partial<Exercise>): Exercise => ({ id: 3, name: '期中测验', status: '进行中', submitted: false, scoreKnown: false, available: true, ...fields });

  it('starts only exams that are open and need nothing on Educoder', () => {
    expect(exerciseState(exam({}))).toEqual({ label: '待完成', mark: 'todo', startable: true });
    expect(exerciseState(exam({ reasonCode: 'exercise_locked' })).startable).toBe(false);
    expect(exerciseState(exam({ available: false })).mark).toBe('warn');
    expect(exerciseState(exam({ submitted: true, scoreKnown: true }))).toMatchObject({ label: '成绩已公布', mark: 'ok', startable: false });
  });
});
