import { useShallow } from 'zustand/react/shallow';
import { jobTitle, pendingJob, serviceJob, serviceStatus } from '../../../web/src/jobs';
import { yuan } from '../../../web/src/local';
import { links } from '../api';
import { checkUpdate, openExternal, openSettings, openUpdate, selectTask, setTab } from '../actions';
import { cloudState, secondsSince, stopwatch } from '../format';
import { pageVersion, useNow } from '../hooks';
import { Icon } from '../icons';
import { useApp } from '../store';
import { currentJobs } from '../work';
import { tip } from './bits';

function Activity() {
  const { phase, firstRun, user, jobs, courses } = useApp(useShallow(state => ({ phase: state.phase, firstRun: state.firstRun, user: state.user, jobs: state.jobs, courses: state.courses })));
  const running = jobs.find(job => serviceJob(job) && pendingJob(job));
  const now = useNow(Boolean(running));
  if (phase === 'starting') return <span className="sbi"><span className="mk busy" />正在打开…</span>;
  if (phase !== 'signedIn') return <span className="sbi"><span className="mk off"><Icon name="ring" /></span>还没登录</span>;
  if (firstRun === 2) return <span className="sbi"><span className="mk ok"><Icon name="tick" /></span>已登录 · {user?.name}</span>;
  const open = (id: string) => () => { selectTask(id); setTab('progress'); };
  if (running) {
    const progress = running.progress ?? {};
    const focus = progress.current_title?.trim() || jobTitle(running, courses);
    const position = progress.current_position ? ` 第 ${progress.current_position} 关` : '';
    return (
      <button type="button" className="sbi is-run" onClick={open(running.id)} {...tip('正在做', '点开看进度')}>
        <span className="mk busy" /><span className="txt">正在做 · {focus}{position}</span> · <span className="num">{stopwatch(secondsSince(running.started_at || running.created_at, now))}</span>
      </button>
    );
  }
  const followUp = currentJobs(jobs).find(job => job.request.scope !== 'exercise' && serviceStatus(job) === 'support');
  if (followUp) {
    return <button type="button" className="sbi is-warn" onClick={open(followUp.id)} {...tip('有作业需要注意', '点开看原因')}><span className="mk warn"><Icon name="bang" /></span>有作业需要注意</button>;
  }
  return <span className="sbi"><span className="mk ok"><Icon name="tick" /></span>就绪</span>;
}

function Version() {
  const { local, later, skipped } = useApp(useShallow(state => ({ local: state.local, later: state.updateLater, skipped: state.skipped })));
  const version = local?.version || pageVersion();
  const update = local?.update;
  if (update && update.state === 'downloading') {
    const percent = update.total > 0 ? Math.min(100, Math.floor(update.written * 100 / update.total)) : 0;
    return (
      <button type="button" className="sbi" onClick={openUpdate} {...tip(`正在下载 v${update.version}`, '点开看进度')}>
        <span className="num">v{version}</span> · 正在下载新版本 <span className="num">{percent}%</span>
      </button>
    );
  }
  if (update && (update.state === 'available' || update.state === 'ready' || update.state === 'manual') && (update.required || (later !== update.version && skipped !== update.version))) {
    return (
      <button type="button" className="sbi is-accent" onClick={openUpdate} {...tip(`有新版本 v${update.version}`, update.state === 'ready' ? '已经下载好，点开安装' : '点开看更新内容')}>
        <span className="num">v{version}</span> · {update.state === 'ready' ? '新版本已下载好' : '有新版本'}
      </button>
    );
  }
  if (!version) return null;
  return <button type="button" className="sbi" onClick={() => void checkUpdate()} {...tip(update && update.state !== 'off' ? '检查更新' : '发布页', `当前版本 v${version}`)}><span className="num">v{version}</span></button>;
}

export function StatusBar() {
  const { local, signed } = useApp(useShallow(state => ({ local: state.local, signed: state.phase === 'signedIn' && state.firstRun !== 1 })));
  const cloud = local ? cloudState(local.cloud) : null;
  const spent = local?.spending.monthSpentFen;
  return (
    <footer className="sb">
      <div className="sb-l">
        <Activity />
        {signed && local && local.cloud.enabled ? (
          <>
            <span className="sb-div" />
            <button type="button" className={cloud?.warn ? 'sbi is-warn' : 'sbi'} onClick={() => openSettings('cloud')} {...tip(`云端题库${cloud?.word ?? ''}`, cloud?.detail ?? '')}>
              <Icon name="cloud" />云端题库 {cloud?.word}
            </button>
          </>
        ) : null}
        {signed && local && spent !== null && spent !== undefined ? (
          <>
            <span className="sb-div" />
            <button type="button" className="sbi" onClick={() => openSettings('spend')} {...tip('本月模型花费', '按用量估算，以模型平台的账单为准')}>
              <Icon name="wallet" />本月 <span className="num">{yuan(spent)}</span> 元
            </button>
          </>
        ) : null}
      </div>
      <div className="sb-r">
        <Version />
        <span className="sb-div" />
        <button type="button" className="sbi" aria-label="开源仓库" onClick={() => openExternal(links.repo)} {...tip('开源仓库', 'RoseKhlifa/Touge-Mom')}><Icon name="github" /></button>
        <button type="button" className="sbi" aria-label="反馈问题" onClick={() => openExternal(links.issues)} {...tip('反馈问题', '到 GitHub Issues 写清楚经过')}><Icon name="chat" /></button>
      </div>
    </footer>
  );
}
