// @ts-check
// The floor plan. Each room sits where home.json puts it ("at": column, row,
// width, height on the plan grid) and the walls are the gaps between rooms.
// A room's floor is lit while any of its lights is on and carries a fine
// hatch while its floor heating runs. Pressing a room opens it in the panel.

import { h, deg } from './dom.js';
import { fixture, kindOf } from './controls.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('./controls.js').Updater} Updater
 */

const SPEED = /** @type {Record<string, string>} */ ({ low: '약', medium: '중', high: '강' });

/**
 * @param {HTMLElement} root
 * @param {Store} store
 * @param {Room[]} rooms
 * @param {{cols: number, rows: number} | undefined} grid  no grid: rooms flow in rows
 * @param {(id: string) => void} onSelect
 * @returns {{binders: Map<string, Updater[]>, select: (id: string) => void}}
 */
export function buildPlan(root, store, rooms, grid, onSelect) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  /** @type {Map<string, HTMLElement>} */
  const cells = new Map();
  const placed = !!grid && rooms.every((r) => r.at && r.at.length === 4);
  root.classList.toggle('auto', !placed);
  if (placed && grid) {
    root.style.setProperty('--cols', String(grid.cols));
    root.style.setProperty('--rows', String(grid.rows));
  } else {
    root.style.removeProperty('--cols');
    root.style.removeProperty('--rows');
  }

  const out = rooms.map((room) => {
    const style = placed && room.at
      ? `grid-area:${room.at[1] + 1}/${room.at[0] + 1}/span ${room.at[3]}/span ${room.at[2]}`
      : undefined;
    if (!room.devices.length) {
      // a bath or an entrance: part of the flat, nothing to control
      return h('div', { class: 'cell bare', style }, h('span', { class: 'n' }, room.name));
    }
    const lights = room.devices.filter((id) => (store.devices.get(id)?.kind ?? kindOf(id)) === 'light');
    const marks = lights.map(() => fixture());
    const meta = h('span', { class: 'm' });
    const cell = h('button', {
      class: 'cell',
      type: 'button',
      style,
      'aria-pressed': 'false',
      onclick: () => onSelect(room.id),
    }, h('span', { class: 'n' }, room.name), h('span', { class: 'fxs' }, ...marks), meta);
    cells.set(room.id, cell);

    const update = () => {
      const ds = room.devices.map((id) => store.devices.get(id));
      let lit = false;
      lights.forEach((id, i) => {
        const d = store.devices.get(id);
        const on = !!d && d.state.on;
        lit = lit || on;
        marks[i].classList.toggle('on', on);
        marks[i].classList.toggle('busy', store.progress(id).busy);
        marks[i].classList.toggle('lost', !d || !d.online);
      });
      const heater = ds.find((d) => d && d.kind === 'heater');
      const fan = ds.find((d) => d && d.kind === 'fan');
      /** @type {string[]} */
      const words = [];
      if (heater && heater.state.current !== undefined) words.push(deg(heater.state.current));
      if (heater && heater.state.on) words.push('난방 ' + deg(heater.state.target));
      if (fan && fan.state.on) words.push('환기 ' + (SPEED[fan.state.speed || ''] || ''));
      meta.replaceChildren(...words.map((w) => h('span', {}, w)));
      cell.classList.toggle('lit', lit);
      cell.classList.toggle('heat', !!heater && heater.state.on);
      cell.classList.toggle('busy', room.devices.some((id) => store.progress(id).busy));
      cell.classList.toggle('lost', ds.some((d) => d && !d.online));
    };
    for (const id of room.devices) binders.set(id, [...(binders.get(id) || []), update]);
    return cell;
  });
  root.replaceChildren(...out);

  return {
    binders,
    select(id) {
      for (const [rid, cell] of cells) cell.setAttribute('aria-pressed', String(rid === id));
    },
  };
}
