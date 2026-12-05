// @ts-check
// The side panel: the chosen room's controls, and below them the things used
// every day wherever you stand (the feeder, the PC) and any device home.json
// does not place in a room.

import { h, deg } from './dom.js';
import { controlFor, kindOf, usable } from './controls.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('./controls.js').Updater} Updater
 */

const ORDER = ['light', 'heater', 'fan', 'switch'];

/** @param {Map<string, Updater[]>} m @param {string} id @param {Updater} u */
function bind(m, id, u) {
  m.set(id, [...(m.get(id) || []), u]);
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
  if (!room) {
    root.replaceChildren(h('p', { class: 'hint' }, '평면에서 방을 누르세요'));
    return binders;
  }
  const temp = h('b');
  const now = h('p', { class: 'now' }, h('span', {}, '지금'), temp);
  const head = h('header', {}, h('h2', {}, room.name), now);
  const kind = (/** @type {string} */ id) => store.devices.get(id)?.kind ?? kindOf(id);
  const ids = [...room.devices].sort((a, b) => ORDER.indexOf(kind(a)) - ORDER.indexOf(kind(b)));
  const list = h('div', { class: 'controls' });
  for (const id of ids) {
    const c = controlFor(store, id);
    list.append(c.el);
    bind(binders, id, c.update);
  }
  // with two or more lights, one press puts the room dark
  const lights = ids.filter((id) => kind(id) === 'light');
  if (lights.length > 1) {
    const off = h('button', {
      class: 'alloff',
      type: 'button',
      onclick: () => {
        for (const id of lights) {
          const d = usable(store, id);
          if (d && d.state.on) store.command(id, { on: false });
        }
      },
    }, '이 방 불 모두 끄기');
    list.children[lights.length - 1].after(off);
    const show = () => { off.hidden = !lights.some((id) => store.devices.get(id)?.state.on); };
    for (const id of lights) bind(binders, id, show);
  }
  const heater = ids.find((id) => kind(id) === 'heater');
  if (heater) {
    bind(binders, heater, (d) => {
      temp.textContent = d && d.state.current !== undefined ? deg(d.state.current) : '';
    });
  }
  if (!heater) now.hidden = true;
  root.replaceChildren(head, list);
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
