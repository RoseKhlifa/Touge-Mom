// The hand-drawn icon set of the approved design: one sprite in the page,
// each icon a <use> of it. Strokes take the text colour.

export type IconName =
  | 'book'
  | 'tasks'
  | 'gear'
  | 'help'
  | 'user'
  | 'down'
  | 'right'
  | 'x'
  | 'refresh'
  | 'search'
  | 'tick'
  | 'bang'
  | 'ring'
  | 'download'
  | 'history'
  | 'github'
  | 'chat'
  | 'external'
  | 'folder'
  | 'key'
  | 'wallet'
  | 'cloud'
  | 'bell'
  | 'moon'
  | 'sun'
  | 'out'
  | 'stop'
  | 'play'
  | 'sparkle'
  | 'wand'
  | 'wrench'
  | 'shield'
  | 'info'
  | 'alert'
  | 'archive'
  | 'copy'
  | 'lock'
  | 'eye'
  | 'coffee'
  | 'tray'
  | 'keyboard'
  | 'doc'
  | 'clock'
  | 'okc'
  | 'loader'
  | 'skip'
  | 'restart'
  | 'monitor'
  | 'eye-off'
  | 'phone'
  | 'qr';

export function Icon({ name, className = '' }: { name: IconName; className?: string }) {
  return <svg className={className ? `i ${className}` : 'i'} aria-hidden="true"><use href={`#i-${name}`} /></svg>;
}

export function Sprite() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="0" height="0" style={{ position: 'absolute' }} aria-hidden="true">
      <symbol id="i-book" viewBox="0 0 24 24"><path d="M5.5 5a2 2 0 0 1 2-2H18v15H7.5a2 2 0 0 0-2 2z" /><path d="M5.5 20a2 2 0 0 0 2 1H18v-3" /></symbol>
      <symbol id="i-tasks" viewBox="0 0 24 24"><path d="M10 6.5h10M10 12h10M10 17.5h10" /><path d="m4 6.5 1.3 1.3L7.6 5.4M4 12l1.3 1.3 2.3-2.4M4 17.5l1.3 1.3 2.3-2.4" /></symbol>
      <symbol id="i-gear" viewBox="0 0 24 24"><circle cx="12" cy="12" r="5.6" /><circle cx="12" cy="12" r="2.2" /><path d="M12 3.6v2.8M12 17.6v2.8M3.6 12h2.8M17.6 12h2.8M6.06 6.06l1.98 1.98M15.96 15.96l1.98 1.98M6.06 17.94l1.98-1.98M15.96 8.04l1.98-1.98" strokeWidth="2.6" /></symbol>
      <symbol id="i-help" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5" /><path d="M9.4 9.4a2.7 2.7 0 0 1 5.2.9c0 1.8-2.6 2.4-2.6 3.9" /><path d="M12 17.1v.2" /></symbol>
      <symbol id="i-user" viewBox="0 0 24 24"><circle cx="12" cy="8" r="3.6" /><path d="M5 20a7 7 0 0 1 14 0" /></symbol>
      <symbol id="i-down" viewBox="0 0 24 24"><path d="m6.5 9.5 5.5 5.5 5.5-5.5" /></symbol>
      <symbol id="i-right" viewBox="0 0 24 24"><path d="m9.5 6 6 6-6 6" /></symbol>
      <symbol id="i-x" viewBox="0 0 24 24"><path d="M6.5 6.5 17.5 17.5M17.5 6.5 6.5 17.5" /></symbol>
      <symbol id="i-refresh" viewBox="0 0 24 24"><path d="M19.5 12a7.5 7.5 0 1 1-2.2-5.3" /><path d="M19.5 4.5v4.6h-4.6" /></symbol>
      <symbol id="i-search" viewBox="0 0 24 24"><circle cx="11" cy="11" r="6.5" /><path d="m16 16 4 4" /></symbol>
      <symbol id="i-tick" viewBox="0 0 24 24"><path d="M4 13.4c1.7 1.2 3.3 2.9 4.7 5.2.4.6 1.1.6 1.5 0 2.6-5.6 6.2-10.1 11.2-14.2" /></symbol>
      <symbol id="i-bang" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.2" /><path d="M12 7.8v5.2M12 16.2v.3" /></symbol>
      <symbol id="i-ring" viewBox="0 0 24 24"><circle cx="12" cy="12" r="7.5" strokeDasharray="3 3.2" /></symbol>
      <symbol id="i-download" viewBox="0 0 24 24"><path d="M12 4v11M7.2 10.4 12 15.2l4.8-4.8M5 19.5h14" /></symbol>
      <symbol id="i-history" viewBox="0 0 24 24"><path d="M4 12a8 8 0 1 0 2.4-5.7" /><path d="M4 4.6v4.2h4.2" /><path d="M12 8v4.4l2.9 1.8" /></symbol>
      <symbol id="i-github" viewBox="0 0 24 24"><path d="M15 21v-3.6a4.2 4.2 0 0 0-.9-3c2.9-.3 5.9-1.4 5.9-6.3a4.9 4.9 0 0 0-1.3-3.4 4.6 4.6 0 0 0-.1-3.4s-1.1-.3-3.5 1.3a12 12 0 0 0-6.3 0C6.4 1 5.3 1.3 5.3 1.3a4.6 4.6 0 0 0-.1 3.4A4.9 4.9 0 0 0 4 8.1c0 4.9 3 6 5.9 6.3a4.2 4.2 0 0 0-.9 3V21" /><path d="M9 18.3c-3.6 1.1-3.6-1.8-5-2.2" /></symbol>
      <symbol id="i-chat" viewBox="0 0 24 24"><path d="M4.5 5.5h15v10h-9l-4.5 4v-4h-1.5z" /></symbol>
      <symbol id="i-external" viewBox="0 0 24 24"><path d="M14 4.5h5.5V10M19.5 4.5l-8.5 8.5" /><path d="M17.5 14v4.5a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1v-11a1 1 0 0 1 1-1H10" /></symbol>
      <symbol id="i-folder" viewBox="0 0 24 24"><path d="M3.5 7a2 2 0 0 1 2-2h4l2 2.5h7a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z" /></symbol>
      <symbol id="i-key" viewBox="0 0 24 24"><circle cx="8" cy="15.5" r="4" /><path d="m10.9 12.6 8.6-8.6M16.5 7l2.5 2.5M14 9.5l2 2" /></symbol>
      <symbol id="i-wallet" viewBox="0 0 24 24"><path d="M4 7.5A2.5 2.5 0 0 1 6.5 5H17v2.5" /><path d="M4 7.5V17a2 2 0 0 0 2 2h14V9.5H6A2 2 0 0 1 4 7.5z" /><path d="M16.2 14.2h.3" /></symbol>
      <symbol id="i-cloud" viewBox="0 0 24 24"><path d="M7.2 18.5h10.3a3.9 3.9 0 0 0 .6-7.8 6 6 0 0 0-11.5 1.6A3.2 3.2 0 0 0 7.2 18.5z" /></symbol>
      <symbol id="i-bell" viewBox="0 0 24 24"><path d="M6.2 9.8a5.8 5.8 0 0 1 11.6 0c0 5.6 2.4 7.2 2.4 7.2H3.8s2.4-1.6 2.4-7.2" /><path d="M10.3 20.2a1.9 1.9 0 0 0 3.4 0" /></symbol>
      <symbol id="i-moon" viewBox="0 0 24 24"><path d="M19.5 14.6A7.8 7.8 0 1 1 9.4 4.5a6.2 6.2 0 0 0 10.1 10.1z" /></symbol>
      <symbol id="i-sun" viewBox="0 0 24 24"><circle cx="12" cy="12" r="3.8" /><path d="M12 3v1.8M12 19.2V21M3 12h1.8M19.2 12H21M5.6 5.6l1.3 1.3M17.1 17.1l1.3 1.3M5.6 18.4l1.3-1.3M17.1 6.9l1.3-1.3" /></symbol>
      <symbol id="i-out" viewBox="0 0 24 24"><path d="M14 4.5h4.5v15H14" /><path d="M10 16l-4-4 4-4M6 12h10" /></symbol>
      <symbol id="i-stop" viewBox="0 0 24 24"><rect x="7" y="7" width="10" height="10" rx="1.6" /></symbol>
      <symbol id="i-play" viewBox="0 0 24 24"><path d="M8 5.8v12.4L18 12z" /></symbol>
      <symbol id="i-sparkle" viewBox="0 0 24 24"><path d="M11 3.8 12.7 9l5.1 1.7-5.1 1.7L11 17.6l-1.7-5.2-5.1-1.7L9.3 9z" /><path d="M18.4 15.2l.7 1.8 1.8.7-1.8.7-.7 1.8-.7-1.8-1.8-.7 1.8-.7z" /></symbol>
      <symbol id="i-wand" viewBox="0 0 24 24"><path d="M4.5 19.5 15 9" /><path d="M14.5 4.5v2.2M19.5 9.5h-2.2M17.9 6.1l1.5-1.5M17.9 12.9l1.5 1.5M11.1 6.1 9.6 4.6" /></symbol>
      <symbol id="i-wrench" viewBox="0 0 24 24"><path d="M14.6 6.4a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.4-3.4a5.6 5.6 0 0 1-7.4 7.4l-6.3 6.3a2 2 0 0 1-2.8-2.8l6.3-6.3a5.6 5.6 0 0 1 7.4-7.4z" /></symbol>
      <symbol id="i-shield" viewBox="0 0 24 24"><path d="M12 3.5 19.2 6v5.4c0 4.4-3 7.9-7.2 9.3-4.2-1.4-7.2-4.9-7.2-9.3V6z" /><path d="m9 12 2.1 2.1 4-4.2" /></symbol>
      <symbol id="i-info" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5" /><path d="M12 11v5.2M12 7.9v.2" /></symbol>
      <symbol id="i-alert" viewBox="0 0 24 24"><path d="M12 4 21 19.5H3z" /><path d="M12 10v4.5M12 17.2v.3" /></symbol>
      <symbol id="i-archive" viewBox="0 0 24 24"><path d="M3.8 5.2h16.4v4H3.8z" /><path d="M5.2 9.2v9.1a1.5 1.5 0 0 0 1.5 1.5h10.6a1.5 1.5 0 0 0 1.5-1.5V9.2" /><path d="M10 13.2h4" /></symbol>
      <symbol id="i-copy" viewBox="0 0 24 24"><rect x="8.5" y="8.5" width="11" height="11" rx="1.6" /><path d="M15.5 8.5V6A1.5 1.5 0 0 0 14 4.5H6A1.5 1.5 0 0 0 4.5 6v8A1.5 1.5 0 0 0 6 15.5h2.5" /></symbol>
      <symbol id="i-lock" viewBox="0 0 24 24"><rect x="4.5" y="10.5" width="15" height="9.5" rx="2.2" /><path d="M8 10.5V8a4 4 0 0 1 8 0v2.5" /></symbol>
      <symbol id="i-eye" viewBox="0 0 24 24"><path d="M2.5 12S6 6.5 12 6.5 21.5 12 21.5 12 18 17.5 12 17.5 2.5 12 2.5 12z" /><circle cx="12" cy="12" r="2.8" /></symbol>
      <symbol id="i-coffee" viewBox="0 0 24 24"><path d="M5 9.2h11v4.6a5 5 0 0 1-5 5h-1a5 5 0 0 1-5-5z" /><path d="M16 10.6h1.4a2.4 2.4 0 0 1 0 4.8H16" /><path d="M8.6 3.6v2.6M12.2 3.6v2.6" /></symbol>
      <symbol id="i-tray" viewBox="0 0 24 24"><path d="M4 5.5h16v13H4z" /><path d="M4 13.5h4.6l1.4 2h4l1.4-2H20" /></symbol>
      <symbol id="i-keyboard" viewBox="0 0 24 24"><rect x="3" y="6.5" width="18" height="11" rx="1.8" /><path d="M7 10.2h.2M10.4 10.2h.2M13.8 10.2h.2M17.2 10.2h.2M8 14h8" /></symbol>
      <symbol id="i-doc" viewBox="0 0 24 24"><path d="M7 3.5h7.5L19 8v12.5H7z" /><path d="M14.5 3.5V8H19M10 12.5h6M10 16.5h6" /></symbol>
      <symbol id="i-clock" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5" /><path d="M12 7.5V12l3 1.8" /></symbol>
      <symbol id="i-okc" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5" /><path d="m8.2 12.2 2.6 2.6 5-5.2" /></symbol>
      <symbol id="i-loader" viewBox="0 0 24 24"><path d="M12 3.5a8.5 8.5 0 1 0 8.5 8.5" /></symbol>
      <symbol id="i-skip" viewBox="0 0 24 24"><path d="M5.5 6v12l8.5-6z" /><path d="M17.5 6v12" /></symbol>
      <symbol id="i-restart" viewBox="0 0 24 24"><path d="M4 12a8 8 0 1 0 2.4-5.7" /><path d="M4 4.6v4.2h4.2" /></symbol>
      <symbol id="i-monitor" viewBox="0 0 24 24"><rect x="3.5" y="4.5" width="17" height="11.5" rx="1.6" /><path d="M9 20h6M12 16v4" /></symbol>
      <symbol id="i-eye-off" viewBox="0 0 24 24"><path d="M4 4.5 20 20M9.6 9.7A2.8 2.8 0 0 0 12 14.8M6.2 7.4C3.9 9 2.5 12 2.5 12S6 17.5 12 17.5c1.5 0 2.9-.35 4.1-.9M18.4 15A13 13 0 0 0 21.5 12S18 6.5 12 6.5c-.7 0-1.3.08-1.9.2" /></symbol>
      <symbol id="i-phone" viewBox="0 0 24 24"><rect x="7" y="3" width="10" height="18" rx="2.2" /><path d="M11 17.6h2" /></symbol>
      <symbol id="i-qr" viewBox="0 0 24 24"><rect x="4" y="4" width="6" height="6" rx="1" /><rect x="14" y="4" width="6" height="6" rx="1" /><rect x="4" y="14" width="6" height="6" rx="1" /><path d="M14 14h2.5v2.5H14zM17.5 17.5H20V20h-2.5zM14 19.5h1M19.5 14v1" /></symbol>
    </svg>
  );
}
