import assert from 'node:assert/strict';
import { test } from 'node:test';
import { canCancelJob, canRetryJob, currentServiceJobs, jobProgress, jobTitle, partitionServiceJobs, serviceStatus } from './dist/jobs.js';

// The task logic the desktop client (ui/) and the hosted website share: a
// task's state, what it covers, how far it got and what can be done with it.

const job = (id, day, extra = {}) => ({ id, status: 'failed', phase: 'completed', kind: 'answer', request: { mode: 'submit', scope: 'course', course: 'COURSE_A' }, created_at: `2026-01-${String(day).padStart(2, '0')}T00:00:00Z`, updated_at: `2026-01-${String(day).padStart(2, '0')}T00:00:00Z`, ...extra });
const ids = rows => rows.map(row => row.id);

await test('a task record read the same way by the client and the website', async t => {
  await t.test('the lifecycle decides the state, whatever a stale projection says', () => {
    for (const [raw, expected] of [['failed','support'], ['uncertain','support'], ['interrupted','support'], ['support','support'], ['canceled','stopped'], ['queued','waiting'], ['waiting','waiting'], ['running','processing'], ['processing','processing'], ['succeeded','completed']]) {
      for (const projected of ['processing','support','completed']) {
        assert.equal(serviceStatus(job('lifecycle', 1, { status: raw, result: { service_status: projected } })), expected, `${raw}/${projected}`);
      }
    }
  });
  await t.test('retry and stop need the capabilities the service gives', () => {
    const failed = job('retryable', 1, { status: 'support', can_retry: true });
    assert.equal(canRetryJob(failed), true);
    for (const item of [
      { ...failed, can_retry: undefined }, { ...failed, can_retry: 'true' }, { ...failed, status: 'succeeded' },
      { ...failed, status: 'running' }, { ...failed, request: { mode: 'submit', scope: 'exercise', course: 'COURSE_A', exercise_id: 1 } },
      { ...failed, request: { mode: 'collect_verified' } }, { ...failed, request: { mode: 'selftest', scope: 'course', course: 'COURSE_A' } },
    ]) assert.equal(canRetryJob(item), false);
    const running = { ...failed, status: 'running', can_retry: false, can_cancel: true };
    assert.equal(canCancelJob(running), true);
    assert.equal(canCancelJob({ ...running, can_cancel: undefined }), false);
    for (const request of [
      { scope: 'exercise', course: 'COURSE_A', exercise_id: 1, mode: 'submit' },
      { scope: 'current', course: 'COURSE_A', homework_id: 1, game: 'game', mode: 'submit' },
      { scope: 'course', course: 'COURSE_A', mode: 'selftest' },
      { scope: 'course', course: 'COURSE_A', mode: 'generate_only' }, { mode: 'collect_verified' },
    ]) assert.equal(canCancelJob({ ...running, request }), false);
  });
  await t.test('progress keeps zero, partial, full and unknown counts', () => {
    for (const [completed, total, percent] of [[0, 4, 0], [2, 4, 50], [4, 4, 100], [6, 4, 100]]) {
      const item = job('progress-sample', 1, { status: completed >= total ? 'succeeded' : 'running', result: { total_homeworks: total, completed_homeworks: completed } });
      assert.deepEqual(jobProgress(item), { completed: Math.min(completed, total), total, unit: '份作业', percent });
    }
    assert.deepEqual(jobProgress(job('unknown-progress', 1, { status: 'running' })), { completed: 0, total: 0, unit: '关', percent: 0 });
  });
  await t.test('an exam is submitted, waiting for its grade or graded, never a perfect score by itself', () => {
    const exam = job('submitted', 1, { request: { scope: 'exercise', course: 'COURSE_A', exercise_id: 701, mode: 'submit' }, status: 'succeeded', result: { title: '期中在线考试', submitted: true, score_known: false, total_questions: 50, completed_questions: 49 } });
    assert.equal(serviceStatus(exam), 'awaiting_review');
    assert.deepEqual(jobProgress(exam), { completed: 49, total: 50, unit: '道题', percent: 98 });
    assert.equal(serviceStatus({ ...exam, result: { ...exam.result, score_known: true, score: '81.50' } }), 'graded');
    assert.equal(serviceStatus({ ...exam, result: { title: '试卷', submitted: false } }), 'support');
    assert.equal(jobTitle(exam), '期中在线考试');
  });
  await t.test('exams have separate targets from homework IDs and from one another', () => {
    const exercise = exercise_id => ({ scope: 'exercise', course: 'COURSE_A', exercise_id, mode: 'submit' });
    const rows = [job('old-exam', 1, { request: exercise(701) }), job('new-exam', 4, { request: exercise(701), status: 'submitted' }), job('other-exam', 3, { request: exercise(702) }), job('same-number-homework', 2, { request: { scope: 'homework', course: 'COURSE_A', homework_id: 701, mode: 'submit' } })];
    assert.deepEqual(ids(partitionServiceJobs(rows).current), ['new-exam', 'other-exam', 'same-number-homework']);
    assert.deepEqual(ids(partitionServiceJobs(rows).history), ['old-exam']);
  });
  await t.test('every genuinely queued or running request remains visible even if a newer terminal request exists', () => {
    const rows = [job('failed-before', 1), job('running', 2, { status: 'running', result: { service_status: 'completed' } }), job('waiting', 3, { status: 'waiting' }), job('queued', 4, { status: 'queued' }), job('processing', 5, { status: 'processing' }), job('newer-ended', 6, { status: 'succeeded' })];
    const parts = partitionServiceJobs(rows);
    assert.deepEqual(ids(parts.current), ['processing', 'queued', 'waiting', 'running']);
    assert.deepEqual(ids(parts.history), ['newer-ended', 'failed-before']);
  });
  await t.test('original scope, course, homework, game and execution mode stay distinct despite changing result metadata', () => {
    const requests = [
      { scope: 'all', mode: 'submit' },
      { scope: 'course', course: 'COURSE_A', mode: 'submit' },
      { scope: 'course', course: 'COURSE_B', mode: 'submit' },
      { scope: 'homework', course: 'COURSE_A', homework_id: 10, mode: 'submit' },
      { scope: 'homework', course: 'COURSE_A', homework_id: 20, mode: 'submit' },
      { scope: 'current', course: 'COURSE_A', homework_id: 10, game: 'GAME_A', mode: 'submit' },
      { scope: 'current', course: 'COURSE_A', homework_id: 10, game: 'GAME_B', mode: 'submit' },
      { scope: 'current', course: 'COURSE_A', homework_id: 10, game: 'GAME_A', mode: 'selftest' },
      { scope: 'current', course: 'COURSE_A', homework_id: 10, game: 'GAME_A', mode: 'generate_only' },
    ];
    const rows = requests.map((request, index) => job(`target-${index}`, index + 1, { request }));
    assert.equal(partitionServiceJobs(rows).current.length, requests.length);
    rows.push(job('latest-course', 20, { request: requests[1], result: { course: 'COURSE_B', homework_id: 999, current_title: 'Unrelated progress' } }));
    assert.deepEqual(ids(partitionServiceJobs(rows).history), ['target-1']);
  });
  await t.test('latest unresolved, unknown status and incomplete target records never disappear', () => {
    const rows = [job('old', 1), job('latest-unresolved', 2), job('future-state', 3, { status: 'future_unknown' }), job('no-target-a', 4, { request: { mode: 'submit', scope: 'homework' } }), job('no-target-b', 5, { request: { mode: 'submit', scope: 'homework' } }), job('missing-scope', 6, { request: { mode: 'submit', course: 'COURSE_A' } })];
    const parts = partitionServiceJobs(rows);
    assert.deepEqual(ids(parts.current), ['missing-scope', 'no-target-b', 'no-target-a', 'future-state']);
    assert.deepEqual(ids(parts.history), ['latest-unresolved', 'old']);
    assert.deepEqual(ids(partitionServiceJobs(rows.slice(0, 2)).current), ['latest-unresolved']);
    assert.equal(partitionServiceJobs([job('bad-date-a', 1, { created_at: 'invalid', request: { mode: 'submit' } }), job('bad-date-b', 1, { created_at: 'invalid', request: { mode: 'submit' } })]).current.length, 2);
  });
  await t.test('a newer task supersedes older ones for the same work without changing them', () => {
    const rows = [job('older-error', 1, { updated_at: '2026-03-01T00:00:00Z' }), job('latest-completed', 3, { status: 'succeeded' }), job('older-completed', 2, { status: 'succeeded' })];
    const before = JSON.stringify(rows), parts = partitionServiceJobs(rows);
    assert.deepEqual(ids(parts.current), []); assert.deepEqual(ids(parts.history), ['latest-completed', 'older-completed', 'older-error']);
    assert.equal(JSON.stringify(rows), before); assert.deepEqual(currentServiceJobs(rows), parts.current);
  });
  await t.test('collecting answers is not a task', () => {
    assert.deepEqual(partitionServiceJobs([job('collection', 3, { request: { mode: 'collect_verified' }, result: { collected: 100 } })]), { current: [], history: [] });
  });
  await t.test('a task is named by what it covers', () => {
    const courses = [{ identifier: 'COURSE_A', name: '示例数据结构课程' }];
    assert.equal(jobTitle(job('all', 1, { request: { scope: 'all', mode: 'submit' } })), '全部课程');
    assert.equal(jobTitle(job('course', 1), courses), '示例数据结构课程');
    assert.equal(jobTitle(job('homework', 1, { request: { scope: 'homework', mode: 'submit', course: 'COURSE_A', homework_id: 10 } }), courses), '示例数据结构课程的作业');
    assert.equal(jobTitle(job('homework', 1, { request: { scope: 'homework', mode: 'submit', course: 'COURSE_B', homework_id: 10 } }), courses), '一份作业');
  });
});
