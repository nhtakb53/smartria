// @ts-check
// The rooms, in three bands (private/dashboard-concept, 2026-12-09):
//   1. the room with the most lamps, across the width (우리 집: 거실)
//   2. the other rooms with lamps, side by side (침실, 옷방, 컴터방)
//   3. the fans, one row each (주방 환기)
// A room card has its name and, shown only, its temperature and heating;
// then a button per lamp, one for all its lamps, and the things home.json
// lists as planned (not reached by smartria yet) as dashed outlines.
// Rooms with none of these (a dining room with only a washer to come) and
// the feeder go to the right-hand column (side.js).

import { h, deg, icon } from './dom.js';
import { kind, waitWord, usable, flip, mark } from './controls.js';
import { showArt } from './art.js';
import { ventCard } from './vent.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('../store.js').Planned} Planned
 * @typedef {import('./controls.js').Updater} Updater
 * @typedef {{main?: Room, middle: Room[], vents: {room: Room, id: string}[], side: Room[], feeders: string[]}} Layout
 */

const LAMPISH = ['light', 'switch'];
const AIR = ['ac'];
const PLANNED_IN_ROOM = ['light', 'plug', 'ac', 'purifier', 'camera'];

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
    ? home.rooms.map((r) => ({ ...r, devices: r.devices.filter((id) => !hidden.has(id)) }))
    : [];
  const placed = new Set(rooms.flatMap((r) => r.devices));
  const loose = ids.filter((id) => !placed.has(id));
  const feeders = loose.filter((id) => kind(store, id) === 'feeder');
  const others = loose.filter((id) => kind(store, id) !== 'feeder');
  if (others.length) rooms.push({ id: '_rest', name: rooms.length ? '그 밖' : '조명', devices: others });

  /** @type {Layout} */
  const out = { middle: [], vents: [], side: [], feeders };
  /** @type {Room[]} */
  const lampRooms = [];
  for (const r of rooms) {
    const planned = r.planned || [];
    for (const id of r.devices) if (kind(store, id) === 'fan') out.vents.push({ room: r, id });
    for (const id of r.devices) if (kind(store, id) === 'feeder') out.feeders.push(id);
    const here = r.devices.some((id) => [...LAMPISH, 'heater'].includes(kind(store, id)))
      || planned.some((p) => PLANNED_IN_ROOM.includes(p.kind));
    if (here) lampRooms.push(r);
    else if (planned.length) out.side.push(r);
  }
  // the main room: the most lamps, counting those still to come
  const lamps = (/** @type {Room} */ r) => r.devices.filter((id) => kind(store, id) === 'light').length
    + (r.planned || []).filter((p) => p.kind === 'light' || p.kind === 'plug').length;
  let main = lampRooms[0];
  for (const r of lampRooms) if (lamps(r) > lamps(main)) main = r;
  out.main = main;
  out.middle = lampRooms.filter((r) => r !== main);
  return out;
}

/**
 * A thing home.json lists that smartria does not reach yet: drawn as a
 * dashed outline, not a button, so nobody presses it for nothing.
 * @param {Planned} p @param {string} cls
 */
function plannedTile(p, cls) {
  const names = /** @type {Record<string, string>} */ ({ ac: '에어컨', purifier: '공기청정기', camera: '카메라', plug: '플러그', light: '조명' });
  const icons = /** @type {Record<string, string>} */ ({ light: 'bulb', plug: 'bulb', ac: 'snow', purifier: 'breeze', camera: 'camera' });
  const ic = icon(icons[p.kind] || 'plug');
  const img = /** @type {HTMLImageElement} */ (h('img', { class: 'button-art', alt: '' }));
  const el = h('span', { class: cls + ' planned', role: 'img', 'aria-label': (p.name || names[p.kind] || p.kind) + ', 아직 연결 전' },
    img, ic, h('span', { class: 'p-name' }, p.name || names[p.kind] || p.kind), h('small', {}, '연결 전'));
  return { el, show: () => showArt(img, ic, p.kind) };
}

/**
 * One room card.
 * @param {Store} store @param {Room} room @param {boolean} main
 * @param {Map<string, Updater[]>} binders @param {(() => void)[]} arts
 */
function roomCard(store, room, main, binders, arts) {
  const planned = room.planned || [];
  const lights = room.devices.filter((id) => LAMPISH.includes(kind(store, id)));
  const heater = room.devices.find((id) => kind(store, id) === 'heater');
  const extrasPlanned = planned.filter((p) => !['light', 'plug', ...AIR].includes(p.kind) && PLANNED_IN_ROOM.includes(p.kind));
  const acPlanned = planned.find((p) => AIR.includes(p.kind));
  const headId = 'room-' + room.id;

  const temp = h('strong', { class: 'current-temp' });
  const heat = h('span', { class: 'heat-state' });
  const readout = h('span', { class: 'heat-readout' }, temp, heat);
  readout.hidden = !heater;
  const head = h('header', {}, h('h2', { id: headId }, room.name), readout);

  const lampRow = h('div', { class: 'lamps', role: 'group', 'aria-label': room.name + ' 조명' });
  const lamps = lights.map((id) => {
    const name = h('span', {});
    const btn = h('button', { class: 'lamp', type: 'button', role: 'switch', onclick: () => flip(store, id) }, icon('bulb'), name);
    lampRow.append(btn);
    /** @type {Updater} */
    const update = (d, p) => {
      const on = !!d && d.state.on;
      // the wallpad takes 7 to 12 seconds: say so on the lamp itself, in place of its name
      name.textContent = !d || !d.online ? '연결 안 됨' : p.busy ? waitWord(p, on) : label(store, id);
      btn.setAttribute('aria-label', room.name + ' ' + (d ? d.name : id));
      btn.setAttribute('aria-checked', String(on));
      mark(btn, d, p);
    };
    bind(binders, id, update);
    return btn;
  });
  for (const p of planned.filter((q) => q.kind === 'light' || q.kind === 'plug')) {
    const t = plannedTile(p, 'lamp');
    lampRow.append(t.el);
    arts.push(t.show);
  }

  // a room with several lamps gets one button for all of them, like the
  // Google Home group of the same name (docs/dashboard.md 5절)
  if (lights.length > 1) {
    const all = h('button', { class: 'all-lamps', type: 'button', onclick: () => flipAll(store, lights) });
    lampRow.append(all);
    const update = () => {
      const lit = lights.some((id) => store.devices.get(id)?.state.on);
      const busy = lights.filter((id) => store.progress(id).busy);
      // one lamp on its way says so on that lamp; this button speaks for several
      const many = busy.length > 1;
      const turningOn = busy.some((id) => store.progress(id).want?.on === true);
      all.textContent = many ? (turningOn ? '켜는 중' : '끄는 중') : lit ? '모두 끄기' : '모두 켜기';
      all.setAttribute('aria-label', room.name + ' 조명 ' + (lit ? '모두 끄기' : '모두 켜기'));
      all.classList.toggle('busy', many);
      all.classList.toggle('some-on', lit);
      all.toggleAttribute('disabled', !lights.some((id) => usable(store, id)));
    };
    for (const id of lights) bind(binders, id, update);
  }
  if (!lampRow.childElementCount) lampRow.hidden = true;

  /** @type {HTMLElement | null} */
  let air = null;
  if (acPlanned) {
    const t = plannedTile(acPlanned, 'ac-power');
    air = h('div', { class: 'air off' }, t.el);
    arts.push(t.show);
  }
  /** @type {HTMLElement | null} */
  let extras = null;
  if (extrasPlanned.length) {
    extras = h('div', { class: 'extras' });
    for (const p of extrasPlanned) {
      const t = plannedTile(p, p.kind === 'purifier' ? 'purifier' : 'tapo');
      extras.append(t.el);
      arts.push(t.show);
    }
  }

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

  const cls = 'card climate-room' + (main ? ' main' : '') + (extras ? ' has-extras' : '') + (air ? '' : ' no-air');
  return h('section', { class: cls, 'aria-labelledby': headId }, head, lampRow, air, extras);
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
 * Draws the three bands into root.
 * @param {HTMLElement} root @param {Store} store @param {Layout} layout
 * @returns {{binders: Map<string, Updater[]>, arts: (() => void)[]}}
 */
export function buildRooms(root, store, layout) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  /** @type {(() => void)[]} */
  const arts = [];
  const bands = [];
  if (layout.main) bands.push(h('div', { class: 'band b1' }, roomCard(store, layout.main, true, binders, arts)));
  if (layout.middle.length) {
    bands.push(h('div', { class: 'band b2', style: '--n:' + layout.middle.length }, ...layout.middle.map((r) => roomCard(store, r, false, binders, arts))));
  }
  if (layout.vents.length) {
    bands.push(h('div', { class: 'band b3' }, ...layout.vents.map(({ id }) => {
      const c = ventCard(store, id);
      bind(binders, id, c.update);
      return c.el;
    })));
  }
  root.replaceChildren(...bands);
  return { binders, arts };
}
