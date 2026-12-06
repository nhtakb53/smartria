// @ts-check
// The floor plan. Each room sits where home.json puts it ("at": column, row,
// width, height on the plan grid) and the walls are the gaps between rooms.
// A lit lamp throws a pool of light on its room's floor; a room whose floor
// heating is still below its target warms from the floor up. Pressing a lamp turns it on or off; pressing anywhere
// else in a room opens that room in the panel.

import { h, deg } from './dom.js';
import { kindOf, flip } from './controls.js';
import { icon } from './icons.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('./controls.js').Updater} Updater
 */

const SPEED = /** @type {Record<string, string>} */ ({ low: '약', medium: '중', high: '강' });

/** "식탁 불" → "식탁": the room already says what kind of thing it is. @param {string} name */
function short(name) {
  return name.replace(/\s*불$/, '') || name;
}

/**
 * @param {HTMLElement} root
 * @param {Store} store
 * @param {Room[]} rooms
 * @param {{cols: number, rows: number} | undefined} grid  no grid: rooms flow in rows
 * @param {(id: string) => void} onSelect
 * @returns {{binders: Map<string, Updater[]>, select: (id: string) => void, cell: (id: string) => HTMLElement | undefined}}
 */
export function buildPlan(root, store, rooms, grid, onSelect) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  /** @type {Map<string, {cell: HTMLElement, pick: HTMLElement}>} */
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
    const lamps = lights.map((id) => {
      const label = h('span', { class: 'l' });
      const btn = h('button', {
        class: 'fx',
        type: 'button',
        role: 'switch',
        onclick: () => {
          flip(store, id);
          onSelect(room.id); // the panel shows the light's progress
        },
      }, h('span', { class: 'bulb' }, icon('lamp')), label);
      return { id, btn, label };
    });
    const temp = h('span', { class: 't' });
    const meta = h('span', { class: 'm' });
    const pick = h('button', { class: 'pick', type: 'button', 'aria-pressed': 'false', 'aria-label': room.name + ' 자세히', onclick: () => onSelect(room.id) });
    const cell = h('div', { class: 'cell', style },
      pick,
      h('span', { class: 'top' }, h('span', { class: 'n' }, room.name), temp),
      h('span', { class: 'fxs' }, ...lamps.map((l) => l.btn)),
      meta);
    cells.set(room.id, { cell, pick });

    const update = () => {
      const ds = room.devices.map((id) => store.devices.get(id));
      let lit = 0;
      for (const { id, btn, label } of lamps) {
        const d = store.devices.get(id);
        const on = !!d && d.state.on;
        if (on) lit++;
        const name = d ? d.name : id;
        label.textContent = short(name);
        btn.setAttribute('aria-label', name);
        btn.setAttribute('aria-checked', String(on));
        btn.classList.toggle('on', on);
        btn.classList.toggle('busy', store.progress(id).busy);
        btn.classList.toggle('lost', !d || !d.online);
      }
      const heater = ds.find((d) => d && d.kind === 'heater');
      const fan = ds.find((d) => d && d.kind === 'fan');
      temp.textContent = heater && heater.state.current !== undefined ? deg(heater.state.current) : '';
      /** @type {HTMLElement[]} */
      const tags = [];
      if (heater && heater.state.on) tags.push(h('span', { class: 'tag heat' }, icon('heat'), '난방 ' + deg(heater.state.target)));
      if (fan && fan.state.on) tags.push(h('span', { class: 'tag air' }, icon('fan'), '환기 ' + (SPEED[fan.state.speed || ''] || '')));
      meta.replaceChildren(...tags);
      cell.classList.toggle('lit', lit > 0);
      const on = !!heater && heater.state.on;
      cell.classList.toggle('heat', on);
      const cur = heater && heater.state.current;
      const want = heater && heater.state.target;
      cell.classList.toggle('warming', on && (cur === undefined || want === undefined || cur < want));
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
      for (const [rid, { cell, pick }] of cells) {
        cell.classList.toggle('sel', rid === id);
        pick.setAttribute('aria-pressed', String(rid === id));
      }
    },
    /** a room's cell, for things that live in it (the dog) */
    cell: (id) => cells.get(id)?.cell,
  };
}
