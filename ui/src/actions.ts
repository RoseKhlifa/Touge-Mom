import { ApiRequestError } from '../../web/src/api';
import { CourseDetailsCache } from '../../web/src/course-cache';
import { canCancelJob, canRetryJob, jobTitle, pendingJob, serviceJob, serviceStatus } from '../../web/src/jobs';
import { modelTestText, yuan } from '../../web/src/local';
import type { AccountChange, AnswerJob, Course, Exercise, JobRequest, LocalAccount, LocalSettingsUpdate, LocalUpdate, ModelList, ModelTestResult, QuestionSpending, User } from '../../web/src/types';
import { api, links } from './api';
import { answerClose, shell, type CloseKind } from './env';
import type { HelpTopic } from './help';
import { useApp, type Confirm, type CourseTab, type Layer, type SettingsPage, type SkinMode, type Tab, type Toast } from './store';
import { courseWork, homeworkPickable } from './work';

const set = useApp.setState;
const get = useApp.getState;

/** Bumps on every sign-in and sign-out; replies to an older session are dropped. */
let session = 0;

export const resumeUnreachable = '暂时连不上头歌，没能自动登录。';

/** The homework and exam lists of each course, read in the background. */
export const courseCache = new CourseDetailsCache({
  homeworks: identifier => api.homeworks(identifier),
  exercises: async identifier => (await api.exercises(identifier)).items,
}, {
  onChange: event => set(state => {
    const key = `${event.kind}:${event.identifier}`;
    let failed = state.failed;
    if (event.state === 'error' && !failed[key]) failed = { ...failed, [key]: true };
    if (event.state === 'success' && failed[key]) { failed = { ...failed }; delete failed[key]; }
    return { details: state.details + 1, failed };
  }),
});

// ------------------------------------------------------------------ toasts

let toastSeq = 0;
/**
 * toast shows a note for ms milliseconds, or until closed when ms is 0. A
 * note with a tag replaces the one with the same tag.
 */
export function toast(text: string, kind: Toast['kind'] = 'ok', ms = 3600, action?: Toast['action'], tag?: string): void {
  const id = ++toastSeq;
  set(state => ({ toasts: [...state.toasts.filter(item => !tag || item.tag !== tag), { id, text, kind, action, tag }].slice(-3) }));
  if (ms > 0) window.setTimeout(() => dismissToast(id), ms);
}
export function dismissToast(id: number): void {
  set(state => ({ toasts: state.toasts.filter(item => item.id !== id) }));
}
function dismissTagged(tag: string): void {
  set(state => ({ toasts: state.toasts.filter(item => item.tag !== tag) }));
}

// ------------------------------------------------------------------ layers

export function openLayer(layer: Layer): void {
  set(state => ({ fly: null, layers: [...state.layers.filter(item => item.kind === 'confirm' || item.kind !== layer.kind), layer] }));
}
export function closeLayer(): void {
  const { layers, restarting, local } = get();
  const top = layers[layers.length - 1];
  if (!top || (top.kind === 'update' && (restarting || updateHolds(local?.update)))) return;
  set({ layers: layers.slice(0, -1) });
}
/**
 * A required update keeps its window open, Escape and a click beside it
 * included: this version can no longer be used. An attempt that failed lets
 * it go, with the release page to download from.
 */
export function updateHolds(update: LocalUpdate | null | undefined): boolean {
  return Boolean(update?.required) && update?.state !== 'error';
}
export function confirm(question: Omit<Confirm, 'kind'>): void {
  if (question.tag) set(state => ({ layers: state.layers.filter(layer => layer.kind !== 'confirm' || layer.tag !== question.tag) }));
  openLayer({ kind: 'confirm', ...question });
}

/**
 * The program's question when the window is closed while jobs run
 * (onCloseQuestion): the first time, whether closing keeps it at work in the
 * tray, which is remembered; after choosing to be asked, whether to quit.
 */
export function askClose(kind: CloseKind): void {
  const mac = shell === 'mac', run = get().local?.background;
  const told = run?.notify && !run.noticesOff ? '，做完会通知你' : '';
  if (kind === 'tray') {
    confirm({
      tag: 'close', icon: 'tray', title: '头歌妈妈还在做作业',
      lead: mac ? `关掉窗口后，头歌妈妈在后台接着做作业${told}。` : `关掉窗口后，头歌妈妈收进右下角的托盘，接着做作业${told}。`,
      facts: [
        mac ? '点程序坞里的头歌妈妈，或者菜单栏里的图标，可以再打开窗口' : '点托盘里的图标，可以再打开窗口',
        '现在退出的话，作业先暂停，下次打开头歌妈妈并登录后接着做',
        '选好就记下了，以后可以在“设置 → 通知与运行”里改',
      ],
      confirm: mac ? '在后台接着做' : '收进托盘',
      alt: { label: '退出', run: () => answerClose('tray', 'quit') },
      run: () => answerClose('tray', 'tray'),
    });
    return;
  }
  confirm({
    tag: 'close', icon: 'out', title: '还有作业正在做', warn: true,
    lead: '退出后这些作业会暂停，下次打开头歌妈妈并登录后自动接着做，已经完成的关卡不受影响。',
    confirm: '退出', cancel: '继续做作业',
    run: () => answerClose('quit', 'quit'),
  });
}
/** Settings open at a page; anything above them closes. */
export function openSettings(page?: SettingsPage): void {
  set(state => {
    const open = state.layers.some(layer => layer.kind === 'settings');
    return {
      fly: null,
      settingsPage: page ?? (open ? state.settingsPage : 'model'),
      layers: open ? state.layers.filter(layer => layer.kind === 'settings') : [...state.layers, { kind: 'settings' }],
    };
  });
}
/** 版本历史: what each version changed, the ones an update brings on top. */
export function openHistory(): void {
  openLayer({ kind: 'history' });
}
export function openHelp(topic: HelpTopic = 'source'): void {
  set({ helpTopic: topic });
  openLayer({ kind: 'help' });
}
export function toggleFly(fly: 'model' | 'acct'): void {
  set(state => ({ fly: state.fly === fly ? null : fly }));
}

export function setSkin(mode: SkinMode): void {
  try { localStorage.setItem('tm-skin', mode); } catch { /* The choice lasts this run only. */ }
  set({ skinMode: mode });
}

/** Outside pages open in the system browser; the window shows only the client. */
export function openExternal(url: string): void {
  void api.openExternal(url).catch(() => { window.open(url, '_blank', 'noopener,noreferrer'); });
}

// ------------------------------------------------------------------ session

/** boot asks the service who is signed in, after the last account's automatic sign-in. */
export async function boot(): Promise<void> {
  const mine = ++session;
  // A plain browser has no client settings; a later try keeps what the first read.
  let local = get().local;
  try { local = await api.localSettings(); } catch { /* Kept as it was. */ }
  if (mine !== session) return;
  set({ local, firstRun: local && !local.firstRunAcknowledged ? 1 : 0 });
  if (local) {
    announceUpdateResult(local.update);
    firstUpdate(local.update);
    if (local.model.configured) void testModel(true);
  }
  let note = '';
  if (local) {
    let status = 'none';
    try { status = await api.resumeLogin(); } catch { /* Nothing to reopen. */ }
    if (mine !== session) return;
    if (status === 'expired') note = '上次的登录已经失效，请重新登录。';
    else if (status === 'unreachable') note = resumeUnreachable;
  }
  try {
    const user = await api.me();
    if (mine !== session) return;
    signedIn(user);
  } catch {
    if (mine !== session) return;
    set({ phase: 'signedOut', signInNote: note });
  }
}

/** retryResume tries the automatic sign-in again after Educoder could not be reached. */
export async function retryResume(): Promise<void> {
  set({ phase: 'starting', signInNote: '' });
  await boot();
}

/**
 * signedIn starts the window on an account from nothing: what it showed for
 * the account before (its courses, tasks, failed reads, a start or a task
 * action under way) belongs to that account and goes, so a switch never shows
 * one account's work under another's name.
 */
export function signedIn(user: User): void {
  session++;
  courseCache.clear();
  window.clearTimeout(jobsTimer);
  window.clearTimeout(detailTimer);
  const { firstRun, local } = get();
  set({
    phase: 'signedIn', user, signInNote: '', signInPick: null, tab: 'courses', selected: 'all', ctab: 'lab', picked: [], search: '', taskSel: '', jobDetail: null,
    courses: [], coursesState: 'idle', coursesAt: 0, failed: {}, jobs: [], creating: false, jobActions: {}, layers: [], fly: null,
    // The first run asks for a model key next, unless one is set already.
    firstRun: firstRun === 1 ? (local?.model.configured ? 0 : 2) : firstRun,
  });
  if (firstRun === 1 && local?.model.configured) void saveLocal({ first_run_acknowledged: true });
  void loadCourses();
  void loadJobs();
  void refreshLocal();
}

/** finishFirstRun leaves the first run's model step, with or without a key. */
export function finishFirstRun(): void {
  set({ firstRun: 0, coach: true });
  void saveLocal({ first_run_acknowledged: true });
}

function resetSession(note = ''): void {
  session++;
  courseCache.clear();
  window.clearTimeout(jobsTimer);
  window.clearTimeout(detailTimer);
  set({
    phase: 'signedOut', user: null, signInNote: note, courses: [], coursesState: 'idle', failed: {}, jobs: [], jobDetail: null, taskSel: '',
    layers: [], fly: null, selected: 'all', ctab: 'lab', picked: [], tab: 'courses', search: '', creating: false, jobActions: {}, coach: false,
  });
}

export function logout(): void {
  resetSession();
  void api.logout().catch(() => { /* The window has dropped the account already. */ }).then(() => refreshLocal());
}

export function askLogout(): void {
  const running = get().jobs.some(job => serviceJob(job) && pendingJob(job));
  confirm({
    icon: 'out', title: '退出登录？', warn: true, confirm: '退出登录',
    lead: `${running ? '正在做的作业不会停，会在后台接着做完。' : ''}${get().local ? '退出以后，下次打开不会自动登录这个账号。' : '退出以后要重新登录才能接着用。'}`,
    run: logout,
  });
}

// ------------------------------------------------------------------ saved accounts

/** The sign-in answers that mean the student has to sign in as the account again. */
const signInAgain = ['SIGN_IN_NEEDED', 'SIGN_IN_EXPIRED', 'PASSWORD_REFUSED'];
export const mustSignIn = (error: unknown): boolean => error instanceof ApiRequestError && signInAgain.includes(error.code ?? '');

/** What to tell the student when what was kept for an account does not sign it in. */
export function signInAgainText(error: unknown, account: LocalAccount): string {
  const code = error instanceof ApiRequestError ? error.code : '';
  if (code === 'PASSWORD_REFUSED') return '记住的密码登录不上了，可能改过密码，请重新输入。';
  const how = account.way === 'sms' ? '请用手机验证码登录' : account.way === 'wechat' ? '请用微信扫码登录' : '请输入密码';
  return code === 'SIGN_IN_EXPIRED' ? `这个账号的登录已经失效，${how}。` : `${how}。`;
}

/**
 * switchAccount signs the window in as another saved account. One with a
 * remembered password signs in with what is kept for it; for any other, and
 * when what is kept no longer works, the sign-in page opens on the account
 * to type its password. The account left keeps its jobs going.
 */
export async function switchAccount(id: string): Promise<void> {
  const { jobs, user, local } = get();
  const running = jobs.some(job => serviceJob(job) && pendingJob(job));
  const target = local?.accounts.find(account => account.id === id);
  set({ fly: null, layers: [] });
  if (!target?.password) {
    set({ signInPick: id });
    resetSession();
    if (running && user) toast(`${user.name} 正在做的作业会在后台接着做完。`, 'info', 5000);
    void api.leaveAccount().catch(() => { /* The window has dropped the account already. */ }).then(() => refreshLocal());
    return;
  }
  toast(`正在切换到 ${target.name}…`, 'info', 2500);
  const mine = session;
  try {
    await api.useAccount(id);
  } catch (error) {
    if (mine !== session) return;
    if (mustSignIn(error)) {
      // The sign-in page opens on the account, with how to sign it in.
      set({ signInPick: id });
      resetSession(signInAgainText(error, target));
      void refreshLocal();
      return;
    }
    // The service has not switched: the window stays on the account it shows.
    toast(`没能切换账号：${message(error, '请稍后再试')}`, 'warn', 5000);
    void refreshLocal();
    return;
  }
  // The service works as the new account from here on. If the window cannot
  // learn who that is, it must not keep showing the old one, whose buttons
  // would start work for the new: it opens the sign-in page on the account.
  try {
    const next = await api.me();
    if (mine !== session) return;
    signedIn(next);
    toast(running && user ? `已经切换到 ${next.name}。${user.name} 正在做的作业会在后台接着做完。` : `已经切换到 ${next.name}。`, 'ok', running ? 6000 : 3600);
  } catch (error) {
    if (mine !== session) return;
    set({ signInPick: id });
    resetSession(mustSignIn(error) ? signInAgainText(error, target) : `已经换到 ${target.name}，但没读到账号信息：${message(error, '请稍后再试')}。重新登录一下就好。`);
    void refreshLocal();
  }
}

/** addAccount opens an empty sign-in page; the account the window leaves keeps what is kept for it. */
export function addAccount(): void {
  set({ signInPick: '' });
  resetSession();
  void api.leaveAccount().catch(() => { /* The window has dropped the account already. */ }).then(() => refreshLocal());
}

/** forgetAccount deletes an account from the list, with its remembered password. */
export async function forgetAccount(account: LocalAccount): Promise<void> {
  try {
    set({ local: await api.forgetAccount(account.id) });
    toast(`已经把 ${account.name} 从账号列表里删掉了。`);
  } catch (error) {
    toast(message(error, '没能删除，请稍后再试'), 'warn', 5000);
  }
}

/** changeAccount changes what is kept for an account: its automatic sign-in, or its password. */
export async function changeAccount(account: LocalAccount, change: AccountChange, done: string): Promise<void> {
  set({ saving: true });
  try {
    set({ local: await api.updateAccount(account.id, change) });
    toast(done);
  } catch (error) {
    toast(message(error, '保存失败，请稍后重试'), 'warn', 5000);
  } finally {
    set({ saving: false });
  }
}

/** expired signs the student out when Educoder ended the session; it reports whether it did. */
function expired(error: unknown): boolean {
  if (!(error instanceof ApiRequestError) || !error.isSessionExpired) return false;
  resetSession('登录已过期，请重新登录。');
  return true;
}

const message = (error: unknown, fallback: string): string => error instanceof ApiRequestError ? error.message : fallback;

// ------------------------------------------------------------------ pages

export function setTab(tab: Tab): void {
  set({ tab, fly: null });
}
export function selectCourse(identifier: string): void {
  set({ selected: identifier, ctab: 'lab', picked: [] });
  if (identifier === 'all') return;
  void courseCache.getHomeworks(identifier).catch(() => {});
  void courseCache.getExercises(identifier).catch(() => {});
}
export function setCourseTab(ctab: CourseTab): void {
  set({ ctab });
}
export function selectTask(id: string): void {
  if (get().taskSel === id) return;
  set({ taskSel: id, jobDetail: null });
}
export function togglePick(homeworkId: number): void {
  set(state => ({ picked: state.picked.includes(homeworkId) ? state.picked.filter(id => id !== homeworkId) : [...state.picked, homeworkId] }));
}
export function clearPicks(): void {
  set({ picked: [] });
}

// ------------------------------------------------------------------ courses and jobs

export async function loadCourses(force = false): Promise<void> {
  const mine = session;
  set({ coursesState: 'loading' });
  try {
    const courses = await api.courses();
    if (mine !== session) return;
    set({ courses, coursesState: 'ready', coursesAt: Date.now() });
    const identifiers = courses.map(course => course.identifier);
    if (!force) courseCache.prefetch(identifiers);
    else {
      for (const identifier of identifiers) {
        void courseCache.getHomeworks(identifier, true).catch(() => {});
        void courseCache.getExercises(identifier, true).catch(() => {});
      }
      toast(`课程刷新好了：${courses.length} 门课。`);
    }
  } catch (error) {
    if (mine !== session || expired(error)) return;
    set({ coursesState: 'error' });
    toast(`没读到课程：${message(error, '请稍后再试')}`, 'warn', 5000);
  }
}

let jobsTimer = 0;
/** The tasks are read every 3 s while one is under way, else every 30 s. */
export async function loadJobs(): Promise<void> {
  const mine = session;
  window.clearTimeout(jobsTimer);
  try {
    const list = await api.jobs();
    if (mine !== session) return;
    const before = get().jobs;
    const jobs = (list.jobs ?? []).map(job => {
      // The list leaves out each level; keep the shown task's detail while it is as new.
      const detail = get().jobDetail;
      return detail && detail.id === job.id && Date.parse(detail.updated_at) >= Date.parse(job.updated_at) ? detail : job;
    });
    set(state => {
      const jobActions = { ...state.jobActions };
      for (const job of jobs) if (jobActions[job.id] === 'stopping' && !pendingJob(job)) delete jobActions[job.id];
      return { jobs, jobActions };
    });
    settled(before, jobs);
  } catch (error) {
    if (mine !== session || expired(error)) return;
  }
  if (mine !== session) return;
  jobsTimer = window.setTimeout(() => void loadJobs(), get().jobs.some(pendingJob) ? 3000 : 30_000);
}

/** settled tells about the tasks that ended since the last read and re-reads their courses. */
function settled(before: AnswerJob[], after: AnswerJob[]): void {
  const courses = get().courses;
  for (const job of after) {
    const previous = before.find(item => item.id === job.id);
    if (!previous || !pendingJob(previous) || pendingJob(job) || !serviceJob(job)) continue;
    const targets = job.request.scope === 'all' ? courses.map(course => course.identifier) : [job.request.course ?? ''];
    for (const identifier of targets.filter(Boolean)) {
      void courseCache.refreshHomeworksAfterPending(identifier).catch(() => {});
      if (job.request.scope === 'exercise') void courseCache.getExercises(identifier, true).catch(() => {});
    }
    const title = jobTitle(job, courses);
    const status = serviceStatus(job);
    if (status === 'completed') toast(`做完了：${title}。`, 'ok', 6000);
    else if (status === 'stopped') toast(`已经停下：${title}。做完的关都保留着。`, 'info', 5000);
    else if (status === 'support') toast(`${title}：有的作业需要注意，打开进度看原因。`, 'warn', 7000, { label: '看进度', run: () => { selectTask(job.id); setTab('progress'); } });
  }
}

let detailTimer = 0;
let watched = '';
/** watchJob reads the shown task with every level, every 3 s while it is under way. */
export function watchJob(id: string): () => void {
  watched = id;
  void loadJobDetail(id);
  return () => { if (watched === id) { watched = ''; window.clearTimeout(detailTimer); } };
}
async function loadJobDetail(id: string): Promise<void> {
  window.clearTimeout(detailTimer);
  const mine = session;
  try {
    const job = await api.job(id);
    if (mine !== session || watched !== id) return;
    set(state => ({ jobDetail: job, jobs: state.jobs.map(item => item.id === job.id ? job : item) }));
    if (!pendingJob(job)) return;
  } catch (error) {
    if (mine !== session || expired(error)) return;
  }
  if (mine === session && watched === id) detailTimer = window.setTimeout(() => void loadJobDetail(id), 3000);
}

/**
 * Keys of requests whose answer did not arrive, because the connection failed:
 * trying the same again soon reuses the key, so nothing is made twice. Any
 * refusal from the service settles the key, and a key is reused for a few
 * minutes only; later, the same request is a new task.
 */
const pendingKeys = new Map<string, { key: string; at: number }>();
const keyReuse = 5 * 60_000;

async function createJobs(requests: JobRequest[], started: string): Promise<void> {
  if (get().creating || !requests.length) return;
  const mine = session;
  set({ creating: true, coach: false });
  const results = await Promise.allSettled(requests.map(request => {
    const target = JSON.stringify(request);
    const kept = pendingKeys.get(target);
    const entry = kept && Date.now() - kept.at < keyReuse ? kept : { key: crypto.randomUUID(), at: Date.now() };
    pendingKeys.set(target, entry);
    return api.createJob({ ...request, idempotency_key: entry.key }).then(job => { pendingKeys.delete(target); return job; }, (error: unknown) => {
      if (error instanceof ApiRequestError && error.status >= 400) pendingKeys.delete(target);
      throw error;
    });
  }));
  // The window moved to another account meanwhile, which reset what it
  // shows, this flag included; the jobs belong to the account they were made for.
  if (mine !== session) return;
  const made = results.flatMap(result => result.status === 'fulfilled' && result.value?.id ? [result.value] : []);
  const refused = results.flatMap(result => result.status === 'rejected' ? [result.reason as unknown] : []);
  if (refused.some(expired)) return;
  set(state => ({
    creating: false, picked: [],
    jobs: [...made, ...state.jobs.filter(job => !made.some(item => item.id === job.id))],
    ...(made.length ? { tab: 'progress' as const, taskSel: made[0].id, jobDetail: null } : {}),
  }));
  if (!refused.length) toast(started);
  else if (made.length) toast(`开始了 ${made.length} 份，另外 ${refused.length} 份没开始：${message(refused[0], '请稍后再试')}`, 'warn', 7000);
  else toast(`没能开始：${message(refused[0], '请稍后再试')}`, 'warn', 7000);
  void loadJobs();
}

function startFacts(): string[] {
  const local = get().local;
  const limit = local?.spending.questionLimitFen ?? 0;
  const model = !local || local.model.configured
    ? `没有答案的请 AI 做，${limit > 0 ? `每道题最多花 ${yuan(limit)} 元` : '每道题不设花费上限'}。`
    : local.model.needsModel ? '还没选模型：题库里没有答案的关会先等着。' : '还没设置模型：题库里没有答案的关会先等着。';
  const closing = !local?.background?.closeToTray ? '退出程序以后，下次打开接着做。' : shell === 'mac' ? '关掉窗口也会在后台接着做。' : '关掉窗口也会收进托盘接着做。';
  return ['云端题库里有答案的关直接用，不花钱。', model, '已经满分的关会跳过，选做的关不做。', `程序开着就会一直做；${closing}`];
}
const startLabel = (): string => get().local && !get().local?.model.configured ? '只做题库里有答案的' : '开始做';
const busy = (text: string): boolean => {
  if (get().creating) return true;
  if (get().jobs.some(job => serviceJob(job) && pendingJob(job) && job.request.scope !== 'exercise')) {
    toast(text, 'warn');
    return true;
  }
  return false;
};

export function askStartAll(): void {
  if (busy('已经有一个任务在做，做完再开始新的。')) return;
  const { courses } = get();
  const work = courses.map(course => courseWork(course, courseCache.peekHomeworks(course.identifier)?.data));
  const known = work.every(item => item.ready);
  const left = work.reduce((sum, item) => sum + item.todo.length, 0);
  const many = work.filter(item => item.todo.length).length;
  confirm({
    icon: 'play', title: known && left ? `开始做${many > 1 ? ` ${many} 门课的` : ''} ${left} 份作业？` : '完成全部作业？',
    lead: '全部课程里没做完的必做作业。', facts: startFacts(), confirm: startLabel(),
    run: () => void createJobs([{ scope: 'all', mode: 'submit' }], '开始做了。可以去做别的事，进度在这里看。'),
  });
}

export function askStartCourse(course: Course): void {
  if (busy('已经有一个任务在做，做完再开始新的。')) return;
  const work = courseWork(course, courseCache.peekHomeworks(course.identifier)?.data);
  confirm({
    icon: 'play', title: work.ready && work.todo.length ? `开始做 ${work.todo.length} 份作业？` : '完成这门课的作业？',
    lead: course.name, facts: startFacts(), confirm: startLabel(),
    run: () => void createJobs([{ scope: 'course', course: course.identifier, mode: 'submit' }], '开始做了。可以去做别的事，进度在这里看。'),
  });
}

export function askStartPicked(course: Course): void {
  if (busy('已经有一个任务在做，做完再开始新的。')) return;
  const list = courseCache.peekHomeworks(course.identifier)?.data ?? [];
  const picked = list.filter(homework => get().picked.includes(homework.id) && homeworkPickable(course, homework));
  if (!picked.length) { clearPicks(); return; }
  confirm({
    icon: 'play', title: `开始做选中的 ${picked.length} 份作业？`,
    lead: `${course.name}：${picked.map(homework => homework.name).join('、')}`, facts: startFacts(), confirm: startLabel(),
    run: () => void createJobs(picked.map(homework => ({ scope: 'homework', course: course.identifier, homework_id: homework.id, mode: 'submit' })),
      picked.length > 1 ? `开始做了，${picked.length} 份作业各是一个任务。` : '开始做了。可以去做别的事，进度在这里看。'),
  });
}

export function askStartExam(course: Course, exercise: Exercise): void {
  if (get().creating) return;
  confirm({
    icon: 'play', title: '开始这场考试？', lead: `${course.name} · ${exercise.name}`,
    facts: ['整场考试做完后交卷，成绩以头歌公布为准。', '考试要单独开始，不包含在“完成全部作业”里。'], confirm: '开始',
    run: () => void createJobs([{ scope: 'exercise', course: course.identifier, exercise_id: exercise.id, mode: 'submit' }], '开始做这场考试了。'),
  });
}

export function askStop(job: AnswerJob): void {
  if (!canCancelJob(job) || get().jobActions[job.id]) return;
  confirm({
    icon: 'stop', title: '停下这次任务？', warn: true, confirm: '停下', cancel: '继续做',
    lead: '已经做完的关会保留。停下以后可以接着做，做过的会跳过。',
    run: () => void jobAction(job, 'cancel'),
  });
}

export function retry(job: AnswerJob): void {
  if (!canRetryJob(job) || get().jobActions[job.id]) return;
  void jobAction(job, 'retry');
}

async function jobAction(job: AnswerJob, action: 'retry' | 'cancel'): Promise<void> {
  const mine = session;
  set(state => ({ jobActions: { ...state.jobActions, [job.id]: action } }));
  try {
    const next = action === 'retry' ? await api.retryJob(job.id) : await api.cancelJob(job.id);
    if (mine !== session) return;
    set(state => {
      const jobActions = { ...state.jobActions };
      delete jobActions[job.id];
      if (action === 'cancel' && pendingJob(next)) jobActions[next.id] = 'stopping';
      return { jobActions, jobs: [next, ...state.jobs.filter(item => item.id !== next.id)], taskSel: next.id, jobDetail: null };
    });
    if (action === 'retry') toast(serviceStatus(job) === 'stopped' ? '接着做了，做好的关会跳过。' : '开始重试没过的关，做好的关会跳过。');
    else if (!pendingJob(next)) toast('已经停下。做完的关都保留着。');
  } catch (error) {
    if (mine !== session || expired(error)) return;
    set(state => { const jobActions = { ...state.jobActions }; delete jobActions[job.id]; return { jobActions }; });
    toast(action === 'retry' ? `没能开始：${message(error, '请稍后再试')}` : `没能停下：${message(error, '请稍后再试')}`, 'warn', 6000);
  }
  void loadJobs();
}

// ------------------------------------------------------------------ client settings

export async function refreshLocal(): Promise<void> {
  if (!get().local) return;
  try { set({ local: await api.localSettings() }); } catch { /* Keep what the page shows. */ }
}

/** saveLocal saves client settings and says done on success; it reports whether it saved. */
let saves: Promise<unknown> = Promise.resolve();
/** saveLocal saves settings; one made while another is under way follows it, so none is lost. */
export function saveLocal(update: LocalSettingsUpdate, done = ''): Promise<boolean> {
  const run = async (): Promise<boolean> => {
    set({ saving: true });
    if (update.api_key !== undefined || update.clear_api_key || update.model_base_url !== undefined || update.model !== undefined) set({ modelTest: null });
    try {
      set({ local: await api.updateLocalSettings(update) });
      if (done) toast(done);
      return true;
    } catch (error) {
      toast(message(error, '保存失败，请稍后重试'), 'warn', 5000);
      return false;
    } finally {
      set({ saving: false });
    }
  };
  const next = saves.then(run);
  saves = next.catch(() => undefined);
  return next;
}

/**
 * testModel checks the key with the model service: DeepSeek's balance, or
 * another service's models; quiet tells only the page.
 */
export async function testModel(quiet = false): Promise<ModelTestResult | null> {
  if (get().testing) return null;
  set({ testing: true });
  let result: ModelTestResult;
  try { result = await api.testLocalModel(); } catch { result = { ok: false, error: 'network', balances: [], listed: false, models: 0, missing: false }; }
  set({ testing: false, modelTest: result, modelTestAt: Date.now() });
  if (!quiet) toast(modelTestText(result), result.ok ? 'ok' : 'warn', 5000);
  return result;
}

/**
 * listModels asks a model service which models it has, with the key typed or,
 * for the saved address, the saved key; a failure comes back as what to say.
 */
export async function listModels(baseUrl: string, apiKey: string): Promise<ModelList | string> {
  try { return await api.listLocalModels(baseUrl, apiKey); } catch (error) { return message(error, '没能获取模型，请稍后再试'); }
}

/** loadSpending reads the spending log; a failure comes back as what to say. */
export async function loadSpending(): Promise<QuestionSpending[] | string> {
  try { return await api.localSpending(100); } catch (error) { return message(error, '暂时读不到花费记录'); }
}

// ------------------------------------------------------------------ updates

let updateTimer = 0;
/** The last check this window has shown: what each check finds shows once. */
let shownCheck = 0;
let lastUpdateState = '';
/**
 * The updater is asked every minute; every second while it checks or
 * restarts, and twice a second while it downloads, for the progress bar.
 */
function scheduleUpdate(): void {
  window.clearTimeout(updateTimer);
  const update = get().local?.update;
  if (!update || update.state === 'off') return;
  const wait = update.state === 'downloading' ? 500 : update.state === 'checking' || update.restarting ? 1000 : 60_000;
  updateTimer = window.setTimeout(() => void loadUpdate(), wait);
}
function updateShown(): boolean {
  return get().layers.some(layer => layer.kind === 'update');
}
/** The updater's state as read now: shown, with what changed announced. */
function showUpdate(update: LocalUpdate): void {
  const local = get().local;
  if (!local) return;
  if (JSON.stringify(update) !== JSON.stringify(local.update)) set({ local: { ...local, update } });
  const before = lastUpdateState;
  lastUpdateState = update.state;
  if (update.check > shownCheck) {
    shownCheck = update.check;
    announceCheck(update);
  }
  // A download that ended with its window closed.
  if (before === 'downloading' && !updateShown()) {
    if (update.state === 'ready') toast(`v${update.version} 已下载完成。`, 'ok', 0, { label: '立即安装', run: () => void applyUpdate() }, 'update');
    else if (update.state === 'error') toast(update.reason || '下载更新失败，请检查网络后重试。', 'warn', 0, { label: '重试', run: () => void downloadUpdate() }, 'update');
  }
  // A restart that did not happen.
  if (get().restarting && !update.restarting && update.reason) {
    set({ restarting: false });
    toast(update.reason, 'warn', 6000);
  }
  scheduleUpdate();
}
/**
 * What a check found, shown once. The check when the program starts and the
 * one the student asked for open the update window; the hourly one leaves a
 * note to open it. A skipped version shows again only when it must be
 * installed.
 */
function announceCheck(update: LocalUpdate): void {
  const found = update.state === 'available' || update.state === 'manual';
  if (update.origin === 'manual') {
    if (found) openUpdate();
    else if (update.state === 'up_to_date') toast(`已经是最新版本 v${update.current}。`);
    else if (update.state === 'error') toast(update.reason || '检查更新失败，请检查网络后重试。', 'warn', 6000, { label: '重试', run: () => void checkUpdate() });
    return;
  }
  if (!found || (!update.required && get().skipped === update.version)) return;
  if (update.required || update.origin === 'start') openUpdate();
  else toast(`发现新版本 v${update.version}。`, 'info', 0, { label: '查看', run: openUpdate }, 'update');
}
/** The window's first read: a check the student asked for before it opened is not announced again. */
function firstUpdate(update: LocalUpdate | null): void {
  if (!update) return;
  if (update.origin === 'manual') shownCheck = update.check;
  lastUpdateState = update.state;
  showUpdate(update);
}
async function loadUpdate(): Promise<void> {
  try { showUpdate(await api.localUpdate()); } catch { scheduleUpdate(); }
}
export function openUpdate(): void {
  dismissTagged('update');
  openLayer({ kind: 'update' });
}
export async function checkUpdate(): Promise<void> {
  const update = get().local?.update;
  if (!update || update.state === 'off') { openExternal(links.releases); return; }
  if (update.state === 'available' || update.state === 'manual' || update.state === 'downloading' || update.state === 'ready') { openUpdate(); return; }
  if (update.state === 'checking') return;
  toast('正在检查更新…', 'info', 1500);
  try { showUpdate(await api.checkUpdate()); } catch { scheduleUpdate(); }
}
/** Downloads what the last check found, or tries again after a download failed. */
export async function downloadUpdate(): Promise<void> {
  dismissTagged('update');
  try { showUpdate(await api.downloadUpdate()); } catch (error) {
    toast(message(error, '没能开始下载，请稍后再试'), 'warn', 5000);
    void loadUpdate();
  }
}
export async function cancelUpdate(): Promise<void> {
  try { showUpdate(await api.cancelUpdate()); } catch { void loadUpdate(); return; }
  toast('已取消下载。下次接着已经下好的部分下。');
}
/** 后台下载: the window closes and the download goes on; its end is announced. */
export function updateInBackground(): void {
  set(state => ({ layers: state.layers.filter(layer => layer.kind !== 'update') }));
  toast('在后台接着下载，下好了会告诉你。', 'info', 4000);
}
/** Restarting quits this window a moment later; the new version opens in its place. */
export async function applyUpdate(): Promise<void> {
  if (get().restarting) return;
  dismissTagged('update');
  set({ restarting: true });
  try { await api.applyUpdate(); } catch (error) {
    set({ restarting: false });
    toast(message(error, '没能重启到新版本，请稍后再试'), 'warn', 5000);
    return;
  }
  void loadUpdate();
}
export function updateLater(): void {
  set(state => ({ updateLater: state.local?.update?.version ?? '', layers: state.layers.filter(layer => layer.kind !== 'update') }));
}
export function skipVersion(): void {
  const version = get().local?.update?.version ?? '';
  if (!version) return;
  try { localStorage.setItem('tm-skipped-version', version); } catch { /* Skipped for this run only. */ }
  dismissTagged('update');
  set(state => ({ skipped: version, layers: state.layers.filter(layer => layer.kind !== 'update') }));
  toast(`已跳过 v${version}，有更新的版本时会再提醒。`);
}
/** How the restart into an update went, once, in the first run after it. */
let announced = false;
function announceUpdateResult(update: LocalUpdate | null): void {
  const result = update?.result;
  if (!result || announced) return;
  announced = true;
  if (result.ok) toast(`已经更新到 v${result.version}。`, 'ok', 6000);
  else toast(`更新到 v${result.version} 没有成功，还在用 v${result.from}。`, 'warn', 9000, { label: '去发布页', run: () => openExternal(links.releases) });
}
