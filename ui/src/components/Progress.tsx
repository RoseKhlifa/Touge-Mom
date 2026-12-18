import { useEffect } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { autoRetryNotice, canCancelJob, canRetryJob, currentStage, jobHomeworks, jobProgress, jobTitle, pendingJob, serviceJob, serviceStatus } from '../../../web/src/jobs';
import type { AnswerJob, Course } from '../../../web/src/types';
import { askStop, openExternal, openSettings, retry, selectTask, setTab, watchJob } from '../actions';
import { clockOf, dayOf, secondsSince, stopwatch } from '../format';
import { useNow } from '../hooks';
import { Icon } from '../icons';
import { useApp } from '../store';
import { courseUrl, itemCause, itemMark, itemReason, jobCause, jobMark, jobWhy, levelCells } from '../work';
import { Legend, LevelCells, Mark, Spinner, tip } from './bits';

/** The tasks the progress page lists, newest first; collection runs are not tasks. */
function serviceJobs(jobs: AnswerJob[]): AnswerJob[] {
  return jobs.filter(serviceJob).sort((a, b) => (Date.parse(b.created_at) || 0) - (Date.parse(a.created_at) || 0));
}

/** The task shown: the one picked, else the one under way, else the newest. */
export function shownJob(jobs: AnswerJob[], taskSel: string): AnswerJob | undefined {
  const list = serviceJobs(jobs);
  return list.find(job => job.id === taskSel) ?? list.find(pendingJob) ?? list[0];
}

/** One line on how a task ended or how far it got. */
export function resultText(job: AnswerJob): string {
  const progress = jobProgress(job);
  const status = serviceStatus(job);
  const share = progress.unit === '份作业' ? '份' : progress.unit;
  const tally = progress.total ? `完成 ${progress.completed} / ${progress.total} ${share}` : '';
  if (pendingJob(job)) return progress.total ? `第 ${Math.min(progress.total, progress.completed + 1)} / ${progress.total} ${share}` : '正在安排';
  if (job.request.scope === 'exercise') return { submitted: '已交卷', awaiting_review: '已交卷 · 待公布成绩', graded: '成绩已公布' }[status as string] ?? (status === 'stopped' ? '已停止' : '这次没交卷');
  if (status === 'completed') return progress.total && progress.unit === '份作业' ? `${progress.total} 份全部完成` : '全部完成';
  if (status === 'stopped') return tally ? `已停止 · ${tally}` : '已停止';
  return tally || '这次没做完';
}

/** The code behind a cause the run could not name: small, for a bug report. */
function Cause({ code }: { code: string }) {
  return code ? <span className="cause num" {...tip('原因代码', '反馈问题时附上它')}>{code}</span> : null;
}

function levelTally(job: AnswerJob): { done: number; total: number } {
  const data = { ...(job.result ?? {}), ...(job.progress ?? {}) } as { total_levels?: number; completed_levels?: number };
  return { done: data.completed_levels ?? 0, total: data.total_levels ?? 0 };
}

export function ProgressRail() {
  const { jobs, taskSel, courses } = useApp(useShallow(state => ({ jobs: state.jobs, taskSel: state.taskSel, courses: state.courses })));
  const list = serviceJobs(jobs);
  const shown = shownJob(jobs, taskSel);
  const live = list.filter(pendingJob);
  const settled = list.filter(job => !pendingJob(job));
  const now = useNow(live.length > 0);
  const days: { day: string; items: AnswerJob[] }[] = [];
  for (const job of settled) {
    const day = dayOf(job.created_at);
    const group = days.find(item => item.day === day);
    if (group) group.items.push(job); else days.push({ day, items: [job] });
  }
  const mark = (job: AnswerJob) => {
    const value = jobMark(job);
    return value === 'ok' ? <span className="mk ok"><Icon name="tick" /></span>
      : value === 'off' ? <span className="mk off"><Icon name="stop" /></span>
        : <span className="mk warn"><Icon name="bang" /></span>;
  };
  return (
    <aside className="rail" aria-label="任务列表">
      <div className="rail-list" style={{ paddingTop: 6 }}>
        {live.length ? <div className="rl-sec"><span>正在做</span></div> : null}
        {live.map(job => {
          const { done, total } = levelTally(job);
          return (
            <button type="button" key={job.id} className={`ri${shown?.id === job.id ? ' is-on' : ''}`} onClick={() => selectTask(job.id)}>
              <span className="ri-t">{jobTitle(job, courses)}</span>
              <span className="ri-r"><span className="mk busy" /></span>
              <span className="ri-m">{total ? <>第 <span className="num">{done}</span> / <span className="num">{total}</span> 关 · </> : null}已用 <span className="num">{stopwatch(secondsSince(job.started_at || job.created_at, now))}</span></span>
              <span className="bar-mini"><i style={{ width: `${total ? Math.round(done * 100 / total) : 0}%` }} /></span>
            </button>
          );
        })}
        {days.map(group => (
          <div key={group.day}>
            <div className="rl-sec"><span>{group.day}</span></div>
            {group.items.map(job => (
              <button type="button" key={job.id} className={`ri${shown?.id === job.id ? ' is-on' : ''}`} onClick={() => selectTask(job.id)}>
                <span className="ri-t">{jobTitle(job, courses)}</span>
                <span className="ri-r">{mark(job)}</span>
                <span className="ri-m"><span className="num">{clockOf(job.started_at || job.created_at)}</span> · {resultText(job)}</span>
              </button>
            ))}
          </div>
        ))}
        {!list.length ? <p className="rail-empty" style={{ padding: '16px 10px' }}>还没有做过的任务。</p> : null}
      </div>
    </aside>
  );
}

function Actions({ job, courses }: { job: AnswerJob; courses: Course[] }) {
  const action = useApp(state => state.jobActions[job.id]);
  const course = job.request.scope !== 'all' && job.request.course ? courses.find(item => item.identifier === job.request.course) : undefined;
  const open = course ? <button type="button" className="btn ghost" onClick={() => openExternal(courseUrl(course.identifier))}>在头歌查看<Icon name="external" /></button> : null;
  if (action === 'cancel' || action === 'stopping') return <button type="button" className="btn" disabled><Spinner />正在停下</button>;
  if (action === 'retry') return <button type="button" className="btn red" disabled><Spinner />正在开始</button>;
  if (canCancelJob(job)) return <><button type="button" className="btn" onClick={() => askStop(job)}><Icon name="stop" />停下</button></>;
  if (canRetryJob(job)) {
    const stopped = serviceStatus(job) === 'stopped';
    return <><button type="button" className="btn red" onClick={() => retry(job)}><Icon name={stopped ? 'play' : 'restart'} />{stopped ? '接着做' : '重试没过的关'}</button>{open}</>;
  }
  return open;
}

export function TaskView() {
  const { jobs, taskSel, courses, detail, missingKey, needsModel } = useApp(useShallow(state => ({
    jobs: state.jobs, taskSel: state.taskSel, courses: state.courses, detail: state.jobDetail, missingKey: Boolean(state.local && !state.local.model.configured), needsModel: Boolean(state.local?.model.needsModel),
  })));
  const listed = shownJob(jobs, taskSel);
  const id = listed?.id ?? '';
  useEffect(() => (id ? watchJob(id) : undefined), [id]);
  const active = Boolean(listed && pendingJob(listed));
  const now = useNow(active);
  if (!listed) {
    return (
      <section className="main" aria-label="任务">
        <div className="mb"><div className="empty" style={{ paddingTop: 120 }}><p>还没有做过的任务。到“课程”页点“完成全部作业”开始。</p>
          <button type="button" className="btn" onClick={() => setTab('courses')}><Icon name="book" />去课程</button></div></div>
      </section>
    );
  }
  const job = detail && detail.id === listed.id ? detail : listed;
  const items = jobHomeworks(job);
  const { done, total } = levelTally(job);
  const started = job.started_at || job.created_at;
  const elapsed = active ? secondsSince(started, now) : secondsSince(started, Date.parse(job.updated_at) || Date.now());
  const meta = [
    started ? `${clockOf(started)} 开始` : '',
    elapsed >= 1 ? `${active ? '已用' : '用时'} ${stopwatch(elapsed)}` : '',
    total ? `${done} / ${total} 关` : '',
  ].filter(Boolean).join(' · ');
  const reason = active ? '' : jobWhy(job);
  const cause = active ? '' : jobCause(job);
  const retryAt = autoRetryNotice(job);
  const progress = job.progress ?? {};
  const stage = currentStage(job);
  return (
    <section className="main" aria-label="任务">
      <div className="mh">
        <div className="mh-text">
          <span className="mh-eyebrow">{active ? '正在做' : `${dayOf(job.created_at)} · ${resultText(job)}`}</span>
          <h2 className="mh-t">{jobTitle(job, courses)}</h2>
          <p className="mh-m">{meta}</p>
        </div>
        <div className="mh-act"><Actions job={job} courses={courses} /></div>
      </div>
      <div className="mb">
        {active && missingKey ? (
          <div className="snote"><Icon name="bang" /><span className="grow">{needsModel ? '还没选模型' : '还没设置模型'}：题库里没有答案的关会先等着。</span><button type="button" className="btn sm" onClick={() => openSettings('model')}>去设置</button></div>
        ) : null}
        {active ? (
          <div className="live">
            <span className="mk busy" />
            <span className="grow">{progress.current_title ? <><b>{progress.current_title}</b> · </> : null}<span className="stage-t">{stage || '正在安排'}</span></span>
            {total ? <span className="num">{done} / {total} 关</span> : null}
          </div>
        ) : reason || retryAt ? (
          <div className="snote"><Icon name="bang" /><span className="grow">{reason}{reason && retryAt ? '。' : ''}{retryAt ? `${retryAt}，做好的关不会重做。` : ''}<Cause code={cause} /></span></div>
        ) : null}
        {items.length ? (
          <>
            <div className="sheet">
              {items.map((item, index) => {
                const cells = levelCells(item, active);
                const why = itemReason(item, active);
                const cause = itemCause(item, active);
                const state = itemMark(item, active);
                const ok = cells.filter(cell => cell.state === 'ok').length;
                // Only a task over every course names each assignment's course; otherwise the title above does.
                const where = job.request.scope === 'all' ? item.course_name ?? '' : '';
                return (
                  <div className="row" key={`${item.homework_id ?? ''}:${item.title ?? ''}:${index}`}>
                    <Mark state={state} />
                    <div className="row-main">
                      <span className="row-t">{item.title || `第 ${index + 1} 份作业`}</span>
                      {where || why ? <span className="row-m">{where}{why ? <>{where ? ' · ' : ''}<span className="why">{why}</span><Cause code={cause} /></> : null}</span> : null}
                    </div>
                    <LevelCells cells={cells} />
                    <span className="row-r">{state === 'ok' ? <span className="done">满分</span> : cells.length ? <><span className="num">{ok} / {cells.length}</span> 关</> : ''}</span>
                  </div>
                );
              })}
            </div>
            <Legend />
          </>
        ) : (
          <div className="sheet"><div className="empty"><p>{active ? '进度会随任务推进更新。' : '这次没有留下逐份进度，做好的结果都保留着。'}</p></div></div>
        )}
      </div>
    </section>
  );
}
