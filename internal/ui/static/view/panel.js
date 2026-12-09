// @ts-check
// The side panel: the chosen room's heating and ventilation, and below them
// big tiles for the things used from anywhere (the feeder, the PC) and any
// device home.json does not place in a room. Lights are not repeated here:
// they are pressed on the plan itself.

import { h, deg } from './dom.js';
import { controlFor, kindOf, changedText, stateWord, busyText } from './controls.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('./controls.js').Updater} Updater
 */

const ORDER = ['heater', 'fan'];

/** @param {Map<string, Updater[]>} m @param {string} id @param {Updater} u */
function bind(m, id, u) {
  m.set(id, [...(m.get(id) || []), u]);
}

/** The room's devices the panel shows (heating, ventilation). @param {Store} store @param {Room} room */
export function panelDevices(store, room) {
  const kind = (/** @type {string} */ id) => store.devices.get(id)?.kind ?? kindOf(id);
  return room.devices.filter((id) => ORDER.includes(kind(id))).sort((a, b) => ORDER.indexOf(kind(a)) - ORDER.indexOf(kind(b)));
}

/**
 * @param {HTMLElement} root
 * @param {Store} store
 * @param {Room | undefined} room
 * @returns {Map<string, Updater[]>}
 */
export function buildRoom(root, store, room) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  const ids = room ? panelDevices(store, room) : [];
  if (!room || !ids.length) {
    root.replaceChildren(h('p', { class: 'hint' }, '난방은 평면에서 방을 누르면 여기에 나와요'));
    return binders;
  }
  const temp = h('b');
  const now = h('p', { class: 'now' }, h('span', {}, '지금'), temp);
  const head = h('header', {}, h('h2', {}, room.name), now);
  // the room's last change and who made it: "조명4 켜짐 · 14:20 월패드에서"
  const recent = h('p', { class: 'recent' });
  const showRecent = () => {
    /** @type {import('../store.js').Device | undefined} */
    let best;
    let bestAt = 0;
    for (const id of room.devices) {
      const d = store.devices.get(id);
      const at = d && d.changed ? Date.parse(d.changed.at) : NaN;
      if (d && at > bestAt) { best = d; bestAt = at; }
    }
    const c = changedText(best);
    // a command still on its way is not done yet (원칙 3): "켜는 중", not "켜짐"
    const p = best ? store.progress(best.id) : undefined;
    const word = best && p && p.busy ? busyText(p, best.state.on) : best ? stateWord(best) : '';
    recent.textContent = best && c ? best.name + ' ' + word + ' · ' + c.when + (c.by ? ' ' + c.by + '에서' : '') : '';
    recent.hidden = !c;
  };
  for (const id of room.devices) bind(binders, id, showRecent);
  const list = h('div', { class: 'controls' });
  for (const id of ids) {
    const c = controlFor(store, id);
    list.append(c.el);
    bind(binders, id, c.update);
  }
  const heater = ids.find((id) => (store.devices.get(id)?.kind ?? kindOf(id)) === 'heater');
  if (heater) {
    bind(binders, heater, (d) => {
      temp.textContent = d && d.state.current !== undefined ? deg(d.state.current) : '';
    });
  } else {
    now.hidden = true;
  }
  root.replaceChildren(head, recent, list);
  return binders;
}

/**
 * @param {HTMLElement} root
 * @param {Store} store
 * @param {string[]} ids
 * @returns {Map<string, Updater[]>}
 */
export function buildAlways(root, store, ids) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  root.replaceChildren(...ids.map((id) => {
    const c = controlFor(store, id);
    bind(binders, id, c.update);
    return c.el;
  }));
  root.hidden = !ids.length;
  return binders;
}
