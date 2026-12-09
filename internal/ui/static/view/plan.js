// @ts-check
// The floor plan. Each room sits where home.json puts it ("at": column, row,
// width, height on the plan grid) and the walls are the gaps between rooms.
// Every light is a big button on its room's floor: press it to switch it.
// A room with several lights also has one button for all of them. A room
// with heating or ventilation is itself a button that opens those in the
// panel. A lit room's floor is lit; a room whose floor heating is still
// below its target warms from the floor up.

import { h, deg } from './dom.js';
import { kindOf, flip, usable } from './controls.js';
import { panelDevices } from './panel.js';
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
 * Short words for a lamp waiting on the wallpad.
 * @param {import('./controls.js').Progress} p @param {boolean} shownOn
 */
function lampWait(p, shownOn) {
  if (p.slow) return '기다리는 중';
  // while a command is pending the server already shows the asked-for state
  const on = p.want && p.want.on !== undefined ? p.want.on : shownOn;
  return on ? '켜는 중' : '끄는 중';
}

/**
 * The room button: if any lamp is on, turn the lit ones off; else turn all on.
 * Lamps busy with a command or offline are left alone.
 * @param {Store} store @param {string[]} ids
 */
function flipAll(store, ids) {
  const on = !ids.some((id) => store.devices.get(id)?.state.on);
  for (const id of ids) {
    const d = usable(store, id);
    if (d && d.state.on !== on) store.command(id, { on });
  }
}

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
      const btn = h('button', { class: 'fx', type: 'button', role: 'switch', onclick: () => flip(store, id) }, icon('lamp'), label);
      return { id, btn, label };
    });
    const temp = h('span', { class: 't' });
    const big = h('b', { class: 'big' });
    const meta = h('span', { class: 'm' });
    // a room with several lamps gets one button for all of them, like the
    // Google Home group of the same name (Home Assistant's area card does the same)
    const allWord = h('span', { class: 'l' });
    const all = lamps.length > 1
      ? h('button', { class: 'all', type: 'button', onclick: () => flipAll(store, lights) }, icon('lamp'), allWord)
      : null;
    const selectable = panelDevices(store, room).length > 0;
    const pick = selectable
      ? h('button', { class: 'pick', type: 'button', 'aria-pressed': 'false', 'aria-label': room.name + ' 난방·환기', onclick: () => onSelect(room.id) })
      : null;
    const cell = h('div', { class: 'cell' + (lamps.length ? '' : ' nolamp') + (selectable ? '' : ' fixed'), style },
      pick,
      h('span', { class: 'top' }, h('span', { class: 'n' }, room.name), temp),
      lamps.length ? h('span', { class: 'fxs', style: `--n:${lamps.length}` }, ...lamps.map((l) => l.btn)) : big,
      all,
      meta);
    if (pick) cells.set(room.id, { cell, pick });

    const update = () => {
      const ds = room.devices.map((id) => store.devices.get(id));
      let lit = 0;
      for (const { id, btn, label } of lamps) {
        const d = store.devices.get(id);
        const on = !!d && d.state.on;
        if (on) lit++;
        const name = d ? d.name : id;
        const p = store.progress(id);
        // the wallpad takes 7 to 12 seconds: say so on the lamp itself, in place of its name
        label.textContent = !d || !d.online ? '연결 안 됨' : p.busy ? lampWait(p, on) : short(name);
        btn.setAttribute('aria-label', name);
        btn.setAttribute('aria-checked', String(on));
        btn.classList.toggle('on', on);
        btn.classList.toggle('busy', p.busy);
        btn.classList.toggle('lost', !d || !d.online);
      }
      if (all) {
        // one lamp on its way says so on that lamp; the room button speaks for several
        const busy = lights.filter((id) => store.progress(id).busy);
        const many = busy.length > 1;
        const turningOn = busy.some((id) => store.progress(id).want?.on === true);
        allWord.textContent = many ? (turningOn ? '켜는 중' : '끄는 중') : lit ? '모두 끄기' : '모두 켜기';
        all.setAttribute('aria-label', room.name + ' 불 ' + (lit ? '모두 끄기' : '모두 켜기'));
        all.classList.toggle('busy', many);
        all.toggleAttribute('disabled', !lights.some((id) => usable(store, id)));
      }
      const heater = ds.find((d) => d && d.kind === 'heater');
      const fan = ds.find((d) => d && d.kind === 'fan');
      const cur = heater && heater.state.current !== undefined ? deg(heater.state.current) : '';
      // without lamps the room's temperature (or its fan) fills the floor; with them it sits in the corner
      temp.textContent = lamps.length ? cur : '';
      if (cur) big.textContent = cur;
      else if (fan) big.replaceChildren(icon('fan'), h('span', {}, fan.state.on ? SPEED[fan.state.speed || ''] || '켜짐' : '꺼짐'));
      else big.textContent = '';
      big.classList.toggle('word', !cur);
      /** @type {HTMLElement[]} */
      const tags = [];
      if (heater && heater.state.on) tags.push(h('span', { class: 'tag heat' }, icon('heat'), '난방 ' + deg(heater.state.target)));
      // a room with only a fan already says so in the middle
      if (fan && fan.state.on && (lamps.length || heater)) tags.push(h('span', { class: 'tag air' }, icon('fan'), '환기 ' + (SPEED[fan.state.speed || ''] || '')));
      meta.replaceChildren(...tags);
      cell.classList.toggle('lit', lit > 0);
      const on = !!heater && heater.state.on;
      cell.classList.toggle('heat', on);
      const now = heater && heater.state.current;
      const want = heater && heater.state.target;
      cell.classList.toggle('warming', on && (now === undefined || want === undefined || now < want));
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
  };
}
