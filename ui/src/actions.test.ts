// The account switch, run against a sample service. The module reads a few
// browser globals as it loads, so they are stood in before it is imported.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import type { AnswerJob, Course, LocalAccount, LocalSettings, User } from '../../web/src/types';

vi.stubGlobal('window', { setTimeout, clearTimeout, open: () => null, location: { search: '' } });
vi.stubGlobal('location', { search: '' });

type Actions = typeof import('./actions');
type Store = typeof import('./store');
type Api = typeof import('./api');
let actions: Actions, store: Store, apiModule: Api;
beforeAll(async () => {
  apiModule = await import('./api');
  store = await import('./store');
  actions = await import('./actions');
});

const user = (name: string): User => ({ login: name, name, userId: 1 } as unknown as User);
const course = (identifier: string): Course => ({ identifier, name: `课程 ${identifier}` });
const runningJob: AnswerJob = { id: 'old-job', status: 'running', phase: 'running', kind: 'answer', request: { scope: 'all', mode: 'submit' }, created_at: '2026-12-17T10:00:00Z', updated_at: '2026-12-17T10:00:00Z' };
const account = (id: string): LocalAccount => ({ id, name: `账号 ${id}`, password: true } as unknown as LocalAccount);

function fakeApi(overrides: Record<string, unknown>) {
  const base: Record<string, unknown> = {
    courses: async () => [course('NEW')],
    jobs: async () => ({ jobs: [] }),
    localSettings: async () => store.useApp.getState().local,
    homeworks: async () => [],
    exercises: async () => ({ items: [] }),
    leaveAccount: async () => undefined,
  };
  apiModule.useSampleApi({ ...base, ...overrides } as never);
}

function onOldAccount(): void {
  store.useApp.setState({
    phase: 'signedIn', user: user('旧账号'), courses: [course('OLD')], coursesState: 'ready', jobs: [runningJob],
    failed: { 'homeworks:OLD': true }, creating: true, jobActions: { 'old-job': 'stopping' },
    local: { accounts: [account('a'), account('b')] } as unknown as LocalSettings,
  });
}

afterEach(() => { vi.restoreAllMocks(); });

describe('switching accounts', () => {
  it('shows nothing of the account before, and a start under way does not stick', async () => {
    onOldAccount();
    fakeApi({ useAccount: async () => undefined, me: async () => user('新账号') });
    await actions.switchAccount('b');
    const state = store.useApp.getState();
    expect(state.user?.name).toBe('新账号');
    expect(state.courses.map(item => item.identifier)).not.toContain('OLD');
    expect(state.jobs.some(job => job.id === 'old-job')).toBe(false);
    expect(state.failed).toEqual({});
    expect(state.creating).toBe(false);
    expect(state.jobActions).toEqual({});
  });

  it('never stays on the old account once the service has switched', async () => {
    onOldAccount();
    fakeApi({ useAccount: async () => undefined, me: async () => { throw new Error('network'); } });
    await actions.switchAccount('b');
    const state = store.useApp.getState();
    expect(state.phase).toBe('signedOut');
    expect(state.user).toBeNull();
    expect(state.signInPick).toBe('b');
    expect(state.jobs).toEqual([]);
  });

  it('stays on the account shown when the service did not switch', async () => {
    onOldAccount();
    fakeApi({ useAccount: async () => { throw new Error('network'); }, me: async () => user('新账号') });
    await actions.switchAccount('b');
    const state = store.useApp.getState();
    expect(state.phase).toBe('signedIn');
    expect(state.user?.name).toBe('旧账号');
  });
});
