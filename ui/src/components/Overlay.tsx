import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { yuan } from '../../../web/src/local';
import { links } from '../api';
import { addAccount, askLogout, dismissToast, openExternal, openHelp, openSettings, switchAccount, testModel } from '../actions';
import { accountLine, balanceText, clockOf, initial, providerName } from '../format';
import { Icon } from '../icons';
import { useApp } from '../store';
import { Spinner } from './bits';

/** The small panels under the model pill and the account button. */
export function Flyout() {
  const { fly, local, test, testAt, testing, user } = useApp(useShallow(state => ({
    fly: state.fly, local: state.local, test: state.modelTest, testAt: state.modelTestAt, testing: state.testing, user: state.user,
  })));
  const box = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState<{ right: number; top: number } | null>(null);
  useLayoutEffect(() => {
    if (!fly) { setPlace(null); return undefined; }
    const measure = (): void => {
      const anchor = document.querySelector<HTMLElement>(`[data-fly="${fly}"]`);
      if (!anchor) { useApp.setState({ fly: null }); return; }
      const rect = anchor.getBoundingClientRect();
      setPlace({ right: Math.max(8, window.innerWidth - rect.right), top: rect.bottom + 6 });
    };
    measure();
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, [fly]);
  useEffect(() => {
    if (!fly) return undefined;
    const away = (event: PointerEvent): void => {
      const target = event.target as HTMLElement;
      if (!target.closest('.fly') && !target.closest('[data-fly]')) useApp.setState({ fly: null });
    };
    document.addEventListener('pointerdown', away, true);
    return () => document.removeEventListener('pointerdown', away, true);
  }, [fly]);
  if (!fly || !place) return null;
  const close = (run: () => void) => () => { useApp.setState({ fly: null }); run(); };
  if (fly === 'model' && local) {
    if (!local.model.configured) {
      return (
        <div className="fly" ref={box} role="dialog" aria-label="模型" style={place}>
          <div className="fly-h"><span className="mk warn"><Icon name="bang" /></span>{local.model.needsModel ? '还没选模型' : '还没设置模型'}</div>
          <p className="fly-p">{local.model.needsModel
            ? `${providerName(local.model.baseUrl)} 要选一个模型才能用。选好以前，题库里有答案的关照常做，没有答案的关先等着。`
            : '做题先查云端题库，题库里有答案的关照常做；没有答案的关，要用你自己的模型 key 请 AI 来做。推荐 DeepSeek。'}</p>
          <div className="fly-foot">
            <button type="button" className="btn sm ghost" onClick={close(() => openHelp('source'))}>答案从哪来</button>
            <button type="button" className="btn sm" onClick={close(() => openHelp('key'))}>怎么申请</button>
            <button type="button" className="btn sm red" onClick={close(() => openSettings('model'))}>去设置</button>
          </div>
        </div>
      );
    }
    const balance = balanceText(test);
    const state = testing ? '正在测试' : !test ? '还没测试' : test.ok ? (test.missing ? '没有这个模型' : '连接正常') : test.error === 'unsupported' ? (test.listed ? '没有模型列表' : '查不了余额') : '连不上';
    const limit = local.spending.questionLimitFen;
    return (
      <div className="fly" ref={box} role="dialog" aria-label="模型" style={place}>
        <div className="fly-h">
          {testing ? <span className="mk busy" /> : test && ((!test.ok && test.error !== 'unsupported') || test.missing) ? <span className="mk warn"><Icon name="bang" /></span> : <span className="mk ok"><Icon name="tick" /></span>}
          {providerName(local.model.baseUrl)}<span className="tag" style={{ marginLeft: 'auto' }}>{state}</span>
        </div>
        <p className="fly-p">云端题库里没有答案的关，才用这个 key 请 AI 来做。<button type="button" className="link" onClick={close(() => openHelp('source'))}>答案从哪来</button></p>
        <dl className="fly-kv">
          <dt>模型</dt><dd className={local.model.model ? 'num path' : undefined}>{local.model.model || '自动'}</dd>
          <dt>API key</dt><dd className="num">{local.model.keyHint}</dd>
          {test?.listed ? null : (
            <><dt>余额</dt><dd>{balance ? <><span className="num">{balance.replace(/ 元$/, '')}</span>{balance.endsWith(' 元') ? ' 元' : ''} · <span className="muted">{clockOf(new Date(testAt).toISOString())} 查询</span></> : <span className="muted">—</span>}</dd></>
          )}
          <dt>本月花费</dt><dd>{local.spending.monthSpentFen === null ? <span className="muted">读不到</span> : <>约 <span className="num">{yuan(local.spending.monthSpentFen)}</span> 元</>}</dd>
          <dt>每题上限</dt><dd>{limit ? <><span className="num">{yuan(limit)}</span> 元</> : '不限'}</dd>
        </dl>
        <div className="fly-foot">
          <button type="button" className="btn sm" disabled={testing} onClick={() => void testModel(false)}>{testing ? <><Spinner />正在测试</> : <><Icon name="refresh" />测试连接</>}</button>
          <button type="button" className="btn sm" onClick={close(() => openSettings('model'))}>模型设置…</button>
        </div>
      </div>
    );
  }
  if (fly === 'acct' && user) {
    const accounts = local?.accounts ?? [];
    const mine = accounts.find(account => account.current);
    const others = accounts.filter(account => !account.current);
    return (
      <div className="fly" ref={box} role="menu" aria-label="账号" style={{ ...place, minWidth: 260 }}>
        <div className="fly-h"><span className="ava">{initial(user.name)}</span><span>{user.name}{mine && accountLine(mine) ? <span className="sub">{accountLine(mine)}</span> : null}</span></div>
        {local ? (
          <>
            <div className="fly-sep" />
            {others.length ? <div className="fly-cap">切换账号</div> : null}
            {others.map(account => (
              <button key={account.id} type="button" className="fly-item fly-acct" role="menuitem" onClick={close(() => void switchAccount(account.id))}>
                <span className="ava">{initial(account.name)}</span>
                <span className="fly-acct-t"><span>{account.name}</span>{accountLine(account) ? <span className="fly-acct-a">{accountLine(account)}</span> : null}</span>
                {account.password ? null : <span className="end">{account.way === 'sms' || account.way === 'wechat' ? '要重新登录' : '要输密码'}</span>}
              </button>
            ))}
            <button type="button" className="fly-item" role="menuitem" onClick={close(addAccount)}><Icon name="user" />登录其他账号</button>
          </>
        ) : null}
        <div className="fly-sep" />
        <button type="button" className="fly-item" role="menuitem" onClick={close(() => openExternal(links.educoder))}><Icon name="external" />打开头歌网站</button>
        {local ? <button type="button" className="fly-item" role="menuitem" onClick={close(() => openSettings('account'))}><Icon name="lock" />记住密码和自动登录…</button> : null}
        <div className="fly-sep" />
        <button type="button" className="fly-item" role="menuitem" onClick={close(askLogout)}><Icon name="out" />退出登录</button>
      </div>
    );
  }
  return null;
}

export function Toasts() {
  const toasts = useApp(state => state.toasts);
  return (
    <div className="toasts" aria-live="polite">
      {toasts.map(item => (
        <div key={item.id} className={`toast ${item.kind}`} role="status">
          <Icon name={item.kind === 'warn' ? 'bang' : item.kind === 'info' ? 'info' : 'okc'} />
          <span>{item.text}</span>
          {item.action ? <button type="button" className="btn sm" onClick={() => { dismissToast(item.id); item.action?.run(); }}>{item.action.label}</button> : null}
          <button type="button" className="ib sm" aria-label="关闭提示" onClick={() => dismissToast(item.id)}><Icon name="x" /></button>
        </div>
      ))}
    </div>
  );
}

/**
 * Tip shows the title and line of any element with data-tip="title|line"
 * after the pointer rests on it, below it or, without room, above it.
 */
export function Tip() {
  const [shown, setShown] = useState<{ title: string; detail: string; rect: DOMRect } | null>(null);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    let timer = 0, current: Element | null = null;
    const hide = (): void => { window.clearTimeout(timer); current = null; setShown(null); };
    const over = (event: MouseEvent): void => {
      const target = (event.target as Element | null)?.closest?.('[data-tip]') ?? null;
      if (target === current) return;
      hide();
      if (!target) return;
      current = target;
      timer = window.setTimeout(() => {
        if (!target.isConnected) return;
        const [title, detail = ''] = (target.getAttribute('data-tip') ?? '').split('|');
        setShown({ title, detail, rect: target.getBoundingClientRect() });
      }, 380);
    };
    document.addEventListener('mouseover', over);
    document.addEventListener('pointerdown', hide, true);
    document.addEventListener('keydown', hide, true);
    window.addEventListener('blur', hide);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('mouseover', over);
      document.removeEventListener('pointerdown', hide, true);
      document.removeEventListener('keydown', hide, true);
      window.removeEventListener('blur', hide);
    };
  }, []);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el || !shown) return;
    const { rect } = shown;
    const width = el.offsetWidth, height = el.offsetHeight;
    const left = Math.min(Math.max(8, rect.left + rect.width / 2 - width / 2), window.innerWidth - width - 8);
    const below = rect.bottom + 8;
    el.style.left = `${left}px`;
    el.style.top = `${below + height > window.innerHeight - 4 ? rect.top - height - 8 : below}px`;
    el.style.visibility = 'visible';
  }, [shown]);
  if (!shown) return null;
  return <div className="tip" ref={box} role="tooltip" style={{ visibility: 'hidden', left: 0, top: 0 }}><b>{shown.title}</b>{shown.detail ? <span>{shown.detail}</span> : null}</div>;
}
