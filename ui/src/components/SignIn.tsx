import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent, type KeyboardEvent } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { ApiRequestError } from '../../../web/src/api';
import { modelTestText } from '../../../web/src/local';
import type { LocalAccount, User } from '../../../web/src/types';
import { api } from '../api';
import { courseCache, finishFirstRun, forgetAccount, mustSignIn, openHelp, refreshLocal, resumeUnreachable, retryResume, saveLocal, signedIn, signInAgainText, testModel } from '../actions';
import { accountLine, balanceText, initial } from '../format';
import { Icon } from '../icons';
import { loginErrorText, smsErrorText, wechatLogin, type LoginMode, type WechatStatus } from '../login';
import { useApp } from '../store';
import { Spinner, tip } from './bits';
import { SourceCards, SourceList } from './Source';

function Steps({ step }: { step: 1 | 2 }) {
  const steps = ['登录头歌', '设置模型', '开始做'];
  return (
    <div className="steps" aria-label={`第 ${step} 步，共 3 步`}>
      {steps.map((label, index) => (
        <span key={label} style={{ display: 'contents' }}>
          {index ? <i /> : null}
          <span className={index + 1 === step ? 'on' : index + 1 < step ? 'done' : ''}><b>{index + 1 < step ? '✓' : index + 1}</b>{label}</span>
        </span>
      ))}
    </div>
  );
}

function Pitch() {
  return (
    <div className="fr-left">
      <h2>选好课程，<br />剩下的<em>交给我们</em>。</h2>
      <p>用头歌账号登录，挑出没做完的作业。程序开着就会一直做下去，每一份、每一关都看得到。</p>
      <SourceCards />
      <p className="fr-more"><button type="button" className="link" onClick={() => openHelp('source')}><Icon name="help" />答案从哪来，花不花钱？</button></p>
    </div>
  );
}

const wechatCopy: Record<WechatStatus, [string, string]> = {
  idle: ['微信扫码登录', '用已经绑定头歌账号的微信扫一扫。'],
  starting: ['正在获取二维码…', '请稍候。'],
  waiting: ['请用微信扫一扫', '用已经绑定头歌账号的微信扫码，再在手机上确认登录。'],
  scanned: ['已扫码，请在手机上确认', '确认以后会自动进入你的课程。'],
  canceled: ['这次微信登录取消了', '可以重新获取二维码，或者换一种登录方式。'],
  expired: ['二维码过期了', '重新获取二维码再扫。'],
  failed: ['微信登录没有完成', '可以重新获取二维码，或者换一种登录方式。'],
};

function Wechat({ onUser }: { onUser: (user: User) => void }) {
  useSyncExternalStore(wechatLogin.subscribe, wechatLogin.snapshot);
  useEffect(() => {
    wechatLogin.start(onUser);
    return () => { void wechatLogin.stop().catch(() => {}); };
  }, [onUser]);
  // The image that would not load, so a broken code offers a new one instead of an empty frame.
  const [broken, setBroken] = useState(-1);
  const status = wechatLogin.status;
  const showing = status === 'waiting' || status === 'scanned';
  const failed = showing && broken === wechatLogin.image;
  const [title, text] = failed ? ['二维码没加载出来', '重新获取一次；还不行就换一种登录方式。'] : wechatCopy[status];
  return (
    <div className="qr" role="status">
      {showing && !failed ? <img src={`/api/auth/wechat/image?v=${wechatLogin.image}`} alt="微信登录二维码" width={168} height={168} onError={() => setBroken(wechatLogin.image)} /> : null}
      <b>{title}</b>
      <p>{wechatLogin.error || text}</p>
      {(showing && !failed) || status === 'starting' ? null : <button type="button" className="btn" onClick={() => wechatLogin.start(onUser)}>{status === 'idle' ? '获取二维码' : '重新获取二维码'}</button>}
    </div>
  );
}

/** Check is a checkbox drawn as the exercise book's red box. */
function Check({ checked, label, disabled = false, onChange }: { checked: boolean; label: string; disabled?: boolean; onChange: (value: boolean) => void }) {
  return (
    <button type="button" className="chk" role="checkbox" aria-checked={checked} disabled={disabled} onClick={() => onChange(!checked)}>
      <span className={checked ? 'box on' : 'box'} aria-hidden="true" />{label}
    </button>
  );
}

const isPhone = (value: string): boolean => /^1\d{10}$/.test(value.trim());
/** The dots a remembered password shows as; the password itself never comes to the page. */
const filledDots = '••••••••';

/**
 * AccountField is the account box: typed, or picked from the accounts that
 * signed in on this computer, each with its name and account and, under the
 * pointer, an × that deletes it from the list.
 */
function AccountField({ value, accounts, picked, disabled, onType, onPick }: {
  value: string; accounts: LocalAccount[]; picked: string; disabled: boolean;
  onType: (value: string) => void; onPick: (account: LocalAccount) => void;
}) {
  const [open, setOpen] = useState(false);
  const [hi, setHi] = useState(-1);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return undefined;
    const away = (event: PointerEvent): void => { if (!box.current?.contains(event.target as Node)) setOpen(false); };
    document.addEventListener('pointerdown', away, true);
    return () => document.removeEventListener('pointerdown', away, true);
  }, [open]);
  const shown = open && accounts.length > 0;
  const toggle = (): void => {
    setHi(accounts.findIndex(account => account.id === picked));
    setOpen(value => !value);
  };
  const choose = (account: LocalAccount): void => { setOpen(false); onPick(account); };
  const keys = (event: KeyboardEvent<HTMLInputElement>): void => {
    if (!accounts.length) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (!shown) { toggle(); return; }
      setHi(index => (index + (event.key === 'ArrowDown' ? 1 : accounts.length - 1)) % accounts.length);
    } else if (event.key === 'Enter' && shown && hi >= 0) {
      event.preventDefault();
      choose(accounts[hi]);
    } else if (event.key === 'Escape' && shown) {
      event.preventDefault();
      event.stopPropagation();
      setOpen(false);
    }
  };
  return (
    <div className="field">
      <label htmlFor="login-account">头歌账号</label>
      <div className="combo" ref={box}>
        <input className="inp" id="login-account" role="combobox" aria-expanded={shown} aria-controls="login-accounts" aria-autocomplete="none"
          aria-activedescendant={shown && hi >= 0 ? `login-account-${hi}` : undefined} value={value} disabled={disabled}
          onChange={event => onType(event.target.value)} onKeyDown={keys}
          autoComplete="username" autoCapitalize="none" spellCheck={false} placeholder="手机号 / 邮箱 / 学号" maxLength={120} />
        {accounts.length ? (
          <button type="button" className="ib sm" tabIndex={-1} aria-label="选择登录过的账号" aria-expanded={shown} disabled={disabled} onClick={toggle}>
            <Icon name="down" />
          </button>
        ) : null}
        {shown ? (
          <ul className="combo-list" id="login-accounts" role="listbox" aria-label="登录过的账号">
            {accounts.map((account, index) => (
              <li key={account.id} id={`login-account-${index}`} role="option" aria-selected={account.id === picked}
                className={index === hi ? 'combo-opt hi' : 'combo-opt'} onMouseEnter={() => setHi(index)} onClick={() => choose(account)}>
                <span className="ava">{initial(account.name)}</span>
                <span className="combo-txt"><b>{account.name}</b>{accountLine(account) ? <span>{accountLine(account)}</span> : null}</span>
                <button type="button" className="combo-x" tabIndex={-1} aria-label={`从列表里删掉 ${account.name}`} {...tip('从列表里删掉')}
                  onClick={event => { event.stopPropagation(); void forgetAccount(account); }}>
                  <Icon name="x" />
                </button>
              </li>
            ))}
          </ul>
        ) : null}
      </div>
    </div>
  );
}

function LoginCard() {
  const { note, local, pick } = useApp(useShallow(state => ({ note: state.signInNote, local: state.local, pick: state.signInPick })));
  const accounts = local?.accounts ?? [];
  // Without a keychain the client keeps nothing, so there is nothing to choose.
  const canKeep = Boolean(local) && local?.secretStore !== 'memory';
  // The card opens on the account chosen to switch to, else the last one used.
  const [first] = useState(() => (pick === '' ? undefined : pick ? accounts.find(account => account.id === pick) : accounts[0]));
  const [pickedId, setPickedId] = useState(first?.id ?? '');
  const picked = accounts.find(account => account.id === pickedId);
  const [mode, setMode] = useState<LoginMode>(() => (first && !first.password && (first.way === 'sms' || first.way === 'wechat') ? first.way : 'password'));
  const [account, setAccount] = useState(first?.account ?? '');
  const [password, setPassword] = useState('');
  const [phone, setPhone] = useState(first && isPhone(first.account) ? first.account : '');
  const [code, setCode] = useState('');
  const [reveal, setReveal] = useState(false);
  const [remember, setRemember] = useState(Boolean(first?.password));
  // Signing in by itself is chosen afresh with each sign-in: the box starts
  // unticked and does not follow the account chosen.
  const [auto, setAuto] = useState(false);
  // The student wiped the filled-in password, to type another.
  const [wiped, setWiped] = useState(false);
  const [busy, setBusy] = useState<'' | 'login' | 'code'>('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [cooldownUntil, setCooldownUntil] = useState(0);
  const [, tick] = useState(0);
  const attempt = useRef(0);
  const passwordBox = useRef<HTMLInputElement>(null);
  const seconds = Math.max(0, Math.ceil((cooldownUntil - Date.now()) / 1000));
  useEffect(() => {
    if (!seconds) return undefined;
    const timer = window.setTimeout(() => tick(value => value + 1), 1000);
    return () => window.clearTimeout(timer);
  });
  // The card opens on an account whose password is to be typed: the cursor waits there.
  useEffect(() => {
    if (first && first.account && !first.password && mode === 'password') passwordBox.current?.focus();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  // A WeChat sign-in tells the client, with each poll, whether to sign in by itself next time.
  useEffect(() => { wechatLogin.choice = canKeep ? { rememberPassword: false, auto } : undefined; }, [auto, canKeep]);

  const onUser = useRef((user: User) => { courseCache.clear(); signedIn(user); }).current;
  // The account chosen has its password remembered: the password box shows it
  // filled in, and signing in takes what is kept for the account.
  const filled = mode === 'password' && picked !== undefined && picked.password && !password && !wiped && account.trim() === picked.account;

  const switchTo = (next: LoginMode): void => {
    if (busy || next === mode) return;
    attempt.current++;
    setMode(next); setError(''); setNotice(''); setReveal(false); setPassword(''); setCode('');
    if (next === 'sms' && !phone && isPhone(account)) setPhone(account.trim());
  };
  const pickAccount = (item: LocalAccount): void => {
    if (busy) return;
    attempt.current++;
    setPickedId(item.id); setAccount(item.account); setPassword(''); setReveal(false); setWiped(false); setError(''); setNotice('');
    setRemember(item.password);
    if (isPhone(item.account)) setPhone(item.account);
    if (!item.password && (item.way === 'sms' || item.way === 'wechat')) { setMode(item.way); setCode(''); return; }
    if (!item.password) window.setTimeout(() => (item.account ? passwordBox.current : document.getElementById('login-account'))?.focus(), 0);
  };
  const typeAccount = (value: string): void => {
    setAccount(value);
    if (picked && value.trim() !== picked.account) setPickedId('');
  };

  const submit = async (event: FormEvent): Promise<void> => {
    event.preventDefault();
    if (busy) return;
    const sms = mode === 'sms';
    const login = (sms ? phone : account).trim();
    const saved = filled ? picked : undefined;
    if (!saved && (sms ? !isPhone(login) || !code.trim() : !login || !password)) {
      setError(sms ? '请输入手机号和短信验证码。' : '请输入头歌账号和密码。');
      return;
    }
    const mine = ++attempt.current;
    const secret = sms ? code.trim() : password;
    if (sms) setCode(''); else setPassword('');
    setBusy('login'); setError(''); setNotice('');
    try {
      // A WeChat sign-in left on the other tab must end before this one starts.
      await wechatLogin.settled();
      let user: User;
      if (saved) {
        await api.useAccount(saved.id, { auto, ...(remember ? {} : { forget_password: true }) });
        user = await api.me();
      } else {
        const choice = canKeep ? { rememberPassword: !sms && remember, auto } : undefined;
        user = sms ? await api.loginWithPhone(login, secret, choice) : await api.login(login, secret, choice);
      }
      if (mine !== attempt.current) return;
      onUser(user);
    } catch (failure) {
      if (mine !== attempt.current) return;
      setBusy('');
      if (saved && mustSignIn(failure)) {
        setError(signInAgainText(failure, saved));
        void refreshLocal();
        if (saved.way === 'sms' || saved.way === 'wechat') {
          setMode(saved.way);
          if (isPhone(saved.account)) setPhone(saved.account);
        } else window.setTimeout(() => passwordBox.current?.focus(), 0);
        return;
      }
      setError(saved ? (failure instanceof ApiRequestError ? `${failure.message}。` : '登录暂未完成，请稍后再试。') : loginErrorText(failure, sms ? 'sms' : 'password'));
    }
  };

  const sendCode = async (): Promise<void> => {
    if (busy || seconds) return;
    const number = phone.trim();
    if (!isPhone(number)) { setError('请输入 11 位头歌绑定手机号。'); setNotice(''); return; }
    const mine = attempt.current;
    setBusy('code'); setError(''); setNotice('');
    try {
      await api.sendPhoneCode(number);
      if (mine !== attempt.current) return;
      setCooldownUntil(Date.now() + 60_000);
      setNotice('验证码已发送，请查收短信。');
    } catch (failure) {
      if (mine !== attempt.current) return;
      const result = smsErrorText(failure);
      if (result.cooldown) setCooldownUntil(Date.now() + 60_000);
      setError(result.text);
    } finally {
      if (mine === attempt.current) setBusy('');
    }
  };

  return (
    <form className="card" onSubmit={event => void submit(event)} noValidate>
      <span className="washi" aria-hidden="true" />
      <h3>登录</h3>
      <p className="sub2">头歌账号就是这里的账号，不用另外注册。</p>
      <div className="ways" role="tablist" aria-label="登录方式">
        {([['password', '账号密码'], ['sms', '手机验证码'], ['wechat', '微信扫码']] as [LoginMode, string][]).map(([key, label]) => (
          <button key={key} type="button" role="tab" aria-selected={mode === key} className={mode === key ? 'is-on' : ''} disabled={Boolean(busy)} onClick={() => switchTo(key)}>{label}</button>
        ))}
      </div>
      <div className="way-body">
        {mode === 'password' ? (
          <>
            <AccountField value={account} accounts={accounts} picked={pickedId} disabled={Boolean(busy)} onType={typeAccount} onPick={pickAccount} />
            <div className="field">
              <label htmlFor="login-password">头歌密码</label>
              <div className="pw">
                <input className={filled ? 'inp filled' : 'inp'} id="login-password" ref={passwordBox} type={reveal ? 'text' : 'password'} value={password} onChange={event => setPassword(event.target.value)}
                  onKeyDown={event => { if (filled && (event.key === 'Backspace' || event.key === 'Delete')) setWiped(true); }}
                  autoComplete="current-password" maxLength={512} aria-description={filled ? '已记住密码' : undefined}
                  placeholder={filled ? filledDots : '输入头歌密码'} />
                {password ? <button type="button" className="ib sm" aria-pressed={reveal} aria-label={reveal ? '隐藏密码' : '显示密码'} onClick={() => setReveal(value => !value)}><Icon name={reveal ? 'eye-off' : 'eye'} /></button> : null}
              </div>
            </div>
          </>
        ) : mode === 'sms' ? (
          <>
            <div className="field">
              <label htmlFor="login-phone">头歌绑定的手机号</label>
              <input className="inp" id="login-phone" type="tel" inputMode="tel" value={phone} onChange={event => setPhone(event.target.value)} autoComplete="tel" placeholder="11 位手机号" maxLength={11} />
            </div>
            <div className="codeline">
              <div className="field">
                <label htmlFor="login-code">短信验证码</label>
                <input className="inp" id="login-code" inputMode="numeric" value={code} onChange={event => setCode(event.target.value)} autoComplete="one-time-code" placeholder="输入验证码" maxLength={128} />
              </div>
              <button type="button" className="btn" disabled={Boolean(busy) || seconds > 0} onClick={() => void sendCode()}>
                {busy === 'code' ? '正在发送' : seconds > 0 ? `${seconds} 秒后重发` : '获取验证码'}
              </button>
            </div>
          </>
        ) : <Wechat onUser={onUser} />}
        {canKeep ? (
          <div className="chks">
            {mode === 'password' ? <Check checked={remember} label="记住密码" disabled={Boolean(busy)} onChange={setRemember} /> : null}
            <Check checked={auto} label="自动登录" disabled={Boolean(busy)} onChange={setAuto} />
          </div>
        ) : null}
        {note && !error ? <div className="warnline" role="status"><Icon name="bang" /><span>{note}{note === resumeUnreachable ? <> <button type="button" className="link" onClick={() => void retryResume()}>再试一次</button></> : null}</span></div> : null}
        {error ? <div className="warnline" role="alert"><Icon name="bang" /><span>{error}</span></div> : null}
        {notice ? <div className="okline" role="status"><Icon name="tick" /><span>{notice}</span></div> : null}
        {mode === 'wechat' ? null : (
          <button type="submit" className="btn red lg way-go" disabled={Boolean(busy)}>{busy === 'login' ? <><Spinner />正在登录</> : '登录'}</button>
        )}
      </div>
      {local && !canKeep ? <p className="fine">这台电脑记不住账号和密码，每次打开都要重新登录。</p> : null}
    </form>
  );
}

function Resuming() {
  const name = useApp(state => (state.local?.accounts[0]?.auto ? state.local.accounts[0].name : ''));
  return (
    <div className="card" role="status">
      <span className="washi" aria-hidden="true" />
      <h3>登录</h3>
      <p className="sub2" style={{ display: 'flex', alignItems: 'center', gap: 8, margin: 0 }}><Spinner />{name ? `正在自动登录 ${name}…` : '正在打开…'}</p>
    </div>
  );
}

function ModelStep() {
  const { local, testing, saving, test } = useApp(useShallow(state => ({ local: state.local, testing: state.testing, saving: state.saving, test: state.modelTest })));
  const [key, setKey] = useState('');
  const configured = Boolean(local?.model.configured);
  const passed = configured && test?.ok === true;
  const check = async (): Promise<void> => {
    if (key.trim() && !(await saveLocal({ api_key: key.trim() }))) return;
    setKey('');
    await testModel(true);
  };
  const balance = balanceText(test);
  return (
    <div className="card">
      <span className="washi" aria-hidden="true" />
      <h3>设置模型</h3>
      <p className="sub2">每一关的答案按这个顺序来：</p>
      <SourceList />
      <div className="field">
        <label htmlFor="first-key">DeepSeek API key（题库里没有答案时才用）</label>
        <div className="keyline">
          <input className="inp num" id="first-key" type="password" value={key} onChange={event => setKey(event.target.value)} placeholder={configured ? `已填写 ${local?.model.keyHint ?? ''}` : 'sk-...'} autoComplete="off" spellCheck={false} />
          <button type="button" className="btn" disabled={testing || saving || (!key.trim() && !configured)} onClick={() => void check()}>{testing || saving ? <><Spinner />正在测试</> : '测试连接'}</button>
        </div>
      </div>
      {test && configured ? (
        test.ok
          ? <div className="okline"><Icon name="tick" />连接正常{balance ? <> · 余额 <span className="num">{balance}</span></> : null}</div>
          : <div className="warnline"><Icon name="bang" /><span>{modelTestText(test)}</span></div>
      ) : null}
      <p className="fine">
        还没有 key？<button type="button" className="link" onClick={() => openHelp('key')}>怎么申请 DeepSeek key</button>。每道题默认最多花 0.5 元，可以在设置里改。
      </p>
      <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end', flexWrap: 'wrap' }}>
        <button type="button" className="btn ghost" onClick={finishFirstRun}>先跳过，只做题库里有的</button>
        <button type="button" className="btn red" disabled={!passed && !(configured && test?.error === 'unsupported')} onClick={finishFirstRun}>下一步</button>
      </div>
    </div>
  );
}

export function SignIn() {
  const { phase, firstRun } = useApp(useShallow(state => ({ phase: state.phase, firstRun: state.firstRun })));
  const step = firstRun === 2 ? 2 : firstRun === 1 ? 1 : 0;
  return (
    <section className="fr" aria-label={step === 2 ? '设置模型' : '登录'}>
      {step ? <Steps step={step} /> : null}
      <Pitch />
      {step === 2 ? <ModelStep /> : phase === 'starting' ? <Resuming /> : <LoginCard />}
    </section>
  );
}
