import type { ReactNode } from 'react';
import { Icon, type IconName } from '../icons';
import type { Cell, CellState, MarkState } from '../work';

/** data-tip carries a tooltip: a title and an optional line under it. */
export const tip = (title: string, detail = ''): { 'data-tip': string } => ({ 'data-tip': detail ? `${title}|${detail}` : title });

/** The mark in the red margin: a red tick, an orange dot, an orange bang or a dashed ring. */
export function Mark({ state, className = 'row-mk' }: { state: MarkState; className?: string }) {
  if (state === 'ok') return <span className={`${className} ok`}><Icon name="tick" /></span>;
  if (state === 'warn') return <span className={`${className} warn`}><Icon name="bang" /></span>;
  if (state === 'now') return <span className={`${className} now`} />;
  if (state === 'past') return <span className={`${className} todo past`} />;
  return <span className={`${className} todo`}><Icon name="ring" /></span>;
}

/** 田字格 cells drawn from counts alone: no numbers, one note for all of them. */
export function CountCells({ cells, note, small = false }: { cells: CellState[]; note: string; small?: boolean }) {
  if (!cells.length) return <span className="cells-note">{note}</span>;
  return (
    <span className={small ? 'cells sm' : 'cells'} role="img" aria-label={note} {...tip(note)}>
      {cells.map((state, index) => <span key={index} className={state ? `cell ${state}` : 'cell'} />)}
    </span>
  );
}

/** 田字格 cells for levels a task reported one by one. */
export function LevelCells({ cells, small = false }: { cells: Cell[]; small?: boolean }) {
  if (!cells.length) return <span />;
  return (
    <span className={small ? 'cells sm' : 'cells'}>
      {cells.map((cell, index) => (
        <span key={index} className={cell.state ? `cell ${cell.state}` : 'cell'} {...(cell.title ? tip(`第 ${index + 1} 关 · ${cell.title}`, cell.detail) : {})}>
          <b>{index + 1}</b>
        </span>
      ))}
    </span>
  );
}

export function Legend({ children }: { children?: ReactNode }) {
  return (
    <div className="legend">
      <span><span className="cell ok" />满分</span>
      <span><span className="cell now" />正在做</span>
      <span><span className="cell warn" />需要注意</span>
      <span><span className="cell" />还没做</span>
      {children}
    </div>
  );
}

export function Switch({ checked, label, disabled = false, onChange }: { checked: boolean; label: string; disabled?: boolean; onChange: (value: boolean) => void }) {
  return <button type="button" className="sw" role="switch" aria-label={label} aria-checked={checked} disabled={disabled} onClick={() => onChange(!checked)} />;
}

export function Seg<T extends string>({ value, options, onChange, label }: { value: T; options: [T, string][]; onChange: (value: T) => void; label: string }) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map(([key, text]) => <button key={key} type="button" aria-pressed={value === key} onClick={() => onChange(key)}>{text}</button>)}
    </div>
  );
}

/** One settings card: an icon, what it is, a line about it, and its controls on the right. */
export function Card({ icon, title, desc, tone, wide = false, children }: { icon: IconName; title: string; desc?: ReactNode; tone?: 'ok' | 'warn'; wide?: boolean; children?: ReactNode }) {
  return (
    <div className={wide ? 'sc wide' : 'sc'}>
      <Icon name={icon} />
      <div className="sc-text">
        <span className="sc-t">{title}</span>
        {desc ? <span className={tone ? `sc-d ${tone}` : 'sc-d'}>{desc}</span> : null}
      </div>
      <div className="sc-ctl">{children}</div>
    </div>
  );
}

export function Spinner() {
  return <Icon name="loader" className="spin" />;
}
