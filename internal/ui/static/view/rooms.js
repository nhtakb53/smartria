// @ts-check
// The rooms, in three bands (private/dashboard-concept, 2026-12-09):
//   1. the room with the most lamps, across the width (우리 집: 거실)
//   2. the other rooms with lamps, side by side (침실, 옷방, 컴터방)
//   3. the fans, one row each (주방 환기)
// A room card has its name and, shown only, its temperature and heating,
// then a button per lamp. Only what works is drawn: devices smartria does
// not reach yet (the air conditioners, the purifier, the washer) get no place
// until they do, and there is no "모두 끄기" (2026-12-09 "불필요한 버튼좀 빼고
// 누르기 쉽도록", "에어컨 버튼 다 빼고", "모두켜기 모두끄기 버튼은 빼", "공청기도빼").
// The rooms in the middle band are as wide as their buttons, so every lamp
// is about the same size.

import { h, deg, icon } from './dom.js';
import { kind, waitWord, flip, mark } from './controls.js';
import { ventCard } from './vent.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('./controls.js').Updater} Updater
 * @typedef {{main?: Room, middle: Room[], vents: {room: Room, id: string}[], feeders: string[]}} Layout
 */

const LAMPISH = ['light', 'switch'];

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

/** @param {Store} store @param {Room} r */
function lampsOf(store, r) {
  return r.devices.filter((id) => LAMPISH.includes(kind(store, id)));
}

/**
 * Sorts home.json's rooms into the bands. Devices listed in "hidden" are not
 * drawn; devices in no room land in a room of their own ("그 밖"), fans and
 * the feeder in their own cards. Without home.json: all lamps in one room.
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
  const loose = ids.filter((id) => !placed.has(id));
  const feeders = loose.filter((id) => kind(store, id) === 'feeder');
  const others = loose.filter((id) => kind(store, id) !== 'feeder');
  if (others.length) rooms.push({ id: '_rest', name: rooms.length ? '그 밖' : '조명', devices: others });

  /** @type {Layout} */
  const out = { middle: [], vents: [], feeders };
  /** @type {Room[]} */
  const lampRooms = [];
  for (const r of rooms) {
    for (const id of r.devices) if (kind(store, id) === 'fan') out.vents.push({ room: r, id });
    for (const id of r.devices) if (kind(store, id) === 'feeder') out.feeders.push(id);
    if (r.devices.some((id) => [...LAMPISH, 'heater'].includes(kind(store, id)))) lampRooms.push(r);
  }
  let main = lampRooms[0];
  for (const r of lampRooms) if (lampsOf(store, r).length > lampsOf(store, main).length) main = r;
  out.main = main;
  out.middle = lampRooms.filter((r) => r !== main);
  return out;
}

/**
 * One room card.
 * @param {Store} store @param {Room} room @param {boolean} main
 * @param {Map<string, Updater[]>} binders
 */
function roomCard(store, room, main, binders) {
  const lights = lampsOf(store, room);
  const heater = room.devices.find((id) => kind(store, id) === 'heater');
  const headId = 'room-' + room.id;

  const temp = h('strong', { class: 'current-temp' });
  const heat = h('span', { class: 'heat-state' });
  const readout = h('span', { class: 'heat-readout' }, temp, heat);
  readout.hidden = !heater;
  const head = h('header', {}, h('h2', { id: headId }, room.name), readout);

  const lampRow = h('div', { class: 'lamps', role: 'group', 'aria-label': room.name + ' 조명' });
  for (const id of lights) {
    const name = h('span', {});
    const btn = h('button', { class: 'lamp', type: 'button', role: 'switch', onclick: () => flip(store, id) }, icon('bulb'), name);
    lampRow.append(btn);
    bind(binders, id, (d, p) => {
      const on = !!d && d.state.on;
      // the wallpad takes 7 to 12 seconds: say so on the lamp itself, in place of its name
      name.textContent = !d || !d.online ? '연결 안 됨' : p.busy ? waitWord(p, on) : label(store, id);
      btn.setAttribute('aria-label', room.name + ' ' + (d ? d.name : id));
      btn.setAttribute('aria-checked', String(on));
      mark(btn, d, p);
    });
  }

  if (!lampRow.childElementCount) lampRow.hidden = true;

  if (heater) {
    bind(binders, heater, (d, p) => {
      const cur = d && d.state.current !== undefined ? deg(d.state.current) : '';
      temp.textContent = cur;
      temp.setAttribute('aria-label', cur ? '실내 ' + cur.replace('°', '도') : '');
      // shown, not set: heating is left to the wallpad and voice (Codex 12-09 "난방은 각 방에 표시해주는것만")
      heat.textContent = !d || !d.online ? '난방 연결 안 됨' : p.busy ? '난방 바꾸는 중' : d.state.on ? '난방 ' + deg(d.state.target) : '난방 꺼짐';
      readout.classList.toggle('heating', !!d && d.state.on);
    });
  }

  return h('section', { class: 'card climate-room' + (main ? ' main' : ''), 'aria-labelledby': headId }, head, lampRow);
}

/**
 * Draws the three bands into root.
 * @param {HTMLElement} root @param {Store} store @param {Layout} layout
 * @returns {Map<string, Updater[]>}
 */
export function buildRooms(root, store, layout) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  const bands = [];
  if (layout.main) bands.push(h('div', { class: 'band b1' }, roomCard(store, layout.main, true, binders)));
  if (layout.middle.length) {
    // each room as wide as its lamps, and never so narrow that its name and
    // temperature do not fit
    const widths = layout.middle.map((r) => Math.max(lampsOf(store, r).length, 1.3) + 'fr');
    bands.push(h('div', { class: 'band b2', style: '--cols:' + widths.join(' ') },
      ...layout.middle.map((r) => roomCard(store, r, false, binders))));
  }
  if (layout.vents.length) {
    bands.push(h('div', { class: 'band b3' }, ...layout.vents.map(({ id }) => {
      const c = ventCard(store, id);
      bind(binders, id, c.update);
      return c.el;
    })));
  }
  root.replaceChildren(...bands);
  return binders;
}
