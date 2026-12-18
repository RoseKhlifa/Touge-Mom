import { useEffect, useState, type MouseEvent } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { modelTestText } from '../../../web/src/local';
import { pendingJob, serviceJob } from '../../../web/src/jobs';
import { openHelp, openSettings, setSkin, setTab, toggleFly } from '../actions';
import { inClient, modKey, shell, watchMaximised, windowControl } from '../env';
import { balanceText, initial, providerName } from '../format';
import { Icon } from '../icons';
import { skinOf, useApp } from '../store';
import { tip } from './bits';
import logo from '../../../web/assets/brand-logo.png';

function ModelPill() {
  const { local, test, testing } = useApp(useShallow(state => ({ local: state.local, test: state.modelTest, testing: state.testing })));
  if (!local) return null;
  if (!local.model.configured) {
    return (
      <button type="button" className="pill" data-fly="model" aria-haspopup="dialog" onClick={() => toggleFly('model')} {...tip(local.model.needsModel ? '还没选模型' : '还没设置模型', '云端题库里没有答案的关会先等着')}>
        <span className="mk warn"><Icon name="bang" /></span>{local.model.needsModel ? '还没选模型' : '还没设置模型'}<Icon name="down" />
      </button>
    );
  }
  const name = providerName(local.model.baseUrl);
  const balance = balanceText(test);
  const failed = test && ((!test.ok && test.error !== 'unsupported') || test.missing);
  const mark = testing ? <span className="mk busy" /> : failed ? <span className="mk warn"><Icon name="bang" /></span> : <span className="mk ok"><Icon name="tick" /></span>;
  const detail = testing ? '正在测试连接' : test ? modelTestText(test) : '点开看余额、测试连接';
  return (
    <button type="button" className="pill" data-fly="model" aria-haspopup="dialog" onClick={() => toggleFly('model')} {...tip(`模型 · ${name}${local.model.model ? ` · ${local.model.model}` : ''}`, detail)}>
      {mark}{name}{balance ? <span className="meta">余额 <span className="num">{balance.replace(/ 元$/, '')}</span>{balance.endsWith(' 元') ? ' 元' : ''}</span> : null}<Icon name="down" />
    </button>
  );
}

/** SkinButton turns the window light or dark; 设置 → 外观 also offers to follow the system. */
function SkinButton() {
  const dark = useApp(state => skinOf(state) === 'dark');
  const label = dark ? '换成浅色' : '换成深色';
  return (
    <button type="button" className="ib" aria-label={label} onClick={() => setSkin(dark ? 'light' : 'dark')} {...tip(label, '设置 → 外观里可以选跟随系统')}>
      <Icon name={dark ? 'sun' : 'moon'} />
    </button>
  );
}

function WindowButtons() {
  const [maximised, setMaximised] = useState(false);
  useEffect(() => (inClient ? watchMaximised(setMaximised) : undefined), []);
  return (
    <div className="wc">
      <button type="button" aria-label="最小化" onClick={windowControl.minimise}><svg viewBox="0 0 10 10"><path d="M0 5.5h10" /></svg></button>
      <button type="button" aria-label={maximised ? '还原' : '最大化'} onClick={windowControl.toggleMaximise}>
        <svg viewBox="0 0 10 10">{maximised ? <path d="M2.5 2.5V.5h7v7h-2M.5 2.5h7v7h-7z" /> : <rect x=".5" y=".5" width="9" height="9" rx="1" />}</svg>
      </button>
      <button type="button" className="close" aria-label="关闭" onClick={windowControl.close}><svg viewBox="0 0 10 10"><path d="M.5.5l9 9M9.5.5l-9 9" /></svg></button>
    </div>
  );
}

export function TitleBar() {
  const { signed, tab, running, user } = useApp(useShallow(state => ({
    signed: state.phase === 'signedIn' && state.firstRun === 0,
    tab: state.tab,
    running: state.jobs.filter(job => serviceJob(job) && pendingJob(job)).length,
    user: state.user,
  })));
  // A double click on the empty bar maximises the window; macOS does this itself.
  const onDoubleClick = (event: MouseEvent<HTMLDivElement>): void => {
    if (shell === 'windows' && !(event.target as HTMLElement).closest('button')) windowControl.toggleMaximise();
  };
  const tabButton = (id: 'courses' | 'progress', label: string, icon: 'book' | 'tasks', key: string, badge = 0) => (
    <button type="button" className={tab === id ? 'tb-tab is-on' : 'tb-tab'} role="tab" aria-selected={tab === id} onClick={() => setTab(id)} {...tip(label, `${modKey}+${key}`)}>
      <Icon name={icon} /><span className="lbl">{label}</span>{badge ? <span className="count">{badge}</span> : null}
    </button>
  );
  return (
    <header className="tb">
      <div className="tb-drag" onDoubleClick={onDoubleClick}>
        <img className="tb-logo" src={logo} alt="" />
        <span className="tb-name">头歌妈妈</span>
        {signed ? (
          <div className="tb-tabs" role="tablist" aria-label="页面">
            {tabButton('courses', '课程', 'book', '1')}
            {tabButton('progress', '进度', 'tasks', '2', running)}
          </div>
        ) : null}
      </div>
      <div className="tb-right">
        {signed ? <ModelPill /> : null}
        <SkinButton />
        <button type="button" className="ib" aria-label="帮助" onClick={() => openHelp()} {...tip('帮助', '常见问题和快捷键 · F1')}><Icon name="help" /></button>
        <button type="button" className="ib" aria-label="设置" onClick={() => openSettings()} {...tip('设置', `${modKey}+,`)}><Icon name="gear" /></button>
        {signed && user ? (
          <>
            <span className="tb-sep" />
            <button type="button" className="acct" data-fly="acct" aria-haspopup="menu" onClick={() => toggleFly('acct')}>
              <span className="ava">{initial(user.name)}</span><span className="nm">{user.name}</span><Icon name="down" />
            </button>
          </>
        ) : null}
      </div>
      {shell === 'windows' ? <WindowButtons /> : null}
    </header>
  );
}
