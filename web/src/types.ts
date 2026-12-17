export type ApiErrorCode =
  | 'UNAUTHENTICATED'
  | 'UPSTREAM_AUTH_EXPIRED'
  | 'UPSTREAM_ERROR'
  | 'VALIDATION_ERROR'
  | 'INTERNAL_ERROR'
  | string;

export interface ApiError {
  code?: ApiErrorCode;
  message: string;
}

export interface ApiEnvelope<T> {
  data: T | null;
  error: ApiError | null;
  requestId?: string;
}

export interface User {
  login: string;
  name: string;
  id?: number;
  avatarUrl?: string;
  role?: 'admin' | 'user';
  permissions?: string[];
  service_access?: boolean | string;
  status?: string;
}

export interface Course {
  identifier: string;
  name: string;
  homeworkCount?: number;
  teacherName?: string;
  studentCount?: number;
  ended?: boolean;
}

export interface DailyServiceSummary {
  date: string;
  timezone: 'Asia/Shanghai';
  completed_students: number;
  completed_questions: number;
  total_served_students: number;
  total_completed_questions: number;
}

export type TicketCategory = 'task' | 'account' | 'data' | 'suggestion' | 'other';
export type TicketStatus = 'open' | 'processing' | 'resolved' | 'closed';
export interface SupportTicket {
  id: string;
  subject: string;
  category: TicketCategory;
  status: TicketStatus;
  created_at: string;
  updated_at: string;
  message_count: number;
  last_author_role: 'user' | 'admin';
  user?: { name: string };
}
export interface TicketMessage { id: string; author_role: 'user' | 'admin'; body: string; created_at: string }
export interface SupportTicketDetail { ticket: SupportTicket; messages: TicketMessage[] }
export interface TicketList { items: SupportTicket[]; next_cursor: string; limit: number }
export interface TicketListOptions { limit?: number; cursor?: string; status?: TicketStatus }
export interface TicketCreateRequest { subject: string; category: TicketCategory; body: string; idempotency_key: string }
export interface TicketReplyRequest { body: string; idempotency_key: string }

export interface QuestionBankSummary {
  objective_questions: number;
  programming_problems: number;
  graphic_problems: number;
  total_questions: number;
  contributed_questions?: number;
}

export type HomeworkKind = 'shixun' | 'common';
export type CommonSubmissionStatus = 'submitted' | 'not_submitted' | 'unknown';

export interface Homework {
  id: number;
  name: string;
  homeworkKind?: HomeworkKind;
  automaticSupported?: boolean;
  submissionStatus?: CommonSubmissionStatus;
  detailUrl?: string;
  shixunIdentifier?: string;
  status: string;
  challengeCount?: number;
  finishedChallengeCount?: number;
  requiredChallengeCount?: number;
  finishedRequiredChallengeCount?: number;
  requiredProgressKnown?: boolean;
  /** The deadline that applies now; for a 补交 assignment, the late deadline. */
  deadline?: string;
  /** Past its ordinary deadline but reopened for late submission (补交中). */
  lateSubmission?: boolean;
  /** Finished after its deadline; Educoder scored the passed levels zero. */
  lateUnscored?: boolean;
  canEnter?: boolean;
}

export interface Exercise {
  id: number;
  name: string;
  status: string;
  submitted: boolean;
  scoreKnown: boolean;
  score?: number | string;
  maxScore?: number | string;
  totalQuestions?: number;
  deadline?: string;
  available: boolean;
  actionRequired?: boolean;
  reasonCode?: string;
  url?: string;
}

export interface EnteredTask {
  kind: 'programming' | 'choice' | 'unknown';
  courseIdentifier: string;
  homeworkId: number;
  gameCount?: number;
  gameIdentifier: string;
  challenge: {
    id?: number;
    subject?: string;
    description?: string;
    position?: number;
    path?: string;
  };
  game: { id?: number; status?: number };
  shixun: {
    identifier?: string;
    name?: string;
    challengesCount?: number;
  };
  myshixunIdentifier?: string;
  nextGame?: string | null;
  requiredStatus?: string;
  url?: string;
}

export type View = 'login' | 'courses' | 'homeworks';

export type JobMode = 'generate_only' | 'selftest' | 'submit';
export type JobStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled' | 'uncertain' | 'interrupted' | 'waiting' | 'processing' | 'support' | 'completed' | 'submitted' | 'awaiting_review' | 'graded';
export interface JobRequest {
  course?: string;
  homework_id?: number;
  scope?: 'homework' | 'current' | 'course' | 'all' | 'exercise';
  exercise_id?: number;
  game?: string;
  mode: JobMode;
  idempotency_key?: string;
}
// Login-triggered collection is a read-only job, not an answer execution mode.
export interface CollectionJobRequest {
  mode: 'collect_verified';
  scope?: never;
  course?: '';
  homework_id?: 0;
  game?: '';
  idempotency_key?: string;
}
export interface CollectionSummary {
  reused_levels?: number;
  reused_questions?: number;
  reused_homeworks?: number;
  courses?: number;
  homeworks?: number;
  levels?: number;
  collected?: number;
  duplicates?: number;
  skipped?: number;
  unconfirmed?: number;
  failed?: number;
  limit_reached?: boolean;
  stop_reason?: string;
  scan_complete?: boolean;
  scan_exhausted?: boolean;
  reasons?: Record<string, number>;
}
export interface AnswerJob {
  id: string;
  status: JobStatus;
  phase: string;
  kind: string;
  request: JobRequest | CollectionJobRequest;
  created_at: string;
  updated_at: string;
  started_at?: string;
  finished_at?: string;
  can_retry?: boolean;
  can_cancel?: boolean;
  error_code?: string;
  message?: string;
  progress?: HomeworkProgress;
  result?: JobResult;
  events?: Array<{ phase: string; kind?: string; message: string; at: string; progress?: HomeworkProgress }>;
}
// ProgressItem is one assignment or one level in a job's progress tree. The
// consumer and operator endpoints publish the same shape so both pages share
// one renderer; `levels` is present only for a single job's detail response.
export interface ProgressItem {
  position?: number;
  title?: string;
  course_name?: string;
  // course and homework_id name the assignment a row belongs to when the
  // server knows them, so a finished job's own result can update the course
  // lists the page already holds.
  course?: string;
  homework_id?: number;
  status?: string;
  reason?: string;
  // cause is the code behind the generic reason (service_followup); only the
  // desktop client's own service sends it.
  cause?: string;
  total_levels?: number;
  completed_levels?: number;
  skipped_levels?: number;
  current_position?: number;
  current_title?: string;
  stage?: string;
  started_at?: string;
  updated_at?: string;
  levels?: ProgressItem[];
}
// AutoRetry is the backend-scheduled automatic retry of a stopped job.
export interface AutoRetry {
  next_at?: string;
  attempt?: number;
  max?: number;
}
export interface HomeworkProgress {
  service_status?: string;
  total_homeworks?: number;
  completed_homeworks?: number;
  skipped_homeworks?: number;
  attention_homeworks?: number;
  total_levels?: number;
  completed_levels?: number;
  skipped_levels?: number;
  failed_levels?: number;
  current_position?: number;
  current_title?: string;
  current_level?: string;
  stage?: string;
  total_questions?: number;
  completed_questions?: number;
  homeworks?: ProgressItem[];
}
// JobResult is the public projection of a finished job. Unknown keys stay
// available for forward compatibility; nothing technical is published here.
export interface JobResult extends Record<string, unknown> {
  service_status?: string;
  attention?: string;
  reason?: string;
  /** The code behind a generic reason, published by the desktop client only. */
  cause?: string;
  auto_retry?: AutoRetry;
  total_homeworks?: number;
  completed_homeworks?: number;
  total_levels?: number;
  completed_levels?: number;
  current_title?: string;
  homeworks?: ProgressItem[];
  levels?: ProgressItem[];
}
export interface JobCapacity {
  workers: number;
  queue_size: number;
  queued: number;
  running: number;
  per_owner_pending: number;
  per_owner_running: number;
  model_concurrency: number;
  model_configured: boolean;
}
export interface JobList { jobs: AnswerJob[]; capacity?: JobCapacity }

export interface AdminUser {
  id: string | number;
  upstream_id?: number;
  name: string;
  login: string;
  role?: string;
  status: string;
  last_login_at?: string;
  updated_at?: string;
}
export interface AdminAudit {
  id?: number;
  actor_id?: number | string;
  action?: string;
  target_id?: string | number;
  created_at?: string;
  outcome?: string;
}
export interface AdminJobContext {
  user?: { id?: string | number; name?: string; login?: string; linked?: boolean };
  course?: { identifier?: string; name?: string };
  homework?: { id?: number; name?: string };
  exercise?: { id?: number; name?: string };
  level?: { title?: string; position?: number; score?: string; max_score?: string };
  scope_label?: string;
  progress?: HomeworkProgress;
  summary?: { stop_reason?: string; pending_homeworks?: number; reason?: string; reason_code?: string; message?: string; diagnostics?: string[]; progress_label?: string; attention_homeworks?: Array<{ id?: number; name?: string; course_identifier?: string; course_name?: string; reason?: string; reason_code?: string; diagnostics?: string[]; level_title?: string; level_position?: number }> };
}
export type AdminJobAction = 'retry' | 'cancel';
export interface AdminJob extends AnswerJob { owner_id?: string | number; owner?: string; context?: AdminJobContext }
export type AdminOverview = Record<string, unknown>;

export interface AppState {
  view: View;
  user: User | null;
  courses: Course[];
  activeCourse: Course | null;
  homeworks: Homework[];
  loading: boolean;
  error: ApiError | null;
  taskLoadingId: number | null;
  enteredTask: EnteredTask | null;
  drawerOpen: boolean;
  filter: string;
  jobs: AnswerJob[];
  jobCapacity: JobCapacity | null;
  jobsLoading: boolean;
  jobsError: string | null;
  creatingJob: boolean;
  cancelingJobs: string[];
  jobMode: JobMode;
}

/** The desktop client's settings, kept on the student's own computer. */
export interface LocalSettings {
  version: string;
  dataDir: string;
  /** 'memory' means no system keychain: the key is lost when the client quits. */
  secretStore: 'keychain' | 'memory';
  model: LocalModel;
  uploadAnswers: boolean;
  firstRunAcknowledged: boolean;
  /**
   * The accounts that signed in on this computer, the last one used first,
   * and what is kept for each. Empty without a system keychain, which keeps
   * nothing.
   */
  accounts: LocalAccount[];
  /** The shared answer bank (api.touge.mom) as the client last saw it. */
  cloud: LocalCloudState;
  /** The model's spending limits and this month's spending. */
  spending: LocalSpending;
  /** Whether the program looks for updates by itself. */
  autoUpdate: boolean;
  /** The program's updater; null where the program does not update itself. */
  update: LocalUpdate | null;
  /**
   * The program's work with its window closed: notifications when jobs end,
   * keeping the computer awake while they run, and closing the window into
   * the tray. null where the program does not go on working then.
   */
  background: LocalBackground | null;
}
/** The model service the desktop client calls: its address, key and model. */
export interface LocalModel {
  /** Work can use the model: a key is saved and the service has a model to use. */
  configured: boolean;
  /**
   * A service other than DeepSeek's was saved, by an earlier version,
   * without a model: the key cannot be used until one is chosen.
   */
  needsModel: boolean;
  keyHint: string;
  /** The service's address; empty is DeepSeek's (api.deepseek.com). */
  baseUrl: string;
  /** The chosen model; empty is DeepSeek's own choice, by how hard the level is. */
  model: string;
  /**
   * The client prices the chosen model by inputFen and outputFen, fen per
   * million tokens; DeepSeek's models it prices itself.
   */
  priced: boolean;
  inputFen: number;
  outputFen: number;
  /** DeepSeek's models, which the client prices itself; any other model needs a price. */
  knownModels: string[];
}
/** An account the desktop client lists on its sign-in page and account menu. */
export interface LocalAccount {
  id: string;
  name: string;
  /** What the student typed to sign in (a phone number, an email, a student number), or the login. */
  account: string;
  login: string;
  /** How it signed in last. */
  way: 'password' | 'sms' | 'wechat' | '';
  /** The password is remembered; the sign-in is kept; it signs in when the program starts. */
  password: boolean;
  session: boolean;
  auto: boolean;
  /** The window is signed in with it. */
  current: boolean;
}
/** What the student chose to keep with a sign-in on the desktop client. */
export interface SignInChoice {
  rememberPassword: boolean;
  auto: boolean;
}
/** A change to what is kept for a saved account. */
export interface AccountChange {
  forget_password?: boolean;
  auto?: boolean;
}
export interface LocalBackground {
  notify: boolean;
  keepAwake: boolean;
  closeToTray: boolean;
  /** The computer keeps the notifications from showing (Windows' settings). */
  noticesOff: boolean;
}
/**
 * The desktop program's updater: off (this build does not update itself),
 * idle, checking, up_to_date, downloading, ready (downloaded; a restart
 * installs it), manual (install it from the release page; reason says why)
 * or error (reason says what failed; the next check tries again).
 */
export type LocalUpdateState = 'off' | 'idle' | 'checking' | 'up_to_date' | 'available' | 'downloading' | 'ready' | 'manual' | 'error';
export interface LocalUpdate {
  state: LocalUpdateState;
  current: string;
  /** The newer release; required means the running version must update. */
  version: string;
  notes: string;
  releasePage: string;
  /** When the newer release came out (ISO time), or ''. */
  published: string;
  required: boolean;
  /** The download's progress in bytes; total is the program's size once a check finds it. */
  written: number;
  total: number;
  reason: string;
  /** What an error is about: the check or the download. */
  stage: 'check' | 'download' | '';
  /** This run's checks, numbered from 1, and what started the one shown: the program starting, the hourly round or the student. */
  check: number;
  origin: 'start' | 'hourly' | 'manual' | '';
  /** The program is about to quit into the update. */
  restarting: boolean;
  /** How the restart into an update went, in the first run after it. */
  result: { ok: boolean; version: string; from: string } | null;
  /** What each version from the running one up to the newer release changed, newest first. */
  history: ReleaseHistoryEntry[];
}
/** One version of the desktop client and what it changed. */
export interface ReleaseHistoryEntry {
  version: string;
  /** The day it came out, YYYY-MM-DD in China time, or ''. */
  date: string;
  title: string;
  /** Release notes in Markdown. */
  notes: string;
}
/** The version history built into the desktop client, newest first. */
export interface LocalHistory {
  current: string;
  entries: ReleaseHistoryEntry[];
}
/** Amounts are in fen (0.01 yuan), estimated from the model's prices. */
export interface LocalSpending {
  /**
   * The most one question (a level, or an exam paper), and one calendar
   * month, may spend; 0 is no limit. A question that reached its limit gets
   * no more calls; the last call may take it a little over.
   */
  questionLimitFen: number;
  monthLimitFen: number;
  /** This month's spending so far, or null when it could not be read. */
  monthSpentFen: number | null;
}
/**
 * How the automatic sign-in at start went: no account signs in by itself,
 * the window was signed in already, the last account signed in, Educoder
 * turned down what was kept for it (forgotten), or Educoder could not be
 * asked (kept for another try).
 */
export type ResumeStatus = 'none' | 'signed_in' | 'resumed' | 'expired' | 'unreachable';
export interface LocalCloudState {
  /** False when this client runs without the bank (a development setting). */
  enabled: boolean;
  reachable: boolean;
  /** The bank refuses this version; new jobs stop until the client is updated. */
  tooOld: boolean;
  minimumVersion: string;
  /** Results waiting to be shared, and those shared since the client started. */
  pending: number;
  sent: number;
}
export interface LocalSettingsUpdate {
  api_key?: string;
  clear_api_key?: boolean;
  model_base_url?: string;
  upload_answers?: boolean;
  first_run_acknowledged?: boolean;
  /** The model, empty for DeepSeek's own choice, and its price in fen per million tokens (0 for the default). */
  model?: string;
  model_input_fen?: number;
  model_output_fen?: number;
  /** Spending limits in fen; 0 is no limit. */
  question_spend_limit_fen?: number;
  month_spend_limit_fen?: number;
  auto_update?: boolean;
  notify?: boolean;
  keep_awake?: boolean;
  close_to_tray?: boolean;
}
export interface ModelTestResult {
  ok: boolean;
  /** not_configured, model_required, unauthorized, payment_required, unsupported or network. */
  error: string;
  balances: { currency: string; total: string }[];
  /**
   * The test asked for the service's models, as it does for a model other
   * than DeepSeek's: models counts them, missing says that the chosen model
   * is not among them.
   */
  listed: boolean;
  models: number;
  missing: boolean;
}
/** The models a service offers, at the address as the client will use it. */
export interface ModelList {
  baseUrl: string;
  models: string[];
}
/** One call of the model for a question, in the desktop client's spending log. */
export interface SpendingCall {
  /** When the answer came back (ISO time). */
  at: string;
  model: string;
  inputTokens: number;
  cachedInputTokens: number;
  outputTokens: number;
  /** In li (0.001 yuan); when known is false the service did not say, and it is what the call could have cost. */
  costLi: number;
  known: boolean;
  latencyMs: number;
}
/** One question in the desktop client's spending log: what its calls of the model cost. */
export interface QuestionSpending {
  /** Empty for calls recorded before the client noted their question. */
  question: string;
  /** level (a homework's level) or exercise (an exam paper); empty when not known. */
  kind: 'level' | 'exercise' | '';
  course: string;
  homeworkId: number;
  exerciseId: number;
  homework: string;
  /** The level's place in its homework, from 1; 0 when not known. */
  position: number;
  title: string;
  /** The sum of its calls' costs, in li (0.001 yuan). */
  costLi: number;
  /** Oldest first. */
  calls: SpendingCall[];
  passed: boolean;
  /** Not passed and at the question limit in force: it gets no more calls until the limit goes up. */
  capped: boolean;
}
