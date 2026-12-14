import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../../web/fonts/lxgw-wenkai/lxgwwenkai-regular.css';
import '../../web/fonts/lxgw-wenkai/lxgwwenkai-bold.css';
import './fonts/wenkai-mono/lxgwwenkaimono-regular.css';
import './styles/app.css';
import { boot } from './actions';
import { useSampleApi } from './api';
import { App } from './components/App';
import { prepare } from './env';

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
  createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>);
  void boot();
}

void start();
