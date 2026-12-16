import { describe, expect, it } from 'vitest';
import { liText, modelTestText, questionName } from '../../web/src/local';
import type { Homework, LocalCloudState, ModelTestResult, QuestionSpending, ReleaseHistoryEntry } from '../../web/src/types';
import {
  balanceText, clockOf, cloudState, compareVersions, dayOf, deadlineAt, deepSeekAddress, historyDate, homeworkComplete, initial, mergeHistory, pastDeadline, providerName,
  secondsSince, shortName, stampOf, stopwatch, timeSpan, todayLine, tokens,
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

  it('stamps a call to the second, past midnight as 00', () => {
    expect(stampOf('2026-12-14T13:05:09Z')).toBe('12月14日 21:05:09');
    expect(stampOf('2026-12-14T16:00:30Z')).toBe('12月15日 00:00:30');
    expect(stampOf('')).toBe('');
  });

  it('spans the calls of a question', () => {
    expect(timeSpan('2026-12-14T16:10:00Z', '2026-12-14T16:22:00Z', now)).toBe('今天 00:10–00:22');
    expect(timeSpan('2026-12-14T16:10:00Z', '2026-12-14T16:10:40Z', now)).toBe('今天 00:10');
    expect(timeSpan('2026-12-14T15:50:00Z', '2026-12-14T16:10:00Z', now)).toBe('昨天 23:50 – 今天 00:10');
    expect(timeSpan('2026-12-12T03:00:00Z', undefined, now)).toBe('12月12日 11:00');
    expect(timeSpan(undefined, undefined, now)).toBe('');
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

  it('knows the DeepSeek address, where the model may choose itself', () => {
    expect(deepSeekAddress('')).toBe(true);
    expect(deepSeekAddress(' https://api.deepseek.com/ ')).toBe(true);
    expect(deepSeekAddress('https://api.example.org/v1')).toBe(false);
    expect(deepSeekAddress('https://api.deepseek.com.example.org')).toBe(false);
  });

  it('says what a test of the service found', () => {
    const result = (fields: Partial<ModelTestResult>): ModelTestResult => ({ ok: true, error: '', balances: [], listed: false, models: 0, missing: false, ...fields });
    expect(modelTestText(result({ balances: [{ currency: 'CNY', total: '18.40' }] }))).toBe('连接正常，账户余额 18.40 元');
    expect(modelTestText(result({ listed: true, models: 6 }))).toBe('连接正常，这个服务有你选的模型');
    expect(modelTestText(result({ listed: true, models: 6, missing: true }))).toBe('连上了，但这个服务列出的 6 个模型里没有你选的模型：检查模型名');
    expect(modelTestText(result({ ok: false, error: 'unsupported', listed: true }))).toBe('这个服务没有模型列表，没法验证 key，但不影响使用');
    expect(modelTestText(result({ ok: false, error: 'unsupported' }))).toBe('这个接口地址不支持查询余额，无法验证 key，但不影响使用');
  });

  it('shows the balance a passed test read', () => {
    expect(balanceText(null)).toBe('');
    expect(balanceText({ ok: false, error: 'unauthorized', balances: [{ currency: 'CNY', total: '18.40' }], listed: false, models: 0, missing: false })).toBe('');
    expect(balanceText({ ok: true, error: '', balances: [{ currency: 'CNY', total: '18.40' }, { currency: 'USD', total: '1.00' }], listed: false, models: 0, missing: false })).toBe('18.40 元、1.00 USD');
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

describe('spending log', () => {
  const q = (fields: Partial<QuestionSpending>): QuestionSpending => ({
    question: '', kind: '', course: '', homeworkId: 0, exerciseId: 0, homework: '', position: 0, title: '', costLi: 0, calls: [], passed: false, capped: false, ...fields,
  });

  it('writes amounts to the li only when they need it', () => {
    expect(liText(0)).toBe('0');
    expect(liText(13)).toBe('0.013');
    expect(liText(130)).toBe('0.13');
    expect(liText(1000)).toBe('1');
    expect(liText(1234)).toBe('1.234');
  });

  it('counts tokens with thousands marked', () => {
    expect(tokens(12345)).toBe('12,345');
    expect(tokens(-1)).toBe('0');
  });

  it('names a level, an exam paper and a call without its question', () => {
    expect(questionName(q({ kind: 'level', homework: '栈与队列', position: 3, title: '表达式求值' }))).toEqual({ title: '表达式求值', where: '《栈与队列》第 3 关' });
    expect(questionName(q({ kind: 'level', homework: '栈与队列', position: 3 }))).toEqual({ title: '第 3 关', where: '《栈与队列》' });
    expect(questionName(q({ kind: 'level' }))).toEqual({ title: '没记下名字的一关', where: '' });
    expect(questionName(q({ kind: 'exercise', title: '期中测验' }))).toEqual({ title: '期中测验', where: '考试' });
    expect(questionName(q({}))).toEqual({ title: '没记下是哪道题', where: '较早版本记的花费' });
  });
});

describe('version history', () => {
  const entry = (version: string, title = ''): ReleaseHistoryEntry => ({ version, date: '2026-12-16', title, notes: '说明' });
  it('orders versions by number', () => {
    expect(compareVersions('0.1.99', '0.1.220')).toBeLessThan(0);
    expect(compareVersions('0.2.0', '0.1.220')).toBeGreaterThan(0);
    expect(compareVersions('0.1.220', '0.1.220')).toBe(0);
  });
  it('writes the day in Chinese', () => {
    expect(historyDate('2026-12-06')).toBe('2026年12月6日');
    expect(historyDate('')).toBe('');
  });
  it('puts what an update brings above the built-in history, each version once', () => {
    const merged = mergeHistory('0.1.220', [entry('0.1.220', '这一版'), entry('0.1.219'), entry('0.1.99')], [entry('0.1.222'), entry('0.1.221'), entry('0.1.220', '更新里的')]);
    expect(merged.map(item => item.version)).toEqual(['0.1.222', '0.1.221', '0.1.220', '0.1.219', '0.1.99']);
    expect(merged[2].title).toBe('这一版');
    expect(mergeHistory('', [entry('0.1.219')], [entry('0.1.220')]).map(item => item.version)).toEqual(['0.1.220', '0.1.219']);
  });
});
