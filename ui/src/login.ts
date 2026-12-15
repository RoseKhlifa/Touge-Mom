import { ApiRequestError } from '../../web/src/api';
import type { SignInChoice, User } from '../../web/src/types';
import { api } from './api';

export type LoginMode = 'password' | 'sms' | 'wechat';
export type WechatStatus = 'idle' | 'starting' | 'waiting' | 'scanned' | 'canceled' | 'expired' | 'failed';

const code = (error: unknown): string => (error instanceof ApiRequestError ? error.code : '') || '';

export function loginErrorText(error: unknown, mode: LoginMode): string {
  const messages: Record<string, string> = {
    AUTH_FAILED: mode === 'sms' ? '手机号或验证码不正确，或验证码已失效。' : '账号或密码不正确，请检查后重新登录。',
    SMS_BINDING_REQUIRED: '该手机号需要先在头歌官网完成账号绑定，再使用验证码登录。',
    SMS_RESTRICTED: '头歌暂不允许该账号使用验证码登录，请前往头歌官网处理登录限制。',
    USER_SUSPENDED: '账号服务暂不可用，请联系服务人员。',
    ACCOUNT_DISABLED: '账号服务暂不可用，请联系服务人员。',
    LOGIN_RATE_LIMITED: '登录有点频繁，请稍后再试。',
  };
  return messages[code(error)] || '登录暂未完成，请稍后再试。';
}

export function smsErrorText(error: unknown): { text: string; cooldown: boolean } {
  const uncertain = '验证码发送结果未确认，请先查看短信，稍后再试。';
  const messages: Record<string, string> = {
    LOGIN_RATE_LIMITED: '获取验证码太频繁，请稍后再试。',
    PHONE_NOT_REGISTERED: '该手机号尚未关联头歌账号。',
    SMS_SEND_FAILED: uncertain,
  };
  return { text: messages[code(error)] || uncertain, cooldown: code(error) !== 'PHONE_NOT_REGISTERED' };
}

export function wechatErrorText(error: unknown): string {
  const messages: Record<string, string> = {
    WECHAT_BINDING_REQUIRED: '该微信尚未关联可用的头歌账号，请先在头歌官网完成绑定，再重新扫码。',
    WECHAT_RESTRICTED: '头歌暂不允许该账号使用微信登录，请使用账号密码或手机验证码登录。',
    WECHAT_LOGIN_EXPIRED: '二维码已过期，请重新获取后扫码。',
    WECHAT_LOGIN_UNAVAILABLE: '微信登录暂时不可用，请稍后重新获取二维码或选择其他登录方式。',
    WECHAT_LOGIN_FAILED: '微信登录暂未完成，请重新获取二维码。',
    LOGIN_RATE_LIMITED: '获取二维码或登录太频繁，请稍后再试。',
    ACCOUNT_DISABLED: '账号服务暂不可用，请联系服务人员。',
  };
  return messages[code(error)] || '微信登录暂未完成，请重新获取二维码。';
}

/** A poll lasts at most ~55 s on the service; one that hangs is given up and repeated. */
const pollTimeoutMs = 70_000;

/**
 * WechatLogin runs one WeChat sign-in at a time. The service may open a
 * session for an attempt, so an attempt the page leaves is canceled with the
 * service, and another sign-in waits until that is done.
 */
class WechatLogin {
  status: WechatStatus = 'idle';
  error = '';
  /** Changes with each new QR code, so the image is fetched again. */
  image = 0;
  /** What the client keeps with the sign-in; each poll carries it, since the one that succeeds signs in. */
  choice: SignInChoice | undefined = undefined;
  private version = 0;
  private listeners = new Set<() => void>();
  private revision = 0;
  private expiresAt = 0;
  private timer = 0;
  private controller?: AbortController;
  private starting?: Promise<void>;
  private canceling?: Promise<void>;
  /** The service may hold an attempt this page started. */
  private active = false;
  /** A cancellation has not reached the service yet. */
  private needsCancel = false;

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  snapshot = (): number => this.version;

  private set(status: WechatStatus, error = ''): void {
    this.status = status;
    this.error = error;
    this.version++;
    for (const listener of this.listeners) listener();
  }

  start(onSuccess: (user: User) => void): void {
    if (this.status === 'starting') return;
    const canceled = this.stop();
    const revision = this.revision;
    this.set('starting');
    let task: Promise<void> | undefined = undefined;
    task = (async () => {
      try {
        await canceled;
        if (revision !== this.revision) return;
        this.active = true;
        const result = await api.startWechatLogin();
        if (revision !== this.revision) return;
        this.expiresAt = Date.now() + result.expiresInSeconds * 1000;
        this.image++;
        this.set('waiting');
        this.schedule(onSuccess);
      } catch (error) {
        if (revision !== this.revision) return;
        this.set('failed', wechatErrorText(error));
      } finally {
        if (this.starting === task) this.starting = undefined;
      }
    })();
    this.starting = task;
  }

  /** stop leaves the attempt and cancels it with the service. */
  stop(): Promise<void> {
    this.revision++;
    window.clearTimeout(this.timer);
    this.controller?.abort();
    this.controller = undefined;
    const starting = this.starting;
    this.starting = undefined;
    if (this.status !== 'idle') this.set('idle');
    if (!this.active && !starting && !this.needsCancel) return this.canceling ?? Promise.resolve();
    this.needsCancel = true;
    this.active = false;
    const previous = this.canceling;
    let run: Promise<void> | undefined = undefined;
    run = (async () => {
      try {
        await previous?.catch(() => {});
        await starting?.catch(() => {});
        await api.cancelWechatLogin();
        this.needsCancel = false;
      } finally {
        if (this.canceling === run) this.canceling = undefined;
      }
    })();
    this.canceling = run;
    return run;
  }

  /** settled resolves once no WeChat attempt can still sign the window in. */
  settled(): Promise<void> {
    return this.needsCancel ? this.stop() : (this.canceling ?? Promise.resolve());
  }

  private schedule(onSuccess: (user: User) => void, delay = 1000): void {
    window.clearTimeout(this.timer);
    if (this.controller || (this.status !== 'waiting' && this.status !== 'scanned')) return;
    this.timer = window.setTimeout(() => void this.poll(onSuccess), delay);
  }

  private async poll(onSuccess: (user: User) => void): Promise<void> {
    if (this.controller || (this.status !== 'waiting' && this.status !== 'scanned')) return;
    if (Date.now() >= this.expiresAt) { this.set('expired'); return; }
    const revision = this.revision, controller = new AbortController();
    this.controller = controller;
    const watchdog = window.setTimeout(() => controller.abort(), pollTimeoutMs);
    try {
      const result = await api.pollWechatLogin(controller.signal, this.choice);
      if (controller.signal.aborted || revision !== this.revision) return;
      if (result.status === 'succeeded') {
        this.active = false;
        this.revision++;
        this.set('idle');
        onSuccess(result.user);
        return;
      }
      this.set(result.status);
    } catch (error) {
      if (controller.signal.aborted || revision !== this.revision) return;
      this.set(code(error) === 'WECHAT_LOGIN_EXPIRED' ? 'expired' : 'failed', wechatErrorText(error));
    } finally {
      window.clearTimeout(watchdog);
      if (this.controller === controller) this.controller = undefined;
      if (revision === this.revision) this.schedule(onSuccess);
    }
  }
}

export const wechatLogin = new WechatLogin();
