import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../../web/fonts/lxgw-wenkai/lxgwwenkai-regular.css';
import '../../web/fonts/lxgw-wenkai/lxgwwenkai-bold.css';
import './fonts/wenkai-mono/lxgwwenkaimono-regular.css';
import './styles/app.css';
import { askClose, boot } from './actions';
import { useSampleApi } from './api';
import { App } from './components/App';
import { onCloseQuestion, prepare } from './env';

async function start(): Promise<void> {
  // During development ?mock=<scene> shows sample data instead of the
  // service; a production build has no sample data at all.
  if (import.meta.env.DEV) {
    const scene = new URLSearchParams(location.search).get('mock');
    if (scene !== null) {
      const { sampleApi } = await import('./dev/mock');
      useSampleApi(sampleApi(scene || 'run'));
    }
  }
  prepare();
  onCloseQuestion(askClose);
  createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>);
  void boot();
  // During development ?ask=tray or ?ask=quit shows a question about closing.
  if (import.meta.env.DEV) {
    const kind = new URLSearchParams(location.search).get('ask');
    if (kind === 'tray' || kind === 'quit') window.setTimeout(() => askClose(kind), 600);
  }
}

void start();
