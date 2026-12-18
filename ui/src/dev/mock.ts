// Sample data for working on the interface without an Educoder account:
// ?mock=run (a task under way, an update downloaded), update (an update
// found when the program starts), nokey, done, first, signedout or empty.
// Only development builds contain this file.
import { ApiRequestError, type EducoderApi, type WechatLoginResult, type WechatLoginStart } from '../../../web/src/api';
import type {
  AccountChange, AnswerJob, Course, Exercise, Homework, JobList, JobRequest, LocalAccount, LocalHistory, LocalSettings, LocalSettingsUpdate, LocalUpdate, ModelList, ModelTestResult, ProgressItem,
  QuestionSpending, ReleaseHistoryEntry, ResumeStatus, SignInChoice, SpendingCall, User,
} from '../../../web/src/types';

type Mark = 'ok' | 'warn' | '';
interface Sample { course: string; id: number; name: string; deadline: string; levels: Mark[]; titles: string[] }

const courses: Course[] = [
  { identifier: 'ds2026', name: '数据结构与算法', teacherName: '示例教师', studentCount: 126 },
  { identifier: 'os2026', name: '操作系统原理', teacherName: '示例教师', studentCount: 98 },
  { identifier: 'db2026', name: '数据库系统', teacherName: '示例教师', studentCount: 73 },
];

const plan: [string, number, string, string, number][] = [
  ['ds2026', 101, '顺序表与链表', '2026-12-20 23:59', 6], ['ds2026', 102, '栈与队列应用', '2026-12-24 23:59', 5],
  ['ds2026', 103, '二叉树遍历', '2026-12-27 23:59', 4], ['ds2026', 104, '图的最短路径', '2026-12-31 23:59', 6],
  ['os2026', 201, '进程调度实验', '2026-12-18 23:59', 5], ['os2026', 202, '虚拟内存实验', '2026-12-22 23:59', 4],
  ['os2026', 203, '文件系统实验', '2026-12-29 23:59', 5],
  ['db2026', 301, 'SQL 查询实验', '2026-12-21 23:59', 8], ['db2026', 302, '事务与隔离级别', '2026-12-30 23:59', 3],
];
const levelNames = ['建表与插入', '按条件查询', '排序与分组', '多表连接', '子查询', '视图', '索引', '综合练习'];

const starts: Record<string, Record<number, string>> = {
  run: { 201: 'ooooo', 101: 'oooooo', 301: 'oooooooo', 202: 'oowo', 102: 'oo___' },
  nokey: { 101: 'oooooo' },
};

// The versions built into the sample program (0.1.209), and the two after it
// that the sample update brings.
const updateNotes = '头歌评测排队很久的时候，不再卡在同一关。\n\n## 修复\n\n- 评测排队太久时，先做后面的关，过一会儿再回来重试。\n- 关掉窗口再打开，正在做的作业接着做，不会从头再查一遍。\n\n## 改进\n\n- 设置改成窗口，按类别分页，**花费上限**单独一页。';
const newerHistory: ReleaseHistoryEntry[] = [
  { version: '0.1.211', date: '2026-12-15', title: '评测排队太久时先做后面的关', notes: updateNotes },
  { version: '0.1.210', date: '2026-12-13', title: '题目图片能读了', notes: '这一版修好了读不到题目图片的问题：\n\n- 头歌把题目里的图片搬到了新的地址，带图片的选择题能做了。\n- 停下的关写清楚了原因。' },
];
const builtInHistory: ReleaseHistoryEntry[] = [
  { version: '0.1.209', date: '2026-12-11', title: '每道题的花费上限和花费记录', notes: '这一版改了花费上限，加了花费记录：\n\n- 花费上限改成按“每道题”算，默认每道题最多 0.5 元。\n- “设置 → 花费”下面新加了花费记录。\n  - 点开一道题，能看到每一次请 AI 做的时间、模型和花费。' },
  { version: '0.1.208', date: '2026-12-10', title: '按 QQ 的习惯调整了登录', notes: '这一版按 QQ 的习惯调整了登录：\n\n### 账号\n\n- 账号框的下拉列表显示登录时填的手机号。\n- 选中记住了密码的账号，密码框会自己填好。' },
  { version: '0.1.207', date: '2026-12-09', title: '第一个正式版本', notes: '头歌妈妈桌面客户端的第一个正式版本，Windows 和 macOS 都能用。\n\n- 用头歌账号登录，挑一门课或者一次做完全部。\n- 每一关先查云端题库，有答案的直接用。' },
];

const sleep = (ms: number): Promise<void> => new Promise(resolve => window.setTimeout(resolve, ms));
const iso = (msAgo: number): string => new Date(Date.now() - msAgo).toISOString();
const minutes = 60_000, hours = 60 * minutes, days = 24 * hours;

const deepSeekModels = ['deepseek-flash', 'deepseek-v4-pro'];
const relayModels = ['Qwen/Qwen3-Coder-480B-A35B-Instruct', 'Qwen/Qwen3-235B-A22B-Instruct-2507', 'deepseek-ai/DeepSeek-V3.2', 'moonshotai/Kimi-K2-Instruct-0905', 'zai-org/GLM-4.6', 'gpt-4o-mini'];
/** The address as the client keeps it: the endpoint cut off, /v1 on a bare host other than DeepSeek's. */
function serviceAddress(raw: string): string {
  let value = raw.trim().replace(/\/+$/, '').replace(/\/(chat\/completions|models)$/i, '');
  if (/^https?:\/\/[^/]+$/i.test(value) && !/^https:\/\/api\.deepseek\.com$/i.test(value)) value += '/v1';
  return value;
}
const call = (msAgo: number, model: string, input: number, cached: number, output: number, li: number, latency: number, known = true): SpendingCall => ({
  at: new Date(Date.now() - msAgo).toISOString(), model, inputTokens: input, cachedInputTokens: cached, outputTokens: output, costLi: li, known, latencyMs: latency,
});
const question = (q: Omit<QuestionSpending, 'costLi' | 'course' | 'homeworkId' | 'exerciseId'> & Partial<QuestionSpending>): QuestionSpending => ({
  course: '', homeworkId: 0, exerciseId: 0, ...q, costLi: q.calls.reduce((sum, item) => sum + item.costLi, 0),
});

export function sampleApi(scene: string): EducoderApi {
  const samples: Sample[] = plan.map(([course, id, name, deadline, count]) => {
    const marks = scene === 'done' ? 'o'.repeat(count) : starts[scene]?.[id] ?? '_'.repeat(count);
    return {
      course, id, name, deadline,
      levels: [...marks.padEnd(count, '_')].map(ch => (ch === 'o' ? 'ok' : ch === 'w' ? 'warn' : '')),
      titles: Array.from({ length: count }, (_, index) => levelNames[(id + index) % levelNames.length]),
    };
  });
  const byId = new Map(samples.map(sample => [sample.id, sample]));
  const first = scene === 'first';
  let downloading = 0;
  let signed = !first && scene !== 'signedout';
  let user: User = { login: 'sample-student', name: '示例同学' };
  let jobSeq = 10;
  let wechatAt = 0;

  const local: LocalSettings = {
    version: '0.1.209', dataDir: 'C:\\Users\\示例\\AppData\\Roaming\\TougeMom', secretStore: 'keychain',
    model: { configured: !['first', 'nokey'].includes(scene), needsModel: false, keyHint: 'sk-…a1b2', baseUrl: '', model: '', priced: false, inputFen: 0, outputFen: 0, knownModels: deepSeekModels },
    uploadAnswers: true, firstRunAcknowledged: !first,
    accounts: first ? [] : [
      { id: '4567890', name: '示例同学', account: '13000000000', login: 'sample-student', way: 'password', password: false, session: true, auto: scene !== 'signedout', current: signed },
      { id: '4567891', name: '示例同学乙', account: 'sample-two', login: 'sample-two', way: 'password', password: true, session: true, auto: false, current: false },
      { id: '4567892', name: '示例同学丙', account: '', login: 'sample-three', way: 'wechat', password: false, session: false, auto: false, current: false },
    ],
    cloud: { enabled: true, reachable: true, tooOld: false, minimumVersion: '', pending: 0, sent: scene === 'run' ? 12 : 0 },
    spending: { questionLimitFen: 50, monthLimitFen: 0, monthSpentFen: ['first', 'nokey'].includes(scene) ? 0 : 236 },
    autoUpdate: true,
    background: { notify: true, keepAwake: true, closeToTray: true, noticesOff: false },
    update: {
      state: scene === 'run' ? 'ready' : scene === 'update' ? 'available' : 'idle', current: '0.1.209', version: scene === 'run' || scene === 'update' ? '0.1.211' : '',
      published: scene === 'run' || scene === 'update' ? '2026-12-15T08:00:00Z' : '', stage: '', check: scene === 'update' ? 1 : 0, origin: scene === 'update' ? 'start' : '', restarting: false,
      notes: updateNotes, history: scene === 'run' || scene === 'update' ? newerHistory : [],
      releasePage: 'https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v0.1.211', required: false, written: 0, total: scene === 'run' || scene === 'update' ? 30_452_736 : 0, reason: '', result: null,
    },
  };

  const prices = { input: 1000, output: 3000 };
  const minute = 60_000, hour = 60 * minute, day = 24 * hour;
  const spendingLog: QuestionSpending[] = ['first', 'nokey'].includes(scene) ? [] : [
    question({ question: 'level:ds2026/102/g3', kind: 'level', course: 'ds2026', homeworkId: 102, homework: '栈与队列应用', position: 3, title: '表达式求值', passed: true, capped: false,
      calls: [call(26 * minute, 'deepseek-flash', 5214, 3072, 2133, 9, 14_300), call(23 * minute, 'deepseek-flash', 6420, 5120, 2611, 11, 17_800), call(19 * minute, 'deepseek-v4-pro', 7408, 5248, 5390, 40, 41_200)] }),
    question({ question: 'level:os2026/202/g3', kind: 'level', course: 'os2026', homeworkId: 202, homework: '虚拟内存实验', position: 3, title: '页面置换算法', passed: false, capped: true,
      calls: [call(3 * hour, 'deepseek-flash', 8120, 0, 3302, 15, 22_100), call(3 * hour - 4 * minute, 'deepseek-v4-pro', 9874, 6144, 7712, 61, 58_400),
        call(3 * hour - 9 * minute, 'deepseek-v4-pro', 11_532, 8192, 9120, 75, 66_900), call(3 * hour - 15 * minute, 'deepseek-v4-pro', 13_906, 10_240, 12_804, 104, 81_300),
        call(3 * hour - 22 * minute, 'deepseek-v4-pro', 15_120, 12_288, 16_384, 131, 95_700), call(3 * hour - 30 * minute, 'deepseek-v4-pro', 16_840, 14_336, 16_384, 135, 97_200)] }),
    question({ question: 'level:ds2026/101/g5', kind: 'level', course: 'ds2026', homeworkId: 101, homework: '顺序表与链表', position: 5, title: '单链表逆置', passed: true, capped: false,
      calls: [call(day + 2 * hour, 'deepseek-flash', 4630, 0, 1874, 8, 12_600)] }),
    question({ question: 'exercise:db2026/9001', kind: 'exercise', course: 'db2026', exerciseId: 9001, homework: '', position: 0, title: '第一次单元测验', passed: true, capped: false,
      calls: [call(2 * day, 'deepseek-flash', 9102, 0, 3811, 16, 29_400), call(2 * day - 2 * minute, 'deepseek-flash', 3220, 2048, 1290, 5, 9_800)] }),
    question({ question: '', kind: '', homework: '', position: 0, title: '', passed: false, capped: false,
      calls: [call(6 * day, 'deepseek-flash', 4100, 0, 1900, 300, 0, false)] }),
  ];

  // One assignment whose required levels Educoder did not give this time.
  const unread = (sample: Sample): boolean => sample.id === 302 && scene !== 'done';
  const homework = (sample: Sample): Homework => ({
    id: sample.id, name: sample.name, homeworkKind: 'shixun', automaticSupported: true, status: '进行中', deadline: sample.deadline, canEnter: true,
    challengeCount: sample.levels.length, finishedChallengeCount: sample.levels.filter(mark => mark === 'ok').length,
    ...(unread(sample) ? { requiredProgressKnown: false } : {
      requiredChallengeCount: sample.levels.length, finishedRequiredChallengeCount: sample.levels.filter(mark => mark === 'ok').length, requiredProgressKnown: true,
    }),
  });
  const common: Record<string, Homework[]> = {
    ds2026: [{ id: 151, name: '课程设计报告', homeworkKind: 'common', submissionStatus: 'not_submitted', status: '提交中', deadline: '2026-12-28 23:59' }],
    os2026: [{ id: 251, name: '实验总结', homeworkKind: 'common', submissionStatus: 'submitted', status: '已提交', deadline: '2026-12-12 23:59' },
      { id: 252, name: '学习心得', homeworkKind: 'common', submissionStatus: 'unknown', status: '提交中', deadline: '2026-12-30 23:59' }],
  };
  const exams: Record<string, Exercise[]> = {
    db2026: [{ id: 901, name: '期中测验', status: '进行中', submitted: false, scoreKnown: false, totalQuestions: 20, deadline: '2026-12-26 20:00', available: true }],
    os2026: [{ id: 902, name: '期末模拟', status: '已截止', submitted: true, scoreKnown: true, score: 86, maxScore: 100, totalQuestions: 30, available: false }],
  };

  // ------------------------------------------------------------ tasks
  interface Run { job: AnswerJob; ids: number[]; stage: number }
  const runs: Run[] = [];
  const nameOf = (course: string): string => courses.find(item => item.identifier === course)?.name ?? '';
  const ordered = (ids: number[]): number[] => [...ids].sort((a, b) => Date.parse(byId.get(a)!.deadline.replace(' ', 'T')) - Date.parse(byId.get(b)!.deadline.replace(' ', 'T')));
  const targets = (request: JobRequest): number[] => ordered(samples.filter(sample => request.scope === 'all'
    || request.course === sample.course && (request.scope === 'course' || request.homework_id === sample.id)).map(sample => sample.id));

  const items = (run: Run, detail: boolean): ProgressItem[] => {
    const active = ['queued', 'running'].includes(run.job.status);
    const current = active ? run.ids.find(id => byId.get(id)!.levels.some(mark => mark !== 'ok')) : undefined;
    return run.ids.map((id, index) => {
      const sample = byId.get(id)!;
      const done = sample.levels.filter(mark => mark === 'ok').length;
      const at = sample.levels.findIndex(mark => mark !== 'ok');
      const status = done === sample.levels.length ? 'completed' : id === current ? 'processing' : active ? 'waiting' : 'support';
      const unnamed = status === 'support' && id === 203 && run.job.status === 'failed';
      const reason = status === 'support' ? (unnamed ? 'service_followup' : sample.levels.includes('warn') ? 'platform_busy' : run.job.status === 'canceled' ? 'stopped' : 'retry_later') : undefined;
      return {
        position: index + 1, title: sample.name, course_name: nameOf(sample.course), course: sample.course, homework_id: id, status, reason,
        ...(unnamed ? { cause: 'sample_unknown_stop' } : {}),
        total_levels: sample.levels.length, completed_levels: done, current_position: id === current ? at + 1 : undefined,
        ...(detail ? {
          levels: sample.levels.map((mark, level) => ({
            position: level + 1, title: sample.titles[level],
            status: mark === 'ok' ? 'completed' : id === current && level === at ? 'processing' : mark === 'warn' ? 'support' : active ? 'waiting' : 'support',
            reason: mark === 'warn' ? 'platform_busy' : undefined,
          })),
        } : {}),
      };
    });
  };
  const project = (run: Run, detail = false): AnswerJob => {
    const list = items(run, detail);
    const active = ['queued', 'running'].includes(run.job.status);
    const levels = run.ids.reduce((sum, id) => sum + byId.get(id)!.levels.length, 0);
    const passed = run.ids.reduce((sum, id) => sum + byId.get(id)!.levels.filter(mark => mark === 'ok').length, 0);
    const current = list.find(item => item.status === 'processing');
    const summary = {
      service_status: active ? 'processing' : run.job.status === 'succeeded' ? 'completed' : run.job.status === 'canceled' ? 'stopped' : 'support',
      total_homeworks: list.length, completed_homeworks: list.filter(item => item.status === 'completed').length,
      total_levels: levels, completed_levels: passed, homeworks: list,
    };
    return {
      ...run.job,
      progress: active ? { ...summary, current_title: current?.title, current_position: current?.current_position, current_level: current ? byId.get(current.homework_id!)!.titles[(current.current_position ?? 1) - 1] : undefined, stage: run.stage ? 'evaluating' : 'bank_lookup' } : undefined,
      result: active ? undefined : { ...summary, reason: run.job.status === 'failed' ? 'platform_busy' : undefined },
      can_cancel: active, can_retry: !active && run.job.status !== 'succeeded',
    };
  };
  const start = (request: JobRequest, ago = 0): Run => {
    const job: AnswerJob = {
      id: `job-${++jobSeq}`, status: 'running', phase: 'running', kind: 'answer', request, created_at: iso(ago), updated_at: iso(0), started_at: iso(ago),
    };
    const run = { job, ids: targets(request), stage: 0 };
    runs.unshift(run);
    return run;
  };
  const settle = (run: Run, status: AnswerJob['status'], ago: number, took: number): void => {
    run.job = { ...run.job, status, created_at: iso(ago), started_at: iso(ago), updated_at: iso(ago - took) };
  };

  if (scene === 'run' || scene === 'nokey' || scene === 'done' || scene === 'update') {
    const db = start({ scope: 'course', course: 'db2026', mode: 'submit' }, 4 * days);
    settle(db, 'canceled', 4 * days, 65_000);
    const ds = start({ scope: 'course', course: 'ds2026', mode: 'submit' }, 2 * days);
    ds.ids = [101];
    settle(ds, 'succeeded', 2 * days, 3 * minutes + 40_000);
    if (scene !== 'nokey') {
      const os = start({ scope: 'course', course: 'os2026', mode: 'submit' }, 2 * hours);
      settle(os, scene === 'done' ? 'succeeded' : 'failed', 2 * hours, 4 * minutes + 12_000);
    }
    if (scene === 'done') {
      const all = start({ scope: 'all', mode: 'submit' }, 40 * minutes);
      settle(all, 'succeeded', 40 * minutes, 16 * minutes);
    }
    if (scene === 'run' || scene === 'update') start({ scope: 'all', mode: 'submit' }, 4 * minutes + 39_000);
  }

  // Each tick the task under way looks a level up, then passes it.
  window.setInterval(() => {
    for (const run of runs) {
      if (run.job.status !== 'running') continue;
      const id = run.ids.find(value => byId.get(value)!.levels.some(mark => mark !== 'ok'));
      if (id === undefined) { run.job = { ...run.job, status: 'succeeded', updated_at: iso(0) }; continue; }
      const sample = byId.get(id)!;
      if (!run.stage) { run.stage = 1; continue; }
      run.stage = 0;
      const at = sample.levels.findIndex(mark => mark !== 'ok');
      sample.levels[at] = local.model.configured || sample.levels[at] === 'warn' || (sample.id + at) % 3 ? 'ok' : 'warn';
      if (!local.model.configured && sample.levels[at] === 'warn') { run.job = { ...run.job, status: 'failed', updated_at: iso(0) }; }
      local.spending.monthSpentFen = (local.spending.monthSpentFen ?? 0) + (local.model.configured && (sample.id + at) % 3 === 0 ? 4 : 0);
      run.job = { ...run.job, updated_at: iso(0) };
    }
  }, 2200);

  const needSignIn = (): never => { throw new ApiRequestError('登录已过期，请重新登录', 401, 'UNAUTHENTICATED'); };
  // The saved accounts, as the client keeps them (accounts.go).
  const signInAs = (entry: Omit<LocalAccount, 'current'>, choice?: SignInChoice): void => {
    const kept = { ...entry, password: entry.way === 'password' ? Boolean(choice?.rememberPassword) : entry.password, auto: choice ? choice.auto : entry.auto };
    kept.session = kept.password || kept.auto;
    // An account that signs in by itself keeps its sign-in while it is the last one used; one with a remembered password always does.
    local.accounts = [{ ...kept, current: true }, ...local.accounts.filter(item => item.id !== entry.id).map(item => ({ ...item, current: false, session: item.session && item.password }))];
    user = { login: entry.login, name: entry.name };
    signed = true;
  };
  const accountOf = (id: string): LocalAccount => local.accounts.find(item => item.id === id) ?? (() => { throw new ApiRequestError('这个账号已经从列表里删掉了', 404, 'ACCOUNT_NOT_FOUND'); })();
  const find = (id: string): Run => runs.find(run => run.job.id === id) ?? (() => { throw new ApiRequestError('没有这个任务', 404, 'NOT_FOUND'); })();
  const unsupported = async (): Promise<never> => { throw new ApiRequestError('样例数据里没有这一项', 501, 'NOT_IMPLEMENTED'); };
  const copy = <T,>(value: T): T => JSON.parse(JSON.stringify(value)) as T;

  const api: EducoderApi = {
    async login(login, password, choice) {
      await sleep(700);
      if (password === 'wrong') throw new ApiRequestError('账号或密码错误', 401, 'AUTH_FAILED');
      const known = local.accounts.find(item => item.account === login);
      signInAs(known ?? { id: String(4567900 + local.accounts.length), name: `新同学${local.accounts.length + 1}`, account: login, login, way: 'password', password: false, session: false, auto: true }, choice);
      return user;
    },
    async sendPhoneCode() { await sleep(600); },
    async loginWithPhone(phone, code, choice) {
      await sleep(700);
      if (code === '000000') throw new ApiRequestError('验证码错误', 401, 'AUTH_FAILED');
      const known = local.accounts.find(item => item.account === phone);
      signInAs({ ...(known ?? { id: '4567899', name: '示例同学丁', account: phone, login: 'sample-four', password: false, session: false, auto: true }), way: 'sms' }, choice);
      return user;
    },
    async startWechatLogin(): Promise<WechatLoginStart> { await sleep(500); wechatAt = Date.now(); return { status: 'waiting', expiresInSeconds: 120 }; },
    async pollWechatLogin(_signal, choice): Promise<WechatLoginResult> {
      await sleep(1500);
      const waited = Date.now() - wechatAt;
      if (waited > 12_000) {
        signInAs({ ...(local.accounts.find(item => item.id === '4567890') ?? local.accounts[0] ?? { id: '4567890', name: '示例同学', account: 'sample-student', login: 'sample-student', password: false, session: false, auto: true }), way: 'wechat' }, choice);
        return { status: 'succeeded', user };
      }
      return { status: waited > 7000 ? 'scanned' : 'waiting' };
    },
    async cancelWechatLogin() { await sleep(200); },
    async me() { await sleep(150); return signed ? user : needSignIn(); },
    async logout() {
      signed = false;
      local.accounts = local.accounts.map(item => item.current ? { ...item, current: false, auto: false, session: item.password } : item);
    },
    async courses() { await sleep(400); return scene === 'empty' ? [] : copy(courses); },
    questionBankSummary: unsupported,
    async localSettings() { await sleep(80); return copy(local); },
    async updateLocalSettings(update: LocalSettingsUpdate) {
      await sleep(300);
      if (update.api_key) local.model = { ...local.model, configured: true, keyHint: `sk-…${update.api_key.slice(-4)}` };
      if (update.clear_api_key) local.model = { ...local.model, configured: false, keyHint: '' };
      if (update.model_base_url !== undefined) local.model = { ...local.model, baseUrl: serviceAddress(update.model_base_url) };
      if (update.model !== undefined) {
        if (/\s/.test(update.model)) throw new ApiRequestError('模型名不对：最多 200 个字符，不能有空格', 400, 'INVALID_MODEL');
        local.model = { ...local.model, model: update.model };
      }
      if (update.model_input_fen !== undefined) prices.input = update.model_input_fen || 1000;
      if (update.model_output_fen !== undefined) prices.output = update.model_output_fen || 3000;
      const priced = local.model.model !== '' && !deepSeekModels.includes(local.model.model);
      local.model = { ...local.model, priced, inputFen: priced ? prices.input : 0, outputFen: priced ? prices.output : 0 };
      if (update.upload_answers !== undefined) local.uploadAnswers = update.upload_answers;
      if (update.first_run_acknowledged !== undefined) local.firstRunAcknowledged = update.first_run_acknowledged;
      if (update.auto_update !== undefined) local.autoUpdate = update.auto_update;
      if (local.background && update.notify !== undefined) local.background.notify = update.notify;
      if (local.background && update.keep_awake !== undefined) local.background.keepAwake = update.keep_awake;
      if (local.background && update.close_to_tray !== undefined) local.background.closeToTray = update.close_to_tray;
      if (update.question_spend_limit_fen !== undefined) local.spending.questionLimitFen = update.question_spend_limit_fen;
      if (update.month_spend_limit_fen !== undefined) local.spending.monthLimitFen = update.month_spend_limit_fen;
      return copy(local);
    },
    async testLocalModel(): Promise<ModelTestResult> {
      await sleep(900);
      const none = { balances: [], listed: false, models: 0, missing: false };
      if (!local.model.configured) return { ok: false, error: 'not_configured', ...none };
      if (local.model.priced) return { ok: true, error: '', ...none, listed: true, models: relayModels.length, missing: !relayModels.includes(local.model.model) };
      return { ok: true, error: '', ...none, balances: [{ currency: 'CNY', total: '18.40' }] };
    },
    // Any address lists models but one with "fail" in it, which refuses the key.
    async listLocalModels(baseUrl: string, apiKey: string): Promise<ModelList> {
      await sleep(800);
      const address = serviceAddress(baseUrl);
      if (!apiKey && address !== local.model.baseUrl) throw new ApiRequestError('先填这个服务的 API key，再获取模型', 400, 'API_KEY_REQUIRED');
      if (/fail/i.test(address)) throw new ApiRequestError('这个服务不认这个 API key：检查 key 是不是这个服务的、有没有复制完整', 502, 'MODEL_LIST_FAILED');
      return { baseUrl: address, models: address === '' || /^https:\/\/api\.deepseek\.com$/i.test(address) ? [...deepSeekModels] : [...relayModels] };
    },
    async localSpending(): Promise<QuestionSpending[]> {
      await sleep(350);
      return copy(spendingLog);
    },
    async openExternal(url) { console.info('open', url); },
    async resumeLogin(): Promise<ResumeStatus> { await sleep(300); return signed ? 'resumed' : 'none'; },
    async useAccount(id: string, change: AccountChange = {}) {
      await sleep(600);
      const entry = accountOf(id);
      // What is kept signs in; a password to forget is forgotten afterwards.
      const password = entry.password && !change.forget_password;
      if (!entry.session && !entry.password) {
        signed = false;
        local.accounts = local.accounts.map(item => ({ ...item, current: false }));
        throw new ApiRequestError('这个账号需要重新登录', 409, 'SIGN_IN_NEEDED');
      }
      signInAs({ ...entry, password, auto: change.auto ?? entry.auto }, { rememberPassword: password, auto: change.auto ?? entry.auto });
    },
    async leaveAccount() {
      signed = false;
      // What is kept stays: the account is still the last one used.
      local.accounts = local.accounts.map(item => ({ ...item, current: false }));
    },
    async forgetAccount(id: string) { await sleep(200); local.accounts = local.accounts.filter(item => item.id !== id); return copy(local); },
    async updateAccount(id: string, change: AccountChange) {
      await sleep(200);
      local.accounts = local.accounts.map(item => {
        if (item.id !== id) return item;
        const next = { ...item, password: change.forget_password ? false : item.password, auto: change.auto ?? item.auto };
        return { ...next, session: next.password || next.auto };
      });
      return copy(local);
    },
    async localUpdate(): Promise<LocalUpdate> { return copy(local.update!); },
    async localHistory(): Promise<LocalHistory> { await sleep(150); return { current: local.version, entries: copy(builtInHistory) }; },
    async checkUpdate(): Promise<LocalUpdate> {
      const update = local.update!;
      if (update.state === 'downloading' || update.state === 'ready') return copy(update);
      local.update = { ...update, state: 'checking' };
      window.setTimeout(() => {
        const found = scene === 'update' || scene === 'run';
        local.update = { ...local.update!, state: found ? 'available' : 'up_to_date', check: local.update!.check + 1, origin: 'manual', stage: '', reason: '' };
      }, 900);
      return copy(local.update);
    },
    // About 3.5 MB a second, as a parallel download from the mirror goes.
    async downloadUpdate(): Promise<LocalUpdate> {
      const update = local.update!;
      if (update.state !== 'available' && update.state !== 'error') throw new ApiRequestError('没有可以下载的新版本，请先检查更新', 409, 'NO_UPDATE');
      local.update = { ...update, state: 'downloading', written: 0, reason: '', stage: '' };
      window.clearInterval(downloading);
      downloading = window.setInterval(() => {
        const now = local.update!;
        if (now.state !== 'downloading') { window.clearInterval(downloading); return; }
        const written = Math.min(now.total, now.written + 1_750_000);
        local.update = { ...now, written, state: written >= now.total ? 'ready' : 'downloading' };
      }, 500);
      return copy(local.update);
    },
    async cancelUpdate(): Promise<LocalUpdate> {
      window.clearInterval(downloading);
      if (local.update!.state === 'downloading') local.update = { ...local.update!, state: 'available' };
      return copy(local.update!);
    },
    async applyUpdate() {
      local.update = { ...local.update!, restarting: true };
      await sleep(1500);
      location.reload();
    },
    async homeworks(course) {
      await sleep(300 + Math.random() * 500);
      if (!signed) needSignIn();
      return [...samples.filter(sample => sample.course === course).map(homework), ...(common[course] ?? [])];
    },
    async exercises(course) { await sleep(400); return { items: copy(exams[course] ?? []), courseIdentifier: course }; },
    enter: unsupported,
    async jobs(): Promise<JobList> {
      await sleep(120);
      if (!signed) needSignIn();
      return { jobs: runs.map(run => project(run)), capacity: { workers: 2, queue_size: 100, queued: 0, running: 0, per_owner_pending: 4, per_owner_running: 1, model_concurrency: 2, model_configured: local.model.configured } };
    },
    async job(id) { await sleep(150); return project(find(id), true); },
    async createJob(request) {
      await sleep(500);
      if (runs.some(run => run.job.status === 'running' && request.scope !== 'exercise')) throw new ApiRequestError('已经有任务在做了', 409, 'JOB_CONFLICT');
      return project(start(request));
    },
    async cancelJob(id) {
      await sleep(600);
      const run = find(id);
      run.job = { ...run.job, status: 'canceled', updated_at: iso(0) };
      return project(run);
    },
    async retryJob(id) {
      await sleep(500);
      const run = start(find(id).job.request as JobRequest);
      return project(run);
    },
  };
  return api;
}
