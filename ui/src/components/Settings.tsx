import { useCallback, useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { limitValue, liText, modelTestText, parseYuan, questionName, spendingText, updateText, yuan } from '../../../web/src/local';
import { links } from '../api';
import {
  addAccount, askLogout, changeAccount, checkUpdate, closeLayer, confirm, forgetAccount, listModels, loadSpending, openExternal, openHelp, openHistory, openUpdate, saveLocal, setSkin, switchAccount,
  testModel, toast,
} from '../actions';
import { shell } from '../env';
import { accountLine, beijing, clockOf, cloudState, deepSeekAddress, providerName, stampOf, timeSpan, tokens } from '../format';
import { Icon, type IconName } from '../icons';
import type { LocalAccount, LocalSettingsUpdate, QuestionSpending } from '../../../web/src/types';
import { useApp, type SettingsPage } from '../store';
import { Card, Mark, Seg, Spinner, Switch, tip } from './bits';
import { SourceList } from './Source';
import logo from '../../../web/assets/brand-logo.png';

const pages: [SettingsPage, string, IconName, boolean][] = [
  ['model', '模型', 'key', true],
  ['spend', '花费', 'wallet', true],
  ['cloud', '云端题库', 'cloud', true],
  ['account', '账号', 'user', true],
  ['run', '通知与运行', 'bell', true],
  ['look', '外观', 'sun', false],
  ['about', '关于与更新', 'info', false],
];

const Sub = ({ children }: { children: ReactNode }) => <div className="sub">{children}</div>;

function ModelPage() {
  const { local, saving, testing, test, testAt } = useApp(useShallow(state => ({ local: state.local!, saving: state.saving, testing: state.testing, test: state.modelTest, testAt: state.modelTestAt })));
  const [editing, setEditing] = useState(false);
  const [key, setKey] = useState('');
  const [serviceOpen, setServiceOpen] = useState(false);
  const m = local.model;
  // The key card is about the key: one saved for a service still waiting for
  // its model is saved all the same, and can be replaced or tested.
  const configured = m.configured || m.needsModel && m.keyHint !== '';
  const memory = local.secretStore === 'memory';
  const saveKey = async (): Promise<void> => {
    if (!key.trim()) { toast('先粘贴 key。', 'warn'); return; }
    if (await saveLocal({ api_key: key.trim() }, 'key 已经保存。')) {
      setKey(''); setEditing(false);
      void testModel(false);
    }
  };
  const clearKey = (): void => confirm({
    icon: 'key', title: '清除模型 key？', warn: true, confirm: '清除',
    lead: '清除以后，云端题库里没有答案的关会先放着，等你再填一个 key。',
    run: () => void saveLocal({ clear_api_key: true }, 'key 已经清除了。'),
  });
  const lastTest = testing ? '正在测试…' : test ? `${modelTestText(test)}（${clockOf(new Date(testAt).toISOString())} 测的）` : configured ? '还没测试过' : '先填好 key';
  const testTone = test ? (test.ok && !test.missing ? 'ok' : 'warn') : undefined;
  const deepseek = deepSeekAddress(m.baseUrl);
  return (
    <>
      <div className="srcbox">
        <div className="srcbox-h"><span>答案从哪来</span><button type="button" className="link" onClick={() => openHelp('source')}>详细说明</button></div>
        <SourceList />
      </div>
      <Sub>API key</Sub>
      <div className="cards">
        <Card icon="key" title="模型 API key" tone={configured ? 'ok' : 'warn'}
          desc={configured ? <>已填写 <span className="num">{m.keyHint}</span>{memory ? ' · 这台电脑记不住 key，关掉程序以后要重新填' : ''}</> : '还没填写。云端题库里没有答案的关要用它请 AI 做'}>
          {configured ? <><button type="button" className="btn sm" onClick={() => setEditing(value => !value)}>{editing ? '取消' : '更换'}</button><button type="button" className="btn sm ghost" disabled={saving} onClick={clearKey}>清除</button></> : null}
        </Card>
        {!configured || editing ? (
          <Card icon="copy" title="粘贴 key" wide desc={deepseek ? '在 platform.deepseek.com 的 API keys 页面创建，sk- 开头的一串字符' : `${providerName(m.baseUrl)} 给你的 API key`}>
            <div className="keyline">
              <input className="inp num" type="password" value={key} onChange={event => setKey(event.target.value)} onKeyDown={event => { if (event.key === 'Enter') void saveKey(); }}
                placeholder="sk-..." autoComplete="off" spellCheck={false} aria-label="模型 API key" />
              <button type="button" className="btn sm red" disabled={saving} onClick={() => void saveKey()}>保存</button>
            </div>
          </Card>
        ) : null}
        <Card icon="okc" title="测试连接" desc={lastTest} tone={testTone}>
          <button type="button" className="btn sm" disabled={!configured || testing} onClick={() => void testModel(false)}>{testing ? <><Spinner />正在测试</> : <><Icon name="refresh" />测试连接</>}</button>
        </Card>
      </div>
      <Sub>模型服务</Sub>
      <div className="cards">
        {serviceOpen ? <ServiceEditor onDone={() => setServiceOpen(false)} /> : (
          <Card icon="monitor" title={providerName(m.baseUrl)} tone={m.needsModel ? 'warn' : undefined}
            desc={<><span className="num path">{m.baseUrl || 'api.deepseek.com'}</span><br />模型：{m.model ? <span className="num">{m.model}</span> : m.needsModel ? '还没选，选好以前用不了这个服务' : '自动，按题目难度选'}
              {m.priced ? <> · 每百万 token 输入 <span className="num">{yuan(m.inputFen)}</span> 元、输出 <span className="num">{yuan(m.outputFen)}</span> 元</> : null}</>}>
            <button type="button" className="btn sm" onClick={() => setServiceOpen(true)}>更改…</button>
          </Card>
        )}
        <Card icon="help" title="怎么申请 DeepSeek key" desc="注册、充值、创建 key 的步骤">
          <button type="button" className="btn sm" onClick={() => openHelp('key')}>看步骤</button>
          <button type="button" className="btn sm ghost" onClick={() => openExternal(links.deepseek)}>DeepSeek 平台<Icon name="external" /></button>
        </Card>
      </div>
      <p className="legal">DeepSeek 以外的服务也能用，只要兼容 OpenAI 的接口：填它的地址和 key，获取模型以后选一个，再照它的价目表填价格。</p>
    </>
  );
}

/**
 * ServiceEditor changes the model service: its address, the key for it, the
 * model, picked from the ones it lists or typed, and, for a model other than
 * DeepSeek's, what it costs. All of it is saved together.
 */
function ServiceEditor({ onDone }: { onDone: () => void }) {
  const { m, saving } = useApp(useShallow(state => ({ m: state.local!.model, saving: state.saving })));
  const [base, setBase] = useState(m.baseUrl);
  const [key, setKey] = useState('');
  const [model, setModel] = useState(m.model);
  const [input, setInput] = useState(m.priced ? yuan(m.inputFen) : '');
  const [output, setOutput] = useState(m.priced ? yuan(m.outputFen) : '');
  const [listed, setListed] = useState<string[] | null>(null);
  const [listing, setListing] = useState(false);
  const [listError, setListError] = useState('');
  const deepseek = deepSeekAddress(base);
  const name = model.trim();
  const priced = name !== '' && !m.knownModels.includes(name);
  // On DeepSeek's address its own models are offered before any list is read.
  const offered = listed ?? (deepseek ? m.knownModels : []);
  const changeBase = (value: string): void => { setBase(value); setListed(null); setListError(''); };
  const fetchModels = async (): Promise<void> => {
    if (listing) return;
    setListing(true); setListError('');
    const result = await listModels(base.trim(), key.trim());
    setListing(false);
    if (typeof result === 'string') { setListed(null); setListError(result); return; }
    setBase(result.baseUrl);
    setListed(result.models);
    if (!result.models.length) setListError('这个服务没有列出模型，可以直接填模型名');
  };
  const save = async (): Promise<void> => {
    if (!deepseek && !name) { toast('用 DeepSeek 以外的服务要选一个模型：点“获取模型”从列表里选，或者照它的文档填。', 'warn', 5000); return; }
    const update: LocalSettingsUpdate = { model_base_url: base.trim(), model: name };
    if (priced) {
      const inputFen = parseYuan(input), outputFen = parseYuan(output);
      if (inputFen === null || outputFen === null) { toast('价格填每百万 token 0 到 10000 元，最多两位小数；空着按默认算。', 'warn', 5000); return; }
      update.model_input_fen = inputFen;
      update.model_output_fen = outputFen;
    }
    if (key.trim()) update.api_key = key.trim();
    if (!(await saveLocal(update, '模型服务已经保存。'))) return;
    onDone();
    if (useApp.getState().local?.model.configured) void testModel(false);
  };
  const restore = (): void => { changeBase(''); setModel(''); };
  const note = listing ? '正在获取…' : listError ? listError
    : listed ? `这个服务有 ${listed.length} 个模型，点右边的箭头选一个，也可以直接填`
      : deepseek ? '空着就是自动：简单的关用 deepseek-flash，难的换 deepseek-v4-pro（推荐）'
        : '必须选一个：点“获取模型”看这个服务有哪些模型，也可以直接填模型名';
  return (
    <div className="svc" role="group" aria-label="更改模型服务">
      <div className="svc-f">
        <label htmlFor="svc-base">接口地址</label>
        <input className="inp num" id="svc-base" type="url" value={base} onChange={event => changeBase(event.target.value)}
          placeholder="https://api.deepseek.com" spellCheck={false} autoComplete="off" />
        <span className="svc-h">用 DeepSeek 官方就空着；其他服务填它给的地址，一般以 /v1 结尾</span>
      </div>
      <div className="svc-f">
        <label htmlFor="svc-key">API key</label>
        <input className="inp num" id="svc-key" type="password" value={key} onChange={event => setKey(event.target.value)}
          placeholder={m.configured ? `不换就空着（现在是 ${m.keyHint}）` : 'sk-...'} spellCheck={false} autoComplete="off" />
        {m.configured && !key.trim() && base.trim() !== m.baseUrl ? <span className="svc-h warn">换了服务，一般也要换成这个服务的 key</span> : null}
      </div>
      <div className="svc-f">
        <label htmlFor="svc-model">模型</label>
        <div className="keyline">
          <ModelField value={model} models={offered} auto={deepseek} onChange={setModel} />
          <button type="button" className="btn sm" disabled={listing} onClick={() => void fetchModels()}>{listing ? <><Spinner />正在获取</> : <><Icon name="refresh" />获取模型</>}</button>
        </div>
        <span className={listError ? 'svc-h warn' : 'svc-h'} role="status">{note}</span>
      </div>
      {priced ? (
        <div className="svc-f">
          <label htmlFor="svc-input">价格</label>
          <div className="svc-price">
            <span>每百万 token：输入</span>
            <input className="inp short num" id="svc-input" inputMode="decimal" value={input} onChange={event => setInput(event.target.value)} placeholder="10" aria-label="输入每百万 token 多少元" />
            <span>元，输出</span>
            <input className="inp short num" inputMode="decimal" value={output} onChange={event => setOutput(event.target.value)} placeholder="30" aria-label="输出每百万 token 多少元" />
            <span>元</span>
          </div>
          <span className="svc-h">照这个服务的价目表填，用来估算花费、管住每题和每月的上限；空着按输入 10 元、输出 30 元算</span>
        </div>
      ) : null}
      <div className="svc-a">
        {base.trim() || name ? <button type="button" className="btn sm ghost" onClick={restore}>换回 DeepSeek 官方</button> : null}
        <span className="grow" />
        <button type="button" className="btn sm ghost" onClick={onDone}>取消</button>
        <button type="button" className="btn sm red" disabled={saving || listing} onClick={() => void save()}>保存</button>
      </div>
    </div>
  );
}

/**
 * ModelField is the model box: typed, or picked from the models the service
 * lists, narrowed to the ones matching what is typed. On DeepSeek's address
 * the first choice is to leave the model to the client.
 */
function ModelField({ value, models, auto, onChange }: { value: string; models: string[]; auto: boolean; onChange: (value: string) => void }) {
  const [open, setOpen] = useState(false);
  const [hi, setHi] = useState(-1);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return undefined;
    const away = (event: PointerEvent): void => { if (!box.current?.contains(event.target as Node)) setOpen(false); };
    document.addEventListener('pointerdown', away, true);
    return () => document.removeEventListener('pointerdown', away, true);
  }, [open]);
  const typed = value.trim().toLowerCase();
  // A model picked from the list shows the whole list again.
  const matching = !typed || models.includes(value) ? models : models.filter(name => name.toLowerCase().includes(typed));
  const options: string[] = auto ? ['', ...matching.filter(Boolean)] : matching;
  const shown = open && options.length > 0;
  const choose = (name: string): void => { setOpen(false); onChange(name); };
  const toggle = (): void => { setHi(options.indexOf(value)); setOpen(state => !state); };
  const keys = (event: KeyboardEvent<HTMLInputElement>): void => {
    if (!options.length) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (!shown) { toggle(); return; }
      setHi(index => (index + (event.key === 'ArrowDown' ? 1 : options.length - 1)) % options.length);
    } else if (event.key === 'Enter' && shown && hi >= 0 && hi < options.length) {
      event.preventDefault();
      choose(options[hi]);
    } else if (event.key === 'Escape' && shown) {
      event.preventDefault();
      event.stopPropagation();
      setOpen(false);
    }
  };
  return (
    <div className="combo" ref={box}>
      <input className="inp num" id="svc-model" role="combobox" aria-expanded={shown} aria-controls="svc-models" aria-autocomplete="list"
        aria-activedescendant={shown && hi >= 0 ? `svc-model-${hi}` : undefined} value={value}
        onChange={event => { onChange(event.target.value); setHi(-1); setOpen(true); }} onKeyDown={keys}
        placeholder={auto ? '自动' : '模型名，比如 qwen3-coder-plus'} spellCheck={false} autoComplete="off" maxLength={200} />
      {options.length ? (
        <button type="button" className="ib sm" tabIndex={-1} aria-label="选择模型" aria-expanded={shown} onClick={toggle}><Icon name="down" /></button>
      ) : null}
      {shown ? (
        <ul className="combo-list" id="svc-models" role="listbox" aria-label="模型">
          {options.map((name, index) => (
            <li key={name || '-'} id={`svc-model-${index}`} role="option" aria-selected={name === value.trim()}
              className={index === hi ? 'combo-opt model hi' : 'combo-opt model'} onMouseEnter={() => setHi(index)} onClick={() => choose(name)}>
              {name ? <span className="num">{name}</span> : <>自动 <span className="muted">· 按题目难度选（推荐）</span></>}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

function SpendPage() {
  const spending = useApp(state => state.local!.spending);
  const [question, setQuestion] = useState(limitValue(spending.questionLimitFen));
  const [month, setMonth] = useState(limitValue(spending.monthLimitFen));
  // Each field follows its own saved value, so saving one never undoes what
  // is being typed into the other.
  useEffect(() => setQuestion(limitValue(spending.questionLimitFen)), [spending.questionLimitFen]);
  useEffect(() => setMonth(limitValue(spending.monthLimitFen)), [spending.monthLimitFen]);
  const save = (field: 'question' | 'month'): void => {
    const fen = parseYuan(field === 'question' ? question : month);
    if (fen === null) { toast('上限填 0 到 10000 元，最多两位小数；空着表示不限。', 'warn', 5000); return; }
    if (fen === (field === 'question' ? spending.questionLimitFen : spending.monthLimitFen)) return;
    const amount = fen ? `最多 ${yuan(fen)} 元` : '不限';
    void saveLocal(field === 'question' ? { question_spend_limit_fen: fen } : { month_spend_limit_fen: fen }, field === 'question' ? `已保存：每道题${amount}。` : `已保存：每月${amount}。`);
  };
  const line = spendingText(spending);
  const limitInput = (field: 'question' | 'month', value: string, change: (value: string) => void, label: string) => (
    <><input className="inp short num" inputMode="decimal" value={value} placeholder="不限" aria-label={label}
      onChange={event => change(event.target.value)} onBlur={() => save(field)} onKeyDown={event => { if (event.key === 'Enter') save(field); }} /><span>元</span></>
  );
  return (
    <>
      <div className="big">
        <div>
          <div className="cap">本月模型花费（估算）</div>
          <div className="fig">{spending.monthSpentFen === null ? <span className="num">—</span> : <span className="hl num">{yuan(spending.monthSpentFen)}</span>}<small>元</small></div>
          <div className={line.warn ? 'cap warn' : 'cap'}>{beijing().month} 月 · {spending.monthLimitFen ? <>每月上限 <span className="num">{yuan(spending.monthLimitFen)}</span> 元</> : '每月不设上限'}</div>
        </div>
      </div>
      {line.warn ? <div className="warnline"><Icon name="bang" /><span>{line.text}</span></div> : null}
      <Sub>上限</Sub>
      <div className="cards">
        <Card icon="wallet" title="每道题最多花" desc="一道题花到这么多还没做出来，就先放下，接着做别的题；空着表示不限">{limitInput('question', question, setQuestion, '每道题最多花多少元')}</Card>
        <Card icon="clock" title="每月最多花" desc="到了上限，要请 AI 做的关都会停下，云端题库里有答案的照常做；空着表示不限">{limitInput('month', month, setMonth, '每月最多花多少元')}</Card>
      </div>
      <SpendingLog />
      <p className="legal">只算请 AI 做题的钱，从你自己的 key 里扣；云端题库里有答案的关不花钱。金额按用量估算，实际以模型平台的账单为准。</p>
    </>
  );
}

/**
 * SpendingLog is the spending log: what calling the model cost, a line for
 * each question, the questions last worked on first; a line opens to the
 * calls, each with its time, model, tokens and cost.
 */
function SpendingLog() {
  const { spent, limit } = useApp(useShallow(state => ({ spent: state.local!.spending.monthSpentFen, limit: state.local!.spending.questionLimitFen })));
  const [rows, setRows] = useState<QuestionSpending[] | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState<string | null>(null);
  const reads = useRef(0);
  const load = useCallback(async (): Promise<void> => {
    const read = ++reads.current;
    setBusy(true);
    const result = await loadSpending();
    if (read !== reads.current) return;
    setBusy(false);
    if (typeof result === 'string') setError(result);
    else { setRows(result); setError(''); }
  }, []);
  // Read again when the month's spending moves, or the limit that marks the
  // questions put aside changes.
  useEffect(() => { void load(); }, [load, spent, limit]);
  const total = rows?.reduce((sum, q) => sum + q.costLi, 0) ?? 0;
  return (
    <>
      <Sub>
        <span>花费记录{rows?.length ? <span className="sub-m">最近 <span className="num">{rows.length}</span> 道题，共 <span className="num">{liText(total)}</span> 元</span> : null}</span>
        <button type="button" className="link" disabled={busy} onClick={() => void load()}>{busy ? '正在读…' : '刷新'}</button>
      </Sub>
      {error ? <div className="warnline" role="status"><Icon name="bang" /><span>{error}</span></div> : null}
      {rows === null ? (error ? null : <div className="spl-empty"><Spinner />正在读花费记录…</div>)
        : !rows.length ? <div className="spl-empty">还没有花过钱。云端题库里有答案的关不花钱；请 AI 做的题，每道花了多少会记在这里。</div>
          : (
            <div className="sheet spl">
              {rows.map(q => {
                const id = q.question || '-';
                return <SpendingRow key={id} q={q} open={open === id} onToggle={() => setOpen(current => current === id ? null : id)} />;
              })}
            </div>
          )}
    </>
  );
}

function SpendingRow({ q, open, onToggle }: { q: QuestionSpending; open: boolean; onToggle: () => void }) {
  const name = questionName(q);
  const when = timeSpan(q.calls[0]?.at, q.calls[q.calls.length - 1]?.at);
  const guessed = q.calls.some(call => !call.known);
  return (
    <div className={open ? 'spl-q open' : 'spl-q'}>
      <button type="button" className="spl-row" aria-expanded={open} onClick={onToggle}>
        {q.passed ? <Mark state="ok" /> : q.capped ? <Mark state="warn" /> : <span className="row-mk" />}
        <span className="row-main">
          <span className="row-t">{name.title}</span>
          <span className="row-m">
            {[name.where, `请 AI 做了 ${q.calls.length} 次`, when].filter(Boolean).join(' · ')}
            {q.passed ? <> · 做出来了</> : q.capped ? <span className="why"> · 到了每题上限，先放下了</span> : null}
          </span>
        </span>
        <span className="spl-cost">{guessed ? <span className="muted">最多 </span> : null}<span className="num">{liText(q.costLi)}</span> 元</span>
        <Icon name="down" className="spl-chev" />
      </button>
      {open ? (
        <ol className="spl-calls" aria-label={`${name.title}的每一次调用`}>
          {q.calls.map((call, index) => (
            <li key={index}>
              <span className="num spl-at">{stampOf(call.at)}</span>
              <span className="spl-what">
                <span className="num">{call.model}</span> · 输入 <span className="num">{tokens(call.inputTokens)}</span>
                {call.cachedInputTokens ? <>（缓存 <span className="num">{tokens(call.cachedInputTokens)}</span>）· </> : ' · '}
                输出 <span className="num">{tokens(call.outputTokens)}</span> token
                {call.latencyMs ? <> · 用了 <span className="num">{(call.latencyMs / 1000).toFixed(1)}</span> 秒</> : null}
              </span>
              <span className="spl-c">{call.known ? null : <span className="muted" {...tip('最多花这么多', '模型服务没有报这次的用量，按最多可能的花费记')}>最多 </span>}<span className="num">{(call.costLi / 1000).toFixed(3)}</span> 元</span>
            </li>
          ))}
        </ol>
      ) : null}
    </div>
  );
}

function CloudPage() {
  const { local, saving } = useApp(useShallow(state => ({ local: state.local!, saving: state.saving })));
  const c = local.cloud;
  const cloud = cloudState(c);
  return (
    <>
      <div className="cards">
        <Card icon="cloud" title={cloud.title} tone={cloud.warn ? 'warn' : 'ok'} desc={cloud.detail} />
        <Card icon="shield" title="匿名分享正式评测的结果" desc="只分享题目、答案和评测结果，不带账号、姓名和班级；代码里写了你的名字时不分享">
          <Switch checked={local.uploadAnswers} label="匿名分享正式评测的结果" disabled={saving || !c.enabled}
            onChange={value => void saveLocal({ upload_answers: value }, value ? '已打开匿名分享。' : '已关闭分享，仍然可以查云端题库。')} />
        </Card>
        {c.enabled ? (
          <Card icon="history" title="已经分享" desc={<>这次打开以来 <span className="num">{c.sent}</span> 份{c.pending ? <>，还有 <span className="num">{c.pending}</span> 份等着送出</> : c.sent ? '，都已经送到' : ''}</>} />
        ) : null}
      </div>
      <p className="legal">分享的结果帮后来做同一关的同学少花钱。关掉分享以后，照样能查云端题库。<button type="button" className="link" onClick={() => openHelp('source')}>答案从哪来</button></p>
    </>
  );
}

function AccountPage() {
  const { local, saving, user } = useApp(useShallow(state => ({ local: state.local!, saving: state.saving, user: state.user })));
  const memory = local.secretStore === 'memory';
  const mine = local.accounts.find(account => account.current);
  const others = local.accounts.filter(account => !account.current);
  const line = (account: LocalAccount): string => [accountLine(account), account.password ? '记住了密码' : ''].filter(Boolean).join(' · ');
  return (
    <>
      {memory ? <div className="warnline" role="status"><Icon name="bang" /><span>这台电脑记不住账号和密码，每次打开都要重新登录。</span></div> : null}
      <Sub>当前账号</Sub>
      <div className="cards">
        <Card icon="user" title={user ? user.name : '还没登录'} desc={mine ? accountLine(mine) || undefined : undefined}>
          <button type="button" className="btn sm" onClick={() => openExternal(links.educoder)}>打开头歌<Icon name="external" /></button>
          {user ? <button type="button" className="btn sm" onClick={askLogout}>退出登录</button> : null}
        </Card>
        {mine ? (
          <>
            <Card icon="restart" title="自动登录" desc="打开头歌妈妈时，自动登录这个账号">
              <Switch checked={mine.auto} label="自动登录" disabled={saving}
                onChange={value => void changeAccount(mine, { auto: value }, value ? '打开头歌妈妈时会自动登录这个账号。' : '不再自动登录这个账号。')} />
            </Card>
            <Card icon="lock" title="记住密码"
              desc={mine.password ? '已经记住。在登录页选这个账号，密码会自己填上；切换到这个账号也不用输密码' : '没有记住。用密码登录时勾上“记住密码”，以后就不用输了'}>
              {mine.password ? <button type="button" className="btn sm" disabled={saving} onClick={() => void changeAccount(mine, { forget_password: true }, '已经忘掉这个账号的密码。')}>忘掉密码</button> : null}
            </Card>
          </>
        ) : null}
      </div>
      {others.length ? (
        <>
          <Sub>这台电脑上登录过的其他账号</Sub>
          <div className="cards">
            {others.map(account => (
              <Card key={account.id} icon="user" title={account.name} desc={line(account) || undefined}>
                <button type="button" className="btn sm" onClick={() => void switchAccount(account.id)}>切换</button>
                <button type="button" className="btn sm ghost" onClick={() => void forgetAccount(account)}>删除</button>
              </Card>
            ))}
          </div>
        </>
      ) : null}
      {user && !memory ? <p className="legal">要登录另一个账号，点右上角的名字，选“登录其他账号”。<button type="button" className="link" onClick={addAccount}>现在就去</button></p> : null}
      {!memory ? <p className="legal">在别人也用的电脑上，别勾“记住密码”和“自动登录”；用完退出登录，再把账号从列表里删掉。</p> : null}
    </>
  );
}

function RunPage() {
  const { run, saving } = useApp(useShallow(state => ({ run: state.local!.background!, saving: state.saving })));
  const mac = shell === 'mac';
  return (
    <>
      {run.notify && run.noticesOff ? <div className="warnline" role="status"><Icon name="bang" /><span>Windows 的通知现在是关着的，作业做完的提醒弹不出来。要看到提醒，请在 Windows 设置里打开“通知”。</span></div> : null}
      <div className="cards">
        <Card icon="bell" title="做完了通知我" desc="作业做完或者没做完，都在屏幕角上提醒你；窗口开在面前的时候不打扰">
          <Switch checked={run.notify} label="做完了通知我" disabled={saving}
            onChange={value => void saveLocal({ notify: value }, value ? '作业做完会通知你。' : '不再发通知。')} />
        </Card>
        <Card icon="coffee" title="做作业时不让电脑睡眠" desc="有作业在做，电脑就不会自己睡过去，屏幕照常会关。合上笔记本的盖子还是会睡">
          <Switch checked={run.keepAwake} label="做作业时不让电脑睡眠" disabled={saving}
            onChange={value => void saveLocal({ keep_awake: value }, value ? '做作业时电脑不会自己睡眠。' : '做作业时电脑会照常睡眠，睡着的时候作业会停下。')} />
        </Card>
        <Card icon="tray" title={mac ? '关掉窗口时在后台接着做' : '关掉窗口时收进托盘'}
          desc={mac ? '有作业在做时关掉窗口，头歌妈妈在后台接着做，点程序坞里的图标可以打开。关掉这一项，会先问你要不要退出'
            : '有作业在做时关掉窗口，头歌妈妈收进右下角的托盘接着做。关掉这一项，会先问你要不要退出'}>
          <Switch checked={run.closeToTray} label={mac ? '关掉窗口时在后台接着做' : '关掉窗口时收进托盘'} disabled={saving}
            onChange={value => void saveLocal({ close_to_tray: value }, value ? (mac ? '关掉窗口时会在后台接着做。' : '关掉窗口时会收进托盘接着做。') : '关掉窗口时会先问你要不要退出。')} />
        </Card>
      </div>
      <p className="legal">没有作业在做的时候，关掉窗口就是退出。</p>
    </>
  );
}

function LookPage() {
  const mode = useApp(state => state.skinMode);
  return (
    <div className="cards">
      <Card icon="sun" title="主题" desc="深色是“夜间作业本”">
        <Seg label="主题" value={mode} onChange={setSkin} options={[['light', '浅色'], ['dark', '深色'], ['auto', '跟随系统']]} />
      </Card>
    </div>
  );
}

function AboutPage() {
  const { local, saving, later } = useApp(useShallow(state => ({ local: state.local, saving: state.saving, later: state.updateLater })));
  const update = local?.update ?? null;
  const version = local?.version || document.querySelector<HTMLMetaElement>('meta[name="app-version"]')?.content || '';
  const line = update ? updateText(update) : null;
  const working = update?.state === 'checking';
  const fresh = update && (update.state === 'available' || update.state === 'downloading' || update.state === 'ready' || update.state === 'manual');
  const percent = update && update.total > 0 ? Math.min(100, Math.floor(update.written * 100 / update.total)) : 0;
  const copy = (text: string): void => {
    void navigator.clipboard?.writeText(text).then(() => toast('已经复制。'), () => toast('没能复制，请手动选中复制。', 'warn'));
  };
  return (
    <>
      <div className="about">
        <img src={logo} alt="" />
        <div>
          <div className="name">头歌妈妈</div>
          <div className="ver"><span className="num">v{version}</span>{line ? <> · {line.text.replace(/。$/, '')}</> : null}</div>
        </div>
        <div className="acts">
          {fresh ? <button type="button" className="btn sm red" onClick={openUpdate}><Icon name="download" />{update.state === 'downloading' ? `正在下载 ${percent}%` : update.state === 'ready' ? '安装更新' : '查看更新'}</button>
            : update && update.state !== 'off' ? <button type="button" className="btn sm" disabled={working} onClick={() => void checkUpdate()}>{working ? <><Spinner />正在检查</> : <><Icon name="refresh" />检查更新</>}</button>
              : <button type="button" className="btn sm" onClick={() => openExternal(links.releases)}><Icon name="download" />去发布页</button>}
          <button type="button" className="btn sm" onClick={() => (local ? openHistory() : openExternal(links.releases))} {...tip('版本历史', '每个版本改了什么')}><Icon name="history" />版本历史</button>
        </div>
      </div>
      {update && update.state !== 'off' ? (
        <div className="cards" style={{ marginTop: 12 }}>
          <Card icon="download" title="自动检查更新" desc="打开程序时检查一次，之后每小时一次。有新版本会告诉你，点“立即更新”才下载；安装前核对发布签名，对不上的不装">
            <Switch checked={Boolean(local?.autoUpdate)} label="自动检查更新" disabled={saving}
              onChange={value => void saveLocal({ auto_update: value }, value ? '会自动检查更新。' : '不再自动检查，可以在这里手动检查更新。')} />
          </Card>
        </div>
      ) : null}
      {later && fresh && later === update?.version ? <p className="legal">这个版本先放着了，状态栏不再提醒；在这里随时可以装。</p> : null}
      <Sub>数据和反馈</Sub>
      <div className="cards">
        {local ? (
          <Card icon="folder" title="数据目录" desc={<span className="num path">{local.dataDir}</span>}>
            <button type="button" className="btn sm" onClick={() => copy(local.dataDir)}><Icon name="copy" />复制</button>
          </Card>
        ) : null}
        <Card icon="github" title="开源仓库" desc={<span className="num">RoseKhlifa/Touge-Mom</span>}>
          <button type="button" className="btn sm" onClick={() => openExternal(links.repo)}>打开<Icon name="external" /></button>
        </Card>
        <Card icon="chat" title="反馈问题" desc="在 GitHub Issues 写清楚经过，附上版本号">
          <button type="button" className="btn sm" onClick={() => openExternal(links.issues)}>打开<Icon name="external" /></button>
        </Card>
      </div>
      <p className="legal">本程序按 GPL-3.0 开源发布，不提供任何担保。头歌妈妈和头歌平台没有关联，成绩以头歌为准。</p>
    </>
  );
}

export function SettingsDialog() {
  const { page, local } = useApp(useShallow(state => ({ page: state.settingsPage, local: state.local })));
  const shown = pages.filter(([key, , , client]) => key === 'run' ? Boolean(local?.background) : !client || local);
  const current = shown.find(([key]) => key === page) ?? shown[shown.length - 1];
  const body = current[0] === 'model' ? <ModelPage /> : current[0] === 'spend' ? <SpendPage /> : current[0] === 'cloud' ? <CloudPage />
    : current[0] === 'account' ? <AccountPage /> : current[0] === 'run' ? <RunPage /> : current[0] === 'look' ? <LookPage /> : <AboutPage />;
  return (
    <div className="dlg set" role="dialog" aria-modal="true" aria-label="设置">
      <nav className="set-nav" aria-label="设置分类">
        <h2>设置</h2>
        {shown.map(([key, label, icon]) => (
          <button key={key} type="button" className={current[0] === key ? 'is-on' : ''} aria-current={current[0] === key ? 'page' : undefined} onClick={() => useApp.setState({ settingsPage: key })}>
            <Icon name={icon} />{label}
          </button>
        ))}
      </nav>
      <div className="set-main">
        <div className="set-top"><h3>{current[1]}</h3><button type="button" className="ib sm" aria-label="关闭设置" onClick={closeLayer} {...tip('关闭', 'Esc')}><Icon name="x" /></button></div>
        <div className="set-body" key={current[0]}>{body}</div>
      </div>
    </div>
  );
}
