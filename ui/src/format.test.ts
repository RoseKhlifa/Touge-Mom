import { describe, expect, it } from 'vitest';
import type { Homework, LocalCloudState } from '../../web/src/types';
import {
  balanceText, clockOf, cloudState, dayOf, deadlineAt, homeworkComplete, initial, pastDeadline, providerName, secondsSince, shortName, stopwatch, todayLine,
} from './format';

const homework = (fields: Partial<Homework> = {}): Homework => ({ id: 1, name: '示例实验', status: '进行中', ...fields });

describe('Beijing wall time', () => {
  // 16:30 UTC is 00:30 the next day in Beijing.
  const now = new Date('2026-12-14T16:30:00Z');

  it('names the day the service sees', () => {
    expect(todayLine(now)).toBe('12月15日 星期二');
  });

  it('groups records by their Beijing day', () => {
    expect(dayOf('2026-12-14T16:10:00Z', now)).toBe('今天');
    expect(dayOf('2026-12-14T15:50:00Z', now)).toBe('昨天');
    expect(dayOf('2026-12-12T03:00:00Z', now)).toBe('12月12日');
    expect(dayOf(undefined, now)).toBe('更早');
    expect(dayOf('not a date', now)).toBe('更早');
  });

  it('shows clock times in Beijing', () => {
    expect(clockOf('2026-12-14T13:05:00Z')).toBe('21:05');
    expect(clockOf('')).toBe('');
  });

  it('reads deadlines without an offset as Beijing time', () => {
    expect(deadlineAt({ deadline: '2026-12-20 23:59' })).toBe(Date.UTC(2026, 11, 20, 15, 59));
    expect(deadlineAt({ deadline: '2026-12-20T23:59:30' })).toBe(Date.UTC(2026, 11, 20, 15, 59, 30));
    expect(deadlineAt({ deadline: '2026-12-20T15:59:00Z' })).toBe(Date.UTC(2026, 11, 20, 15, 59));
    expect(deadlineAt({ deadline: '' })).toBeNaN();
    expect(deadlineAt({})).toBeNaN();
  });
});

describe('stopwatch', () => {
  it('counts minutes, then hours', () => {
    expect(stopwatch(0)).toBe('0:00');
    expect(stopwatch(279.9)).toBe('4:39');
    expect(stopwatch(3725)).toBe('1:02:05');
    expect(stopwatch(-5)).toBe('0:00');
  });

  it('measures from a recorded moment', () => {
    const end = Date.parse('2026-12-14T10:01:30Z');
    expect(secondsSince('2026-12-14T10:00:00Z', end)).toBe(90);
    expect(secondsSince('2026-12-14T10:05:00Z', end)).toBe(0);
    expect(secondsSince(undefined, end)).toBe(0);
  });
});

describe('model service', () => {
  it('names the provider from its address', () => {
    expect(providerName('')).toBe('DeepSeek');
    expect(providerName('https://api.deepseek.com')).toBe('DeepSeek');
    expect(providerName('https://api.example.org/v1')).toBe('example.org');
    expect(providerName('not an address')).toBe('自定义接口');
  });

  it('shows the balance a passed test read', () => {
    expect(balanceText(null)).toBe('');
    expect(balanceText({ ok: false, error: 'unauthorized', balances: [{ currency: 'CNY', total: '18.40' }] })).toBe('');
    expect(balanceText({ ok: true, error: '', balances: [{ currency: 'CNY', total: '18.40' }, { currency: 'USD', total: '1.00' }] })).toBe('18.40 元、1.00 USD');
  });
});

describe('cloudState', () => {
  const cloud = (fields: Partial<LocalCloudState>): LocalCloudState => ({ enabled: true, reachable: true, tooOld: false, minimumVersion: '', pending: 0, sent: 0, ...fields });

  it('says what each state means for the work', () => {
    expect(cloudState(cloud({}))).toMatchObject({ word: '正常', warn: false });
    expect(cloudState(cloud({ reachable: false }))).toMatchObject({ word: '连不上', warn: true });
    expect(cloudState(cloud({ tooOld: true, minimumVersion: 'v0.2.0' })).detail).toContain('v0.2.0');
    expect(cloudState(cloud({ enabled: false }))).toMatchObject({ word: '没有接入', warn: true });
  });

  it('never repeats the page name in its title', () => {
    for (const state of [cloud({}), cloud({ reachable: false }), cloud({ tooOld: true }), cloud({ enabled: false })]) {
      expect(cloudState(state).title).not.toContain('云端题库');
    }
  });
});

describe('assignments', () => {
  it('is past its deadline by time or by status', () => {
    const now = Date.UTC(2026, 11, 20, 16, 0);
    expect(pastDeadline(homework({ deadline: '2026-12-20 23:59' }), now)).toBe(true);
    expect(pastDeadline(homework({ deadline: '2026-12-21 00:30' }), now)).toBe(false);
    expect(pastDeadline(homework({ status: '已截止' }), now)).toBe(true);
    expect(pastDeadline(homework({}), now)).toBe(false);
  });

  it('is complete only when every required level is known to be passed', () => {
    expect(homeworkComplete(homework({ requiredProgressKnown: true, requiredChallengeCount: 4, finishedRequiredChallengeCount: 4 }))).toBe(true);
    expect(homeworkComplete(homework({ requiredProgressKnown: true, requiredChallengeCount: 4, finishedRequiredChallengeCount: 3 }))).toBe(false);
    expect(homeworkComplete(homework({ requiredProgressKnown: false, requiredChallengeCount: 4, finishedRequiredChallengeCount: 4 }))).toBe(false);
    expect(homeworkComplete(homework({ requiredProgressKnown: true }))).toBe(false);
  });
});

describe('names', () => {
  it('shortens course names for tags', () => {
    expect(shortName('操作系统')).toBe('操作系统');
    expect(shortName('数据结构与算法（2026 秋）')).toBe('数据结构与算…');
    expect(shortName('【实验班】')).toBe('【实验班】');
  });

  it('takes the first character for a badge', () => {
    expect(initial(' 示例同学')).toBe('示');
    expect(initial('')).toBe('我');
  });
});
