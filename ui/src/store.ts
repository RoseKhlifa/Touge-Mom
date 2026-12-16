import { create } from 'zustand';
import type { ReactNode } from 'react';
import type { AnswerJob, Course, LocalSettings, ModelTestResult, User } from '../../web/src/types';
import type { HelpTopic } from './help';
import type { IconName } from './icons';

export type SkinMode = 'light' | 'dark' | 'auto';
export type Tab = 'courses' | 'progress';
export type CourseTab = 'lab' | 'doc' | 'exam';
export type SettingsPage = 'model' | 'spend' | 'cloud' | 'account' | 'run' | 'look' | 'about';
export type JobAction = 'retry' | 'cancel' | 'stopping';

/** A question before something that cannot simply be undone. */
export interface Confirm {
  kind: 'confirm';
  icon: IconName;
  title: string;
  lead: ReactNode;
  facts?: string[];
  confirm: string;
  cancel?: string;
  /** A second choice in place of the cancel button; the corner button still cancels. */
  alt?: { label: string; run: () => void };
  /** Marks a question that replaces an open one with the same tag. */
  tag?: string;
  warn?: boolean;
  run: () => void;
}
export type Layer = { kind: 'settings' } | { kind: 'update' } | { kind: 'help' } | { kind: 'history' } | Confirm;

export interface Toast {
  id: number;
  text: string;
  kind: 'ok' | 'warn' | 'info';
  action?: { label: string; run: () => void };
  /** A later note with the same tag replaces this one. */
  tag?: string;
}

export interface AppState {
  /** starting: asking the service who is signed in; signedOut shows the sign-in page. */
  phase: 'starting' | 'signedOut' | 'signedIn';
  /** Why the student has to sign in again, shown on the sign-in card. */
  signInNote: string;
  /**
   * The saved account the sign-in card shows first: null for the last one
   * used, '' for none (登录其他账号), else the account chosen to switch to.
   */
  signInPick: string | null;
  user: User | null;
  /** The client's own settings; null when the service has none (a plain browser). */
  local: LocalSettings | null;
  /** The first run's steps: 1 sign in, 2 add a model key; 0 once they are done. */
  firstRun: 0 | 1 | 2;
  /** The note pointing at 完成全部作业 right after the first run. */
  coach: boolean;
  skinMode: SkinMode;
  systemDark: boolean;
  tab: Tab;
  /** The course shown on the right: 'all' or a course identifier. */
  selected: string;
  ctab: CourseTab;
  /** Assignments ticked in the course shown, to do only those. */
  picked: number[];
  search: string;
  /** The task shown on the progress page; empty picks the obvious one. */
  taskSel: string;
  /** The shown task as read on its own, with every level. */
  jobDetail: AnswerJob | null;
  layers: Layer[];
  settingsPage: SettingsPage;
  helpTopic: HelpTopic;
  fly: 'model' | 'acct' | null;
  toasts: Toast[];
  courses: Course[];
  coursesState: 'idle' | 'loading' | 'ready' | 'error';
  coursesAt: number;
  /** Bumps whenever a cached homework or exam list changes. */
  details: number;
  /** The lists that could not be read, as homeworks:<course> or exercises:<course>. */
  failed: Record<string, true>;
  jobs: AnswerJob[];
  creating: boolean;
  jobActions: Record<string, JobAction>;
  saving: boolean;
  testing: boolean;
  modelTest: ModelTestResult | null;
  modelTestAt: number;
  restarting: boolean;
  /** The new version put off with 稍后; the status bar stops pointing at it. */
  updateLater: string;
  /** The version the student chose to skip; only a newer one is announced. */
  skipped: string;
}

function saved(key: string): string {
  try { return localStorage.getItem(key) ?? ''; } catch { return ''; }
}
function savedSkin(): SkinMode {
  const value = saved('tm-skin');
  return value === 'dark' || value === 'auto' ? value : 'light';
}

const darkQuery = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null;

export const useApp = create<AppState>(() => ({
  phase: 'starting',
  signInNote: '',
  signInPick: null,
  user: null,
  local: null,
  firstRun: 0,
  coach: false,
  skinMode: savedSkin(),
  systemDark: darkQuery?.matches ?? false,
  tab: 'courses',
  selected: 'all',
  ctab: 'lab',
  picked: [],
  search: '',
  taskSel: '',
  jobDetail: null,
  layers: [],
  settingsPage: 'model',
  helpTopic: 'source',
  fly: null,
  toasts: [],
  courses: [],
  coursesState: 'idle',
  coursesAt: 0,
  details: 0,
  failed: {},
  jobs: [],
  creating: false,
  jobActions: {},
  saving: false,
  testing: false,
  modelTest: null,
  modelTestAt: 0,
  restarting: false,
  updateLater: '',
  skipped: saved('tm-skipped-version'),
}));

darkQuery?.addEventListener('change', event => useApp.setState({ systemDark: event.matches }));

export const skinOf = (state: Pick<AppState, 'skinMode' | 'systemDark'>): 'light' | 'dark' =>
  state.skinMode === 'auto' ? (state.systemDark ? 'dark' : 'light') : state.skinMode;
