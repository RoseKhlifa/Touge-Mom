import { Fragment, useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { pendingJob, serviceJob } from '../../../web/src/jobs';
import { releasesPage } from '../../../web/src/local';
import type { LocalHistory, ReleaseHistoryEntry } from '../../../web/src/types';
import { api, links } from '../api';
import { applyUpdate, cancelUpdate, checkUpdate, closeLayer, downloadUpdate, openExternal, openUpdate, skipVersion, updateHolds, updateInBackground, updateLater } from '../actions';
import { dateOf, historyDate, megabytes, mergeHistory } from '../format';
import { helpTopics } from '../help';
import { Icon, type IconName } from '../icons';
import { useApp, type Confirm, type Layer } from '../store';
import { SettingsDialog } from './Settings';
import { Spinner } from './bits';

interface ShellProps {
  className?: string;
  title: string;
  icon: IconName;
  warn?: boolean;
  noClose?: boolean;
  style?: CSSProperties;
  foot?: ReactNode;
  children: ReactNode;
}

function DialogShell({ className = '', title, icon, warn = false, noClose = false, style, foot, children }: ShellProps) {
  return (
    <div className={`dlg ${className}`.trim()} role="dialog" aria-modal="true" aria-label={title} style={style}>
      <div className="dlg-h">
        <span className={warn ? 'dlg-ico warn' : 'dlg-ico'}><Icon name={icon} /></span>
        <span className="dlg-t">{title}</span>
        {noClose ? null : <button type="button" className="ib sm" aria-label="关闭" onClick={closeLayer}><Icon name="x" /></button>}
      </div>
      <div className="dlg-b">{children}</div>
      {foot ? <div className="dlg-f">{foot}</div> : null}
    </div>
  );
}

// ------------------------------------------------------------------ release notes

/** Inline Markdown in release notes: bold, code and https links; everything else is text. */
function inline(text: string): ReactNode[] {
  const out: ReactNode[] = [];
  const pattern = /\*\*([^*]+)\*\*|`([^`]+)`|\[([^\]]+)\]\((https:\/\/[^\s)]+)\)/g;
  let last = 0, match: RegExpExecArray | null, key = 0;
  while ((match = pattern.exec(text))) {
    if (match.index > last) out.push(text.slice(last, match.index));
    if (match[1]) out.push(<b key={key++}>{match[1]}</b>);
    else if (match[2]) out.push(<code key={key++}>{match[2]}</code>);
    else { const url = match[4]; out.push(<button key={key++} type="button" className="link" onClick={() => openExternal(url)}>{match[3]}</button>); }
    last = pattern.lastIndex;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

const sectionIcon = (title: string): IconName => /新功能|新增/.test(title) ? 'sparkle' : /改进|优化/.test(title) ? 'wand' : /修复/.test(title) ? 'wrench' : 'info';

/**
 * ReleaseNotes shows the notes a release carries, written in Markdown: an
 * opening paragraph, then sections under headings with bullet lists. It never
 * renders HTML from the notes.
 */
export function ReleaseNotes({ text }: { text: string }) {
  interface Section { title: string; lines: string[]; items: string[] }
  const lead: string[] = [];
  const sections: Section[] = [];
  let paragraph: string[] = [];
  const flush = (): void => {
    if (!paragraph.length) return;
    const joined = paragraph.join('');
    if (sections.length) sections[sections.length - 1].lines.push(joined); else lead.push(joined);
    paragraph = [];
  };
  for (const raw of text.replace(/\r\n/g, '\n').split('\n')) {
    const line = raw.trim();
    const heading = /^#{1,6}\s+(.*)$/.exec(line);
    const item = /^(?:[-*+]|\d+[.)])\s+(.*)$/.exec(line);
    if (!line) { flush(); continue; }
    if (heading) { flush(); sections.push({ title: heading[1], lines: [], items: [] }); continue; }
    if (item) {
      flush();
      if (!sections.length) sections.push({ title: '', lines: [], items: [] });
      sections[sections.length - 1].items.push(item[1]);
      continue;
    }
    paragraph.push(line);
  }
  flush();
  return (
    <>
      {lead.map((line, index) => <p key={index} className="rn-lead">{inline(line)}</p>)}
      {sections.map((section, index) => (
        <div className="rn-sec" key={index}>
          {section.title ? <h4><Icon name={sectionIcon(section.title)} />{inline(section.title)}</h4> : null}
          {section.lines.map((line, at) => <p key={at}>{inline(line)}</p>)}
          {section.items.length ? <ul>{section.items.map((entry, at) => <li key={at}>{inline(entry)}</li>)}</ul> : null}
        </div>
      ))}
    </>
  );
}

/**
 * HistoryList lists versions, newest first, each a row that opens on its
 * notes; the newest starts open. current gets 当前版本, the versions in fresh
 * 新版本.
 */
function HistoryList({ entries, current = '', fresh, label }: { entries: ReleaseHistoryEntry[]; current?: string; fresh?: ReadonlySet<string>; label: string }) {
  const [opened, setOpened] = useState<Record<string, boolean>>({});
  const first = entries[0]?.version ?? '';
  return (
    <ol className="vh-list" aria-label={label}>
      {entries.map(entry => {
        const open = opened[entry.version] ?? entry.version === first;
        return (
          <li key={entry.version} className={open ? 'vh-item open' : 'vh-item'}>
            <button type="button" className="vh-row" aria-expanded={open} onClick={() => setOpened(state => ({ ...state, [entry.version]: !open }))}>
              <Icon name="down" className="vh-chev" />
              <span className="vh-ver num">v{entry.version}</span>
              {entry.version === current ? <span className="tag red">当前版本</span> : fresh?.has(entry.version) ? <span className="tag mark">新版本</span> : null}
              <span className="vh-t">{entry.title}</span>
              {entry.date ? <span className="vh-date">{historyDate(entry.date)}</span> : null}
            </button>
            {open ? <div className="vh-notes">{entry.notes.trim() ? <ReleaseNotes text={entry.notes} /> : <p className="rn-lead">这个版本没有写更新说明。</p>}</div> : null}
          </li>
        );
      })}
    </ol>
  );
}

// ------------------------------------------------------------------ dialogs

/**
 * The update window: what a check found, its download with a progress bar,
 * and the restart into it, the way the student moves through them; an
 * update the program cannot install itself points to the release page.
 */
function UpdateDialog() {
  const { local, restarting, running } = useApp(useShallow(state => ({
    local: state.local, restarting: state.restarting, running: state.jobs.some(job => serviceJob(job) && pendingJob(job)),
  })));
  const update = local?.update;
  if (!update) return null;
  const { state } = update;
  const failedDownload = state === 'error' && update.stage === 'download';
  const found = Boolean(update.version) && (state === 'available' || state === 'manual' || state === 'downloading' || state === 'ready' || failedDownload);
  const busy = restarting || update.restarting;
  const holds = updateHolds(update);
  const page = update.releasePage || releasesPage;
  const percent = update.total > 0 ? Math.min(100, Math.floor(update.written * 100 / update.total)) : 0;
  const current = update.current || local?.version || '';
  const meta = [update.published ? `发布于 ${dateOf(update.published)}` : '', state !== 'manual' && update.total > 0 ? `安装包 ${megabytes(update.total)}` : ''].filter(Boolean).join(' · ');
  // Every version between the running one and the release, when there are several.
  const changes = update.history.length > 1 ? update.history : [];
  const lead = busy ? '新版本已经下载好。'
    : state === 'available' ? '新版本已可用。'
      : state === 'downloading' ? '正在下载新版本。'
        : state === 'ready' ? (update.reason ? `${update.reason.replace(/。$/, '')}。` : '更新已下载完成，重启一下就能用。')
          : state === 'manual' ? `这里没法自动更新：${update.reason}。请到发布页下载安装包。`
            : state === 'error' ? `${(update.reason || '更新出了问题，请稍后再试').replace(/。$/, '')}。`
              : state === 'checking' ? ''
                : state === 'idle' ? '还没检查过更新。' : '已经是最新版本。';
  const cancel = holds ? null : <button type="button" className="btn" onClick={closeLayer}>取消</button>;
  const skip = update.required ? null : <button type="button" className="btn" onClick={skipVersion}>跳过此版本</button>;
  const toPage = (main: boolean): ReactNode => <button type="button" className={main ? 'btn red' : 'btn'} onClick={() => openExternal(page)}><Icon name="external" />前往下载</button>;
  const foot = busy ? null
    : state === 'available' ? <><button type="button" className="btn red" onClick={() => void downloadUpdate()}><Icon name="download" />立即更新</button>{skip}{cancel}</>
      : state === 'downloading' ? <><button type="button" className="btn" onClick={() => void cancelUpdate()}>取消下载</button>{holds ? null : <button type="button" className="btn" onClick={updateInBackground}>后台下载</button>}</>
        : state === 'ready' ? <><button type="button" className="btn red" onClick={() => void applyUpdate()}><Icon name="restart" />立即安装并重启</button>{holds ? null : <button type="button" className="btn" onClick={updateLater}>稍后</button>}</>
          : failedDownload ? <><button type="button" className="btn red" onClick={() => void downloadUpdate()}><Icon name="refresh" />重试</button>{toPage(false)}{cancel}</>
            : state === 'manual' ? <>{toPage(true)}{skip}{cancel}</>
              : state === 'error' ? <><button type="button" className="btn red" onClick={() => void checkUpdate()}><Icon name="refresh" />重试</button><button type="button" className="btn" onClick={closeLayer}>取消</button></>
                : <button type="button" className="btn" onClick={closeLayer}>关闭</button>;
  return (
    <DialogShell className="upd" title={update.required ? '需要更新' : found ? '发现新版本' : '检查更新'} icon="download" warn={update.required} noClose={busy || holds} foot={foot}>
      <div className="upd-id">
        <div className="upd-top">
          <span className="upd-ver num">v{found ? update.version : current}</span>
          {update.required ? <span className="tag red">这个版本太旧了，需要更新后才能继续用</span> : null}
        </div>
        {lead ? <p className="upd-now">{found ? <>当前版本 <span className="num">v{current}</span>，</> : null}{lead}</p> : null}
        {found && meta ? <p className="upd-meta">{meta}</p> : null}
        {state === 'checking' ? <div className="upd-wait"><Spinner />正在检查更新……</div> : null}
        {state === 'downloading' ? (
          <div className="prog" role="progressbar" aria-label="下载进度" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
            <div className="prog-h"><span>正在下载更新…</span><span className="num">{percent}%</span></div>
            <div className="prog-bar"><i style={{ width: `${percent}%` }} /></div>
            <span className="prog-n"><span className="num">{megabytes(update.written)} / {megabytes(update.total)}</span> · 关掉这个窗口也会在后台接着下载</span>
          </div>
        ) : null}
      </div>
      {found ? (
        <>
          <div className="upd-sec-h">
            <span>更新内容{changes.length ? <span className="upd-sec-n">从 v{current} 到 v{update.version}，一共 {changes.length} 个版本</span> : null}</span>
            <button type="button" className="link" onClick={() => openExternal(page)}>发布页<Icon name="external" /></button>
          </div>
          {changes.length ? <HistoryList entries={changes} label="每个新版本改了什么" />
            : <div className="notes-box">{update.notes.trim() ? <ReleaseNotes text={update.notes} /> : <p className="rn-lead">这个版本没有写更新说明，可以到发布页看。</p>}</div>}
        </>
      ) : null}
      {busy
        ? <div className="upd-note ok"><Spinner /><div>正在安装更新，头歌妈妈马上会关掉并重新打开……</div></div>
        : running && state === 'ready' ? <div className="upd-note"><Icon name="info" /><div>有作业正在做。重启只要几秒，没做完的作业会在重启后接着做。</div></div> : null}
    </DialogShell>
  );
}

/** The version history built in, read once a run; it does not change. */
let builtInHistory: LocalHistory | null = null;

/**
 * 版本历史: every version and what it changed, the running one marked, with
 * those a found update brings on top.
 */
function HistoryDialog() {
  const { local } = useApp(useShallow(state => ({ local: state.local })));
  const [history, setHistory] = useState<LocalHistory | null>(builtInHistory);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (builtInHistory) return;
    let live = true;
    api.localHistory().then(read => { builtInHistory = read; if (live) setHistory(read); }, () => { if (live) setFailed(true); });
    return () => { live = false; };
  }, []);
  const update = local?.update;
  const current = history?.current || local?.version || '';
  const found = Boolean(update?.version) && (update?.state === 'available' || update?.state === 'manual' || update?.state === 'downloading' || update?.state === 'ready');
  const newer = found && update ? (update.history.length ? update.history : [{ version: update.version, date: '', title: '', notes: update.notes }]) : [];
  const entries = history ? mergeHistory(current, history.entries, newer) : [];
  const fresh = new Set(newer.map(entry => entry.version));
  return (
    <DialogShell className="vh" title="版本历史" icon="history"
      foot={<>{found ? <button type="button" className="btn red" onClick={openUpdate}><Icon name="download" />查看新版本 v{update?.version}</button> : null}
        <button type="button" className="btn" onClick={closeLayer}>关闭</button></>}>
      <div className="upd-sec-h vh-sum">
        <span>{history ? <><span className="num">{entries.length}</span> 个版本 · 当前 <span className="num">v{current}</span></> : current ? <>当前 <span className="num">v{current}</span></> : null}</span>
        <button type="button" className="link" onClick={() => openExternal(links.releases)}>全部发布<Icon name="external" /></button>
      </div>
      {history ? <HistoryList entries={entries} current={current} fresh={fresh} label="每个版本改了什么" />
        : failed ? <div className="upd-note"><Icon name="info" /><div>没能读到版本历史。每个版本改了什么，也可以在 GitHub 的发布页看。</div></div>
          : <div className="upd-wait"><Spinner />正在读取版本历史……</div>}
    </DialogShell>
  );
}

function HelpDialog() {
  const topic = useApp(state => state.helpTopic);
  const [, title, body] = helpTopics.find(([name]) => name === topic) ?? helpTopics[0];
  return (
    <div className="dlg help" role="dialog" aria-modal="true" aria-label="帮助">
      <div className="dlg-h"><span className="dlg-ico"><Icon name="help" /></span><span className="dlg-t">帮助</span><button type="button" className="ib sm" aria-label="关闭" onClick={closeLayer}><Icon name="x" /></button></div>
      <div className="dlg-b">
        <nav className="help-nav" aria-label="问题">
          {helpTopics.map(([name, label]) => <button key={name} type="button" className={name === topic ? 'is-on' : ''} onClick={() => useApp.setState({ helpTopic: name })}>{label}</button>)}
        </nav>
        <article className="help-art" key={topic}><h4>{title}</h4>{body}</article>
      </div>
      <div className="dlg-f">
        <span className="start">还有问题？到 GitHub 写清楚经过，提给开发者。</span>
        <button type="button" className="btn" onClick={() => openExternal(links.issues)}>打开 GitHub Issues<Icon name="external" /></button>
        <button type="button" className="btn" onClick={closeLayer}>关闭</button>
      </div>
    </div>
  );
}

function ConfirmDialog({ question }: { question: Confirm }) {
  const run = (): void => { closeLayer(); question.run(); };
  const alt = question.alt;
  return (
    <DialogShell className="narrow" title={question.title} icon={question.icon} warn={question.warn}
      foot={<><button type="button" className="btn red" onClick={run}>{question.confirm}</button>
        {alt ? <button type="button" className="btn" onClick={() => { closeLayer(); alt.run(); }}>{alt.label}</button>
          : <button type="button" className="btn" onClick={closeLayer}>{question.cancel ?? '取消'}</button>}</>}>
      <p className="lead">{question.lead}</p>
      {question.facts?.length ? <ul className="facts">{question.facts.map(fact => <li key={fact}><Icon name="tick" /><span>{fact}</span></li>)}</ul> : null}
    </DialogShell>
  );
}

function LayerBody({ layer }: { layer: Layer }) {
  if (layer.kind === 'settings') return <SettingsDialog />;
  if (layer.kind === 'update') return <UpdateDialog />;
  if (layer.kind === 'help') return <HelpDialog />;
  if (layer.kind === 'history') return <HistoryDialog />;
  return <ConfirmDialog question={layer} />;
}

/** The open windows, newest on top; a click beside the top one closes it. */
export function Layers() {
  const layers = useApp(state => state.layers);
  const host = useRef<HTMLDivElement>(null);
  const count = layers.length;
  // A newly opened window takes the focus on a button that changes nothing:
  // its close button, else the last button at its foot (取消, 稍后).
  useEffect(() => {
    if (!count) return;
    const windows = host.current?.querySelectorAll<HTMLElement>('.dlg');
    const top = windows?.[windows.length - 1];
    const target = top?.querySelector<HTMLElement>('.dlg-h .ib, .set-top .ib') ?? top?.querySelector<HTMLElement>('.dlg-f .btn:last-child') ?? top?.querySelector<HTMLElement>('button');
    target?.focus({ preventScroll: true });
  }, [count]);
  if (!count) return null;
  return (
    <div className="layer" ref={host}>
      {layers.map((layer, index) => (
        <Fragment key={`${layer.kind}:${index}`}>
          <div className="dwrap">
            <div className="scrim" onClick={index === count - 1 ? closeLayer : undefined} />
            <LayerBody layer={layer} />
          </div>
        </Fragment>
      ))}
    </div>
  );
}
