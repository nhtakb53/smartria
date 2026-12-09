// @ts-check
// The left side of the screen: one card per room with its temperature and
// heating, shown only, then the kitchen fan as a row of buttons.
//
// No lamp buttons (2026-12-09): "저기서 직접가서 저기 눌러서 불을 켜고 끌 일이
// 없네", "불켜는건 근데 눈으로 보이고 말로명령하면 되니까 각방 온도나 보자
// 그리고 환기 컨트롤하고 … 밥주는 버튼있고". Lamps stay with voice and the
// wallpad. The screen shows; the fan and the feeder are the only things
// pressed on it.

import { h, deg } from './dom.js';
import { kind } from './controls.js';
import { ventCard } from './vent.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('./controls.js').Updater} Updater
 * @typedef {{rooms: {room: Room, heater: string}[], vents: {room: Room, id: string}[], feeders: string[]}} Layout
 */

/** @param {Map<string, Updater[]>} m @param {string} id @param {Updater} u */
export function bind(m, id, u) {
  m.set(id, [...(m.get(id) || []), u]);
}

/** "식탁 불" → "식탁": the room already says what kind of thing it is. @param {string} name */
function short(name) {
  return name.replace(/\s*불$/, '') || name;
}

/** The words on a device's button: home.json labels, else its name. @param {Store} store @param {string} id */
export function label(store, id) {
  const l = store.home && store.home.labels && store.home.labels[id];
  return l || short(store.devices.get(id)?.name ?? id);
}

/**
 * Picks out of home.json the rooms with a heater (a temperature to show), the
 * fans and the feeders. Devices listed in "hidden" are left out; a heater or
 * fan in no room gets a card of its own. Without home.json, every heater is
 * its own room.
 * @param {Store} store
 * @returns {Layout}
 */
export function layoutOf(store) {
  const home = store.home;
  const hidden = new Set((home && home.hidden) || []);
  const ids = [...store.devices.keys()].filter((id) => !hidden.has(id)).sort();
  /** @type {Room[]} */
  const rooms = home && home.rooms.length
    ? home.rooms.map((r) => ({ id: r.id, name: r.name, devices: r.devices.filter((id) => !hidden.has(id)) }))
    : [];
  const placed = new Set(rooms.flatMap((r) => r.devices));
  for (const id of ids) {
    if (!placed.has(id) && ['heater', 'fan'].includes(kind(store, id))) {
      rooms.push({ id: '_' + id, name: store.devices.get(id)?.name || id, devices: [id] });
    }
  }
  /** @type {Layout} */
  const out = { rooms: [], vents: [], feeders: ids.filter((id) => !placed.has(id) && kind(store, id) === 'feeder') };
  for (const r of rooms) {
    const heater = r.devices.find((id) => kind(store, id) === 'heater');
    if (heater) out.rooms.push({ room: r, heater });
    for (const id of r.devices) if (kind(store, id) === 'fan') out.vents.push({ room: r, id });
    for (const id of r.devices) if (kind(store, id) === 'feeder') out.feeders.push(id);
  }
  return out;
}

/**
 * One room: its name, the temperature large, and the heating under it.
 * @param {Room} room @param {string} heater @param {Map<string, Updater[]>} binders
 */
function roomCard(room, heater, binders) {
  const headId = 'room-' + room.id;
  const temp = h('p', { class: 'room-temp' });
  const heat = h('p', { class: 'heat-state' });
  bind(binders, heater, (d, p) => {
    const cur = d && d.online && d.state.current !== undefined ? deg(d.state.current) : '–';
    temp.textContent = cur;
    temp.setAttribute('aria-label', cur === '–' ? '온도 모름' : '실내 ' + cur.replace('°', '도'));
    // shown, not set: heating is left to the wallpad and voice (Codex 12-09 "난방은 각 방에 표시해주는것만")
    heat.textContent = !d || !d.online ? '연결 안 됨' : p.busy ? '난방 바꾸는 중' : d.state.on ? '난방 ' + deg(d.state.target) : '난방 꺼짐';
    heat.classList.toggle('heating', !!d && d.online && d.state.on);
  });
  return h('section', { class: 'card room', 'aria-labelledby': headId }, h('h2', { id: headId }, room.name), temp, heat);
}

/**
 * Draws the room cards and, under them, the fans.
 * @param {HTMLElement} root @param {Store} store @param {Layout} layout
 * @returns {Map<string, Updater[]>}
 */
export function buildRooms(root, store, layout) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  const parts = [];
  if (layout.rooms.length) {
    parts.push(h('div', { class: 'room-grid' }, ...layout.rooms.map(({ room, heater }) => roomCard(room, heater, binders))));
  }
  for (const { id } of layout.vents) {
    const c = ventCard(store, id);
    bind(binders, id, c.update);
    parts.push(c.el);
  }
  root.replaceChildren(...parts);
  return binders;
}
