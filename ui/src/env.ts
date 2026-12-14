// The window the interface runs in. The client draws its own title bar: on
// Windows the window has no frame, so the bar carries the minimise, maximise
// and close buttons; on macOS the system keeps the traffic lights at the top
// left and the bar leaves room for them. Wails serves its runtime to the page
// at /wails/runtime.js, always the version the program was built with; it
// moves the window when the bar is dragged and runs the window buttons.

export type Shell = 'windows' | 'mac';

interface WailsWindow {
  Minimise(): Promise<void>;
  ToggleMaximise(): Promise<void>;
  IsMaximised(): Promise<boolean>;
  IsFullscreen(): Promise<boolean>;
  Close(): Promise<void>;
}
interface WailsRuntime {
  Window: WailsWindow;
  Events: {
    On(name: string, callback: (event: { data: unknown }) => void): () => void;
    Emit(name: string, data?: unknown): Promise<boolean>;
  };
}

type Host = { chrome?: { webview?: { postMessage?: unknown } }; webkit?: { messageHandlers?: { external?: { postMessage?: unknown } } } };
const host = window as unknown as Host;

/** Inside the desktop client (WebView2 or WKWebView with Wails' bridge). */
export const inClient = Boolean(host.chrome?.webview?.postMessage || host.webkit?.messageHandlers?.external?.postMessage);

function detect(): Shell {
  if (host.chrome?.webview?.postMessage) return 'windows';
  if (host.webkit?.messageHandlers?.external?.postMessage) return 'mac';
  // A browser during development: ?shell=mac or ?shell=windows picks the bar.
  const asked = import.meta.env.DEV ? new URLSearchParams(location.search).get('shell') : null;
  if (asked === 'mac' || asked === 'windows') return asked;
  return /Mac/.test(navigator.platform || navigator.userAgent) ? 'mac' : 'windows';
}

export const shell: Shell = detect();
/** The key that goes with shortcuts: Command on macOS, Ctrl on Windows. */
export const modKey = shell === 'mac' ? 'Command' : 'Ctrl';

const runtimeURL = '/wails/runtime.js';
let runtime: Promise<WailsRuntime | null> | undefined;

/** The Wails runtime, or null outside the client. */
export function wails(): Promise<WailsRuntime | null> {
  if (!inClient) return Promise.resolve(null);
  runtime ??= (import(/* @vite-ignore */ runtimeURL) as Promise<WailsRuntime>).catch(() => null);
  return runtime;
}

export const windowControl = {
  minimise(): void { void wails().then(r => r?.Window.Minimise()); },
  toggleMaximise(): void { void wails().then(r => r?.Window.ToggleMaximise()); },
  /** Asks the program to close the window; it decides what closing means. */
  close(): void { void wails().then(r => r?.Window.Close()); },
};

/** Calls report with whether the window is maximised now and after each change. */
export function watchMaximised(report: (maximised: boolean) => void): () => void {
  let live = true, timer = 0;
  const ask = (): void => { void wails().then(r => r?.Window.IsMaximised()).then(value => { if (live && typeof value === 'boolean') report(value); }); };
  const later = (): void => { clearTimeout(timer); timer = window.setTimeout(ask, 120); };
  ask();
  window.addEventListener('resize', later);
  return () => { live = false; clearTimeout(timer); window.removeEventListener('resize', later); };
}

/**
 * Closing the window while jobs run: the program asks the page to put a
 * question in its own dialog. tray asks, the first time, whether closing
 * keeps the program at work in the tray (the background on macOS) or quits,
 * which is then what closing does; quit asks whether to quit and stop the
 * jobs. The page says at once that it has the question, or the program asks
 * in the system's dialog instead (desktop/notice.go).
 */
export type CloseKind = 'tray' | 'quit';

export function onCloseQuestion(ask: (kind: CloseKind) => void): void {
  void wails().then(r => {
    r?.Events.On('tougemom:close-question', event => {
      const data = event.data as { id?: unknown; kind?: unknown } | null;
      if (data?.kind !== 'tray' && data?.kind !== 'quit') return;
      void r.Events.Emit('tougemom:close-shown', data.id);
      ask(data.kind);
    });
  });
}

/** Tells the program the student's choice: go on in the tray, or quit. */
export function answerClose(kind: CloseKind, choice: CloseKind): void {
  void wails().then(r => r?.Events.Emit('tougemom:close-answer', { kind, choice }));
}

/**
 * prepare marks the page with its shell and loads the runtime at once, so
 * that the title bar can be dragged from the first moment. On macOS a
 * full-screen window has no traffic lights, so the bar drops their room.
 */
export function prepare(): void {
  const root = document.documentElement;
  root.dataset.shell = shell;
  void wails().then(r => {
    if (!r || shell !== 'mac') return;
    const set = (value: boolean): void => { root.dataset.fullscreen = String(value); };
    void r.Window.IsFullscreen().then(set, () => {});
    r.Events.On('common:WindowFullscreen', () => set(true));
    r.Events.On('common:WindowUnFullscreen', () => set(false));
  });
}
