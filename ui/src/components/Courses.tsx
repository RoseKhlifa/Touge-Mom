import { useShallow } from 'zustand/react/shallow';
import type { Course, Exercise, Homework } from '../../../web/src/types';
import { deadline } from '../../../web/src/ui';
import {
  askStartAll, askStartCourse, askStartExam, askStartPicked, clearPicks, courseCache, loadCourses, openExternal, openHelp, openSettings,
  selectCourse, selectTask, setCourseTab, setTab, togglePick,
} from '../actions';
import { deadlineAt, pastDeadline, shortName, todayLine } from '../format';
import { Icon } from '../icons';
import { useApp, type CourseTab } from '../store';
import {
  anyRunning, attention, commonUrl, countCells, courseRunning, courseUrl, courseWork, exerciseReason, exerciseState, exerciseUrl,
  homeworkPickable, homeworkView, type CourseWork,
} from '../work';
import { CountCells, Legend, Mark, Spinner, tip } from './bits';

const useCourses = () => useApp(useShallow(state => ({
  courses: state.courses, coursesState: state.coursesState, coursesAt: state.coursesAt, details: state.details, failed: state.failed, jobs: state.jobs,
})));

const homeworksOf = (identifier: string): Homework[] | undefined => courseCache.peekHomeworks(identifier)?.data;
const exercisesOf = (identifier: string): Exercise[] | undefined => courseCache.peekExercises(identifier)?.data;

/** One square per required assignment: ticked, under way, needing attention, or past its deadline. */
function Squares({ course, work }: { course: Course; work: CourseWork }) {
  const jobs = useApp(state => state.jobs);
  const marks = attention(jobs, course.identifier);
  if (!work.shixun.length) return null;
  const state = (homework: Homework): string => {
    const mark = homeworkView(course.identifier, homework, jobs, marks).mark;
    return mark === 'todo' ? '' : mark;
  };
  return (
    <span className="ri-sq" role="img" aria-label={`${work.shixun.length} 份作业，完成 ${work.done} 份`}>
      {work.shixun.slice(0, 60).map(homework => <i key={homework.id} className={`sq ${state(homework)}`} />)}
    </span>
  );
}

function syncedAt(at: number): string {
  if (!at) return '';
  return new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hour12: false }).format(new Date(at));
}

export function CourseRail() {
  const { courses, coursesState, coursesAt, failed, jobs } = useCourses();
  const { selected, search } = useApp(useShallow(state => ({ selected: state.selected, search: state.search })));
  const work = new Map(courses.map(course => [course.identifier, courseWork(course, homeworksOf(course.identifier))]));
  const all = [...work.values()];
  const known = all.every(item => item.ready);
  const left = all.reduce((sum, item) => sum + item.todo.length, 0);
  const needle = search.trim().toLowerCase();
  const shown = courses.filter(course => !needle || course.name.toLowerCase().includes(needle));
  const running = anyRunning(jobs);
  // The seal says every listed assignment is done; work that closed before
  // it was finished is said as it is.
  const right = (count: number, ready: boolean, failedRead: boolean, total: number, done: number) => {
    if (!ready) return failedRead ? <span>没读到</span> : <Spinner />;
    if (count) return <>还差 <b className="num">{count}</b> 份</>;
    if (!total) return <span>没有未完成作业</span>;
    return done < total ? <span>剩下的已截止</span> : <span className="seal sm">完成</span>;
  };
  return (
    <aside className="rail" aria-label="课程列表">
      <div className="rail-top">
        <label className="search">
          <Icon name="search" />
          <input type="search" placeholder="搜索课程" value={search} autoComplete="off" aria-label="搜索课程" onChange={event => useApp.setState({ search: event.target.value })} />
        </label>
        <button type="button" className="ib" aria-label="刷新课程" disabled={coursesState === 'loading'} onClick={() => void loadCourses(true)}
          {...tip('刷新课程', `${coursesAt ? `上次刷新 ${syncedAt(coursesAt)} · ` : ''}F5`)}>
          {coursesState === 'loading' ? <Spinner /> : <Icon name="refresh" />}
        </button>
      </div>
      <div className="rail-list">
        <button type="button" className={`ri all${selected === 'all' ? ' is-on' : ''}`} onClick={() => selectCourse('all')}>
          <span className="ri-t">全部课程</span>
          <span className="ri-r">{courses.length ? right(left, known || left > 0, false, all.reduce((sum, item) => sum + item.shixun.length, 0), all.reduce((sum, item) => sum + item.done, 0)) : null}</span>
          <span className="ri-m">{running ? '正在做作业' : !courses.length ? (coursesState === 'error' ? '没读到课程' : '正在读课程…') : left ? '没做完的按截止时间排' : known ? '全部做完了' : '正在读每门课的作业…'}</span>
        </button>
        <div className="rl-sec"><span>我的课程</span><span className="num">{courses.length || ''}</span></div>
        {shown.map(course => {
          const item = work.get(course.identifier)!;
          const meta = [course.teacherName, course.studentCount !== undefined ? `${course.studentCount} 人` : '', course.ended ? '已结课' : item.ready ? `课程实验 ${item.shixun.length} 份` : ''].filter(Boolean).join(' · ');
          return (
            <button type="button" key={course.identifier} className={`ri${selected === course.identifier ? ' is-on' : ''}`} onClick={() => selectCourse(course.identifier)}>
              <span className="ri-t">{course.name}</span>
              <span className="ri-r">{right(item.todo.length, item.ready, Boolean(failed[`homeworks:${course.identifier}`]), item.shixun.length, item.done)}</span>
              <span className="ri-m">{meta || ' '}</span>
              <Squares course={course} work={item} />
            </button>
          );
        })}
        {courses.length && !shown.length ? <p className="rail-empty">没有找到这门课。</p> : null}
        {!courses.length && coursesState === 'ready' ? <p className="rail-empty">头歌上还没有你的课程。</p> : null}
      </div>
    </aside>
  );
}

function KeyNote() {
  const { missing, needsModel } = useApp(useShallow(state => ({ missing: Boolean(state.local && !state.local.model.configured), needsModel: Boolean(state.local?.model.needsModel) })));
  if (!missing) return null;
  return (
    <div className="snote">
      <Icon name="bang" />
      <span className="grow">{needsModel ? '还没选模型' : '还没设置模型'}：云端题库里有答案的关照常做，题库里没有的关会等你设置好。</span>
      <button type="button" className="btn sm ghost" onClick={() => openHelp('source')}>答案从哪来</button>
      <button type="button" className="btn sm" onClick={() => openSettings('model')}>去设置</button>
    </div>
  );
}

function dueText(homework: Homework): string {
  const due = deadline(homework.deadline);
  if (!due) return '';
  if (pastDeadline(homework)) return `已截止 ${due}`;
  return `${homework.lateSubmission ? '补交截止' : '截止'} ${due}`;
}

function HomeworkRow({ course, homework, tag = false, pickable = false }: { course: Course; homework: Homework; tag?: boolean; pickable?: boolean }) {
  const { jobs, picked } = useApp(useShallow(state => ({ jobs: state.jobs, picked: state.picked })));
  const view = homeworkView(course.identifier, homework, jobs, attention(jobs, course.identifier));
  const { mark, reason } = view;
  const { cells, note } = countCells(view);
  const done = mark === 'ok';
  const can = pickable && homeworkPickable(course, homework);
  const on = picked.includes(homework.id);
  const due = dueText(homework);
  return (
    <div className={`row${pickable ? ' pickable' : ''}${on ? ' sel' : ''}${mark === 'past' ? ' past' : ''}`}>
      <Mark state={mark} />
      <div className="row-main">
        <span className="row-t">{tag ? <span className="ctag">{shortName(course.name)}</span> : null}{homework.name}</span>
        <span className="row-m">
          {due ? <span className="num">{due}</span> : null}
          {homework.lateUnscored && done ? <>{due ? ' · ' : ''}截止后才通关，头歌这份不计分</> : null}
          {reason && !done ? <>{due ? ' · ' : ''}<span className="why">{reason}</span></> : null}
        </span>
      </div>
      <CountCells cells={cells} note={note} small={tag} />
      <span className="row-r">
        {done ? <span className="done">满分</span>
          : view.total !== undefined ? <><span className="num">{view.done} / {view.total}</span> 关</> : <span {...tip('还没读到要做几关', '刷新课程会再读一次')}>— 关</span>}
      </span>
      {pickable ? (can
        ? <button type="button" className={on ? 'box on' : 'box'} aria-label={`选中 ${homework.name}`} aria-pressed={on} onClick={() => togglePick(homework.id)} />
        : <span className="box-slot" />) : null}
    </div>
  );
}

function Coach() {
  const coach = useApp(state => state.coach);
  if (!coach) return null;
  return (
    <div className="coach in-main">
      <p><b>点这里开始。</b>程序开着就会一直做；关掉窗口，下次打开接着做。</p>
      <button type="button" className="btn sm" onClick={() => useApp.setState({ coach: false })}>知道了</button>
    </div>
  );
}

export function Overview() {
  const { courses, coursesState, jobs } = useCourses();
  const work = courses.map(course => ({ course, work: courseWork(course, homeworksOf(course.identifier)) }));
  const known = work.every(item => item.work.ready);
  const todo = work.flatMap(item => item.work.todo.map(homework => ({ course: item.course, homework })))
    .sort((a, b) => {
      const at = (homework: Homework): number => { const value = deadlineAt(homework); return Number.isFinite(value) ? value : Infinity; };
      return at(a.homework) - at(b.homework);
    });
  const busyCourses = work.filter(item => item.work.todo.length).length;
  const running = anyRunning(jobs);
  const nearest = todo.find(item => item.homework.deadline)?.homework;
  const total = work.reduce((sum, item) => sum + item.work.shixun.length, 0);
  const done = work.reduce((sum, item) => sum + item.work.done, 0);
  const act = running
    ? <button type="button" className="btn" onClick={() => { selectTask(running.id); setTab('progress'); }}><Icon name="tasks" />看进度</button>
    : todo.length || !known
      ? <button type="button" className="btn red" disabled={!courses.length} onClick={askStartAll}><Icon name="play" />完成全部作业</button>
      : <button type="button" className="btn" disabled={coursesState === 'loading'} onClick={() => void loadCourses(true)}><Icon name="refresh" />刷新课程</button>;
  const meta = !courses.length
    ? coursesState === 'error' ? '没读到课程，点右边的“刷新课程”再读一次。' : '正在读你的课程…'
    : todo.length
      ? <>还有 <span className="hl num">{todo.length} 份</span>作业没做完，在 <span className="num">{busyCourses}</span> 门课里。{nearest ? <>最近的截止：<span className="num">{deadline(nearest.deadline)}</span>。</> : null}{known ? null : ' 还有几门课在读。'}</>
      : known ? '没有要做的作业了。' : '正在读每门课的作业…';
  return (
    <section className="main" aria-label="全部课程">
      <div className="mh">
        <div className="mh-text">
          <span className="mh-eyebrow">{todayLine()}</span>
          <h2 className="mh-t">全部课程</h2>
          <p className="mh-m">{meta}</p>
        </div>
        <div className="mh-act">{act}{todo.length && !running ? <Coach /> : null}</div>
      </div>
      <div className="mb">
        <KeyNote />
        {todo.length ? (
          <div className="sheet">
            <div className="sh-h"><b>待办</b><span className="muted">按截止时间排 · 只做必做关卡，满分的会跳过</span></div>
            {todo.map(item => <HomeworkRow key={`${item.course.identifier}:${item.homework.id}`} course={item.course} homework={item.homework} tag />)}
          </div>
        ) : known && courses.length ? (
          <div className="sheet">
            <div className="empty">
              {done === total ? <span className="seal">全部<br />完成</span> : null}
              <p><b>{!total ? '现在没有要做的作业。' : done === total ? `${total} 份作业都做完了。` : '能做的都做完了，没做完的已经截止。'}</b><br />老师发了新作业，点一下“刷新课程”，再点“完成全部作业”就行。</p>
            </div>
          </div>
        ) : (
          <div className="loading" role="status"><Spinner />{coursesState === 'error' ? '没读到课程。' : '正在读作业…'}</div>
        )}
      </div>
    </section>
  );
}

function ListState({ failed, retry }: { failed: boolean; retry: () => void }) {
  return failed
    ? <div className="empty"><p>没读到这个列表。</p><button type="button" className="btn sm" onClick={retry}><Icon name="refresh" />再读一次</button></div>
    : <div className="loading" role="status"><Spinner />正在读…</div>;
}

export function CourseView({ course }: { course: Course }) {
  const { failed, jobs } = useCourses();
  const { ctab, picked, creating } = useApp(useShallow(state => ({ ctab: state.ctab, picked: state.picked, creating: state.creating })));
  const homeworks = homeworksOf(course.identifier);
  const exercises = exercisesOf(course.identifier);
  const work = courseWork(course, homeworks);
  const inRun = courseRunning(jobs, course.identifier);
  const left = work.todo.length;
  const chosen = (homeworks ?? []).filter(homework => picked.includes(homework.id) && homeworkPickable(course, homework));
  let act;
  if (inRun) act = <><span className="tag warn">正在做</span><button type="button" className="btn" onClick={() => { selectTask(inRun.id); setTab('progress'); }}><Icon name="tasks" />看进度</button></>;
  else if (chosen.length) act = <><button type="button" className="btn ghost" onClick={clearPicks}>清除</button><button type="button" className="btn red" disabled={creating} onClick={() => askStartPicked(course)}><Icon name="play" />只做选中的 {chosen.length} 份</button></>;
  else if (left || !work.ready) act = <button type="button" className="btn red" disabled={creating || course.ended} onClick={() => askStartCourse(course)}><Icon name="play" />完成这门课的作业</button>;
  else act = work.shixun.length && work.done === work.shixun.length ? <span className="seal sm">完成</span> : null;
  const meta = [course.teacherName, course.studentCount !== undefined ? `${course.studentCount} 人` : '', course.ended ? '已结课' : ''].filter(Boolean).join(' · ');
  const tabs: [CourseTab, string, number | null][] = [
    ['lab', '课程实验', homeworks ? work.shixun.length : null],
    ['doc', '图文作业', homeworks ? work.common.length : null],
    ['exam', '在线考试', exercises ? exercises.length : null],
  ];
  const reread = (kind: 'homeworks' | 'exercises') => () => {
    void (kind === 'homeworks' ? courseCache.getHomeworks(course.identifier, true) : courseCache.getExercises(course.identifier, true)).catch(() => {});
  };
  let body;
  if (ctab === 'exam') {
    body = !exercises ? <ListState failed={Boolean(failed[`exercises:${course.identifier}`])} retry={reread('exercises')} />
      : exercises.length ? exercises.map(exercise => <ExamRow key={exercise.id} course={course} exercise={exercise} />)
        : <div className="empty"><p>这门课没有在线考试。</p></div>;
  } else if (!homeworks) {
    body = <ListState failed={Boolean(failed[`homeworks:${course.identifier}`])} retry={reread('homeworks')} />;
  } else if (ctab === 'doc') {
    body = work.common.length ? work.common.map(homework => <CommonRow key={homework.id} course={course} homework={homework} />)
      : <div className="empty"><p>这门课没有图文作业。</p></div>;
  } else {
    body = work.shixun.length ? work.shixun.map(homework => <HomeworkRow key={homework.id} course={course} homework={homework} pickable={!inRun} />)
      : <div className="empty"><p>这门课没有课程实验。</p></div>;
  }
  return (
    <section className="main" aria-label={course.name}>
      <div className="mh">
        <div className="mh-text">
          <span className="mh-eyebrow">课程</span>
          <h2 className="mh-t">{course.name}</h2>
          <p className="mh-m">
            {meta ? `${meta} · ` : ''}
            {!work.ready ? '正在读作业…' : left ? <>还差 <span className="hl num">{left} 份</span></> : !work.shixun.length ? '没有课程实验' : work.done < work.shixun.length ? '剩下的已截止' : '课程实验都做完了'}
          </p>
        </div>
        <div className="mh-act">
          <button type="button" className="ib" aria-label="在头歌打开这门课" onClick={() => openExternal(courseUrl(course.identifier))} {...tip('在头歌打开这门课')}><Icon name="external" /></button>
          {act}
        </div>
      </div>
      <div className="mb">
        <KeyNote />
        <div className="folder" role="tablist">
          {tabs.map(([key, label, count]) => (
            <button key={key} type="button" role="tab" aria-selected={ctab === key} className={ctab === key ? 'is-on' : ''} onClick={() => setCourseTab(key)}>
              {label}{count === null ? null : <span className="num">{count}</span>}
            </button>
          ))}
        </div>
        <div className="sheet">{body}</div>
        {ctab === 'lab' && work.shixun.length ? <Legend>{inRun ? null : <span style={{ marginLeft: 'auto' }}>勾选几份，可以只做这几份</span>}</Legend> : null}
        {ctab === 'doc' && work.common.length ? <p className="legal">图文作业要你自己在头歌上写；这里只显示交没交，交了以后由老师批阅。</p> : null}
        {ctab === 'exam' && exercises?.length ? <p className="legal">在线考试要单独开始，不包含在“完成全部作业”里。</p> : null}
      </div>
    </section>
  );
}

function CommonRow({ course, homework }: { course: Course; homework: Homework }) {
  const submitted = homework.submissionStatus === 'submitted';
  const due = dueText(homework);
  return (
    <div className="row">
      <Mark state={submitted ? 'ok' : pastDeadline(homework) ? 'past' : 'todo'} />
      <div className="row-main">
        <span className="row-t">{homework.name}</span>
        <span className="row-m">{[homework.status, due].filter(Boolean).join(' · ')}</span>
      </div>
      <button type="button" className="link" onClick={() => openExternal(commonUrl(course.identifier, homework))}>在头歌查看<Icon name="external" /></button>
      <span className="row-r">{submitted ? <span className="done">已提交</span> : homework.submissionStatus === 'not_submitted' ? '没交' : <span {...tip('头歌没说交没交', '点“在头歌查看”看一眼')}>不清楚</span>}</span>
    </div>
  );
}

function ExamRow({ course, exercise }: { course: Course; exercise: Exercise }) {
  const { jobs, creating } = useApp(useShallow(state => ({ jobs: state.jobs, creating: state.creating })));
  const state = exerciseState(exercise);
  const running = jobs.some(job => job.request.scope === 'exercise' && 'exercise_id' in job.request && job.request.exercise_id === exercise.id && ['queued', 'running', 'waiting', 'processing'].includes(job.status));
  const due = deadline(exercise.deadline);
  const reason = exerciseReason(exercise);
  return (
    <div className="row">
      <Mark state={running ? 'now' : state.mark} />
      <div className="row-main">
        <span className="row-t">{exercise.name}</span>
        <span className="row-m">{[exercise.totalQuestions ? `${exercise.totalQuestions} 道题` : '', due ? `截止 ${due}` : ''].filter(Boolean).join(' · ')}{reason ? <>{exercise.totalQuestions || due ? ' · ' : ''}<span className={state.mark === 'warn' ? 'why' : ''}>{reason}</span></> : null}</span>
      </div>
      <span className="row-acts">
        {state.startable && !running ? <button type="button" className="btn sm" disabled={creating} onClick={() => askStartExam(course, exercise)}>开始</button> : null}
        <button type="button" className="link" onClick={() => openExternal(exerciseUrl(course.identifier, exercise))}>在头歌查看<Icon name="external" /></button>
      </span>
      <span className="row-r">{running ? '正在做' : exercise.submitted ? <span className="done">{state.label}</span> : state.label}</span>
    </div>
  );
}
