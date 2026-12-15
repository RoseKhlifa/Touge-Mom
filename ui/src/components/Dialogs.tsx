import { Fragment, useEffect, useRef, type CSSProperties, type ReactNode } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { pendingJob, serviceJob } from '../../../web/src/jobs';
import { releasesPage } from '../../../web/src/local';
import { links } from '../api';
import { applyUpdate, closeLayer, openExternal, skipVersion, updateHolds, updateLater } from '../actions';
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

// ------------------------------------------------------------------ dialogs

function UpdateDialog() {
  const { local, restarting, running } = useApp(useShallow(state => ({
    local: state.local, restarting: state.restarting, running: state.jobs.some(job => serviceJob(job) && pendingJob(job)),
  })));
  const update = local?.update;
  if (!update) return null;
  const ready = update.state === 'ready';
  const manual = update.state === 'manual';
  const failed = update.state === 'error';
  const holds = updateHolds(update);
  const page = update.releasePage || releasesPage;
  const percent = update.total > 0 ? Math.min(100, Math.floor(update.written * 100 / update.total)) : 0;
  const now = ready ? '新版本已经下载好，重启一下就能用。'
    : manual ? `这里没法自动更新：${update.reason}。请到发布页下载安装包。`
      : failed ? `${(update.reason || '更新出了问题，稍后会自动再试').replace(/。$/, '')}。也可以到发布页下载安装包。`
        : update.state === 'downloading' ? '正在下载新版本……'
          : update.state === 'checking' ? '正在检查更新……'
            : update.state === 'idle' ? '还没检查过更新。' : '已经是最新版本。';
  const foot = restarting ? null : (
    <>
      {ready ? <button type="button" className="btn red" onClick={() => void applyUpdate()}><Icon name="restart" />重启并更新</button> : null}
      {manual || failed ? <button type="button" className="btn red" onClick={() => openExternal(page)}><Icon name="external" />去发布页下载</button> : null}
      {(ready || manual) && !update.required ? <button type="button" className="btn" onClick={skipVersion}>跳过此版本</button> : null}
      {holds ? null : <button type="button" className="btn" onClick={ready || manual ? updateLater : closeLayer}>{ready || manual ? '稍后' : '关闭'}</button>}
    </>
  );
  return (
    <DialogShell className="upd" title={update.required ? '需要更新' : '有新版本'} icon="download" warn={update.required} noClose={restarting || holds} foot={foot}>
      <div className="upd-id">
        <div className="upd-top">
          <span className="upd-ver num">v{update.version || local?.version}</span>
          {update.required ? <span className="tag red">这个版本太旧了，需要更新后才能继续用</span> : null}
        </div>
        <p className="upd-now">当前版本 <span className="num">v{update.current || local?.version}</span>，{now}</p>
        {update.state === 'downloading' && update.total > 0 ? (
          <div className="prog"><div className="prog-bar"><i style={{ width: `${percent}%` }} /></div><span className="num">{percent}%</span></div>
        ) : null}
      </div>
      <div className="upd-sec-h">
        <span>更新内容</span>
        <button type="button" className="link" onClick={() => openExternal(page)}>发布页<Icon name="external" /></button>
      </div>
      <div className="notes-box">{update.notes.trim() ? <ReleaseNotes text={update.notes} /> : <p className="rn-lead">这个版本没有写更新说明，可以到发布页看。</p>}</div>
      {restarting
        ? <div className="upd-note ok"><Spinner /><div>正在重启到新版本……</div></div>
        : running && ready ? <div className="upd-note"><Icon name="info" /><div>有作业正在做。重启只要几秒，没做完的作业会在重启后接着做。</div></div> : null}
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
        <span className="start">还有问题？到 GitHub 反馈，我们会看。</span>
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
