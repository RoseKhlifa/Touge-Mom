import { useEffect } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { closeLayer, loadCourses, openHelp, openSettings, setTab } from '../actions';
import { inClient } from '../env';
import { Sprite } from '../icons';
import { skinOf, useApp } from '../store';
import { CourseRail, CourseView, Overview } from './Courses';
import { Layers } from './Dialogs';
import { Flyout, Tip, Toasts } from './Overlay';
import { ProgressRail, TaskView } from './Progress';
import { SignIn } from './SignIn';
import { StatusBar } from './StatusBar';
import { TitleBar } from './TitleBar';

/** The keys the window answers: F1 help, Ctrl+, settings, Ctrl+1/2 pages, F5 sync, Esc closes. */
function useKeys(): void {
  useEffect(() => {
    const down = (event: KeyboardEvent): void => {
      const state = useApp.getState();
      const signed = state.phase === 'signedIn' && state.firstRun === 0;
      const mod = event.ctrlKey || event.metaKey;
      if (event.key === 'Escape') {
        if (state.fly) { useApp.setState({ fly: null }); event.preventDefault(); return; }
        if (state.layers.length) { closeLayer(); event.preventDefault(); }
        return;
      }
      if (event.key === 'F1') { event.preventDefault(); openHelp(); return; }
      // The window is the program: F5 and Ctrl+R sync the courses instead of reloading the page.
      if (event.key === 'F5' || (mod && event.key.toLowerCase() === 'r' && inClient)) {
        event.preventDefault();
        if (signed && !state.layers.length) void loadCourses(true);
        return;
      }
      if (mod && event.key === ',') { event.preventDefault(); openSettings(); return; }
      if (mod && (event.key === '1' || event.key === '2') && signed && !state.layers.length) {
        event.preventDefault();
        setTab(event.key === '1' ? 'courses' : 'progress');
      }
    };
    document.addEventListener('keydown', down);
    return () => document.removeEventListener('keydown', down);
  }, []);
}

function Main() {
  const { tab, selected, courses } = useApp(useShallow(state => ({ tab: state.tab, selected: state.selected, courses: state.courses })));
  if (tab === 'progress') return <><ProgressRail /><TaskView /></>;
  const course = selected === 'all' ? undefined : courses.find(item => item.identifier === selected);
  return <><CourseRail />{course ? <CourseView course={course} /> : <Overview />}</>;
}

export function App() {
  const { signed, skin } = useApp(useShallow(state => ({ signed: state.phase === 'signedIn' && state.firstRun === 0, skin: skinOf(state) })));
  useEffect(() => { document.documentElement.dataset.skin = skin; }, [skin]);
  useKeys();
  return (
    <>
      <Sprite />
      <div className="win">
        <TitleBar />
        {signed ? <div className="wb"><Main /></div> : <div className="wb full"><SignIn /></div>}
        <StatusBar />
      </div>
      <Layers />
      <Flyout />
      <Toasts />
      <Tip />
    </>
  );
}
