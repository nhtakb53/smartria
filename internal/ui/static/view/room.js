// @ts-check
// Room cards: lights first, then heating and ventilation (docs/dashboard.md 5절).

import { h, deg } from './dom.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Device} Device
 * @typedef {ReturnType<Store['progress']>} Progress
 * @typedef {(d: Device | undefined, p: Progress) => void} Updater
 * @typedef {Map<string, Updater[]>} Binders
 */

const SPEEDS = [
  ['off', '끔'],
  ['low', '약'],
  ['medium', '중'],
  ['high', '강'],
];

/** @param {string} id */
export function kindOf(id) {
  if (id.startsWith('light')) return 'light';
  if (id.startsWith('heater')) return 'heater';
  if (id.startsWith('fan')) return 'fan';
  return 'switch';
}

/**
 * Words for a command in flight.
 * @param {Progress} p
 * @param {boolean} wasOn
 */
function busyText(p, wasOn) {
  if (p.slow) return '월패드 기다리는 중';
  const w = p.want;
  if (w && w.target !== undefined) return w.target + '°로 바꾸는 중';
  if (w && w.speed) return '바꾸는 중';
  const on = w && w.on !== undefined ? w.on : !wasOn;
  return on ? '켜는 중' : '끄는 중';
}

/** @param {Store} store @param {string} id */
function usable(store, id) {
  const d = store.devices.get(id);
  return d && d.online && store.connected && !store.progress(id).busy ? d : undefined;
}

/** A light or any on/off device. @param {Store} store @param {string} id */
export function toggle(store, id) {
  const n = h('span', { class: 'n' });
  const s = h('span', { class: 's' });
  const el = h('button', {
    class: 'ctl toggle',
    type: 'button',
    onclick: () => {
      const d = usable(store, id);
      if (d) store.command(id, { on: !d.state.on });
    },
  }, h('i', { class: 'dot' }), n, s);
  /** @type {Updater} */
  const update = (d, p) => {
    n.textContent = d ? d.name : id;
    s.textContent = !d ? '없음' : !d.online ? '연결 안 됨' : p.busy ? busyText(p, d.state.on) : d.state.on ? '켜짐' : '꺼짐';
    el.classList.toggle('on', !!d && d.state.on);
    el.classList.toggle('busy', p.busy);
    el.classList.toggle('lost', !d || !d.online);
  };
  return { el, update };
}

/** Heating: power, and a target that steps by 1°. @param {Store} store @param {string} id */
function heater(store, id) {
  /** @type {number | undefined} */
  let draft;
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let timer;
  const s = h('span', { class: 's' });
  const target = h('b', { class: 'target' });
  const power = h('button', {
    class: 'ctl power',
    type: 'button',
    onclick: () => {
      const d = usable(store, id);
      if (d) store.command(id, { on: !d.state.on });
    },
  }, h('span', { class: 'n' }, '난방'), s);
  /** @param {number} delta */
  const step = (delta) => {
    const d = usable(store, id);
    if (!d || !d.state.on) return;
    const min = d.state.min ?? 5;
    const max = d.state.max ?? 40;
    draft = Math.max(min, Math.min(max, (draft ?? d.state.target ?? 20) + delta));
    update(d, store.progress(id));
    clearTimeout(timer);
    // wait for the last tap: the wallpad takes seconds per command
    timer = setTimeout(() => {
      const v = draft;
      draft = undefined;
      const now = store.devices.get(id);
      if (v !== undefined && now && v !== now.state.target) store.command(id, { target: v });
      else if (now) update(now, store.progress(id));
    }, 800);
  };
  const minus = h('button', { class: 'ctl step', type: 'button', 'aria-label': '1도 낮추기', onclick: () => step(-1) }, '−');
  const plus = h('button', { class: 'ctl step', type: 'button', 'aria-label': '1도 올리기', onclick: () => step(1) }, '+');
  const el = h('div', { class: 'heater' }, power, minus, target, plus);
  /** @type {Updater} */
  const update = (d, p) => {
    const on = !!d && d.state.on;
    s.textContent = !d ? '없음' : !d.online ? '연결 안 됨' : p.busy ? busyText(p, on) : on ? '켜짐' : '꺼짐';
    const shown = draft ?? (p.want && p.want.target !== undefined ? p.want.target : d && d.state.target);
    target.textContent = deg(shown);
    target.classList.toggle('draft', draft !== undefined || (!!p.want && p.want.target !== undefined));
    el.classList.toggle('on', on);
    el.classList.toggle('busy', p.busy);
    el.classList.toggle('lost', !d || !d.online);
    minus.toggleAttribute('disabled', !on);
    plus.toggleAttribute('disabled', !on);
  };
  return { el, update };
}

/** Ventilation: off and three speeds. @param {Store} store @param {string} id */
function fan(store, id) {
  /** @type {Map<string, HTMLElement>} */
  const btns = new Map();
  const seg = h('div', { class: 'seg' });
  for (const [v, label] of SPEEDS) {
    const b = h('button', {
      class: 'ctl',
      type: 'button',
      onclick: () => {
        const d = usable(store, id);
        if (!d) return;
        if (v === 'off') { if (d.state.on) store.command(id, { on: false }); }
        else if (!d.state.on || d.state.speed !== v) store.command(id, { speed: v });
      },
    }, label);
    btns.set(v, b);
    seg.append(b);
  }
  const s = h('span', { class: 's' });
  const el = h('div', { class: 'fan' }, h('span', { class: 'n' }, '환기', s), seg);
  /** @type {Updater} */
  const update = (d, p) => {
    const cur = !d ? '' : d.state.on ? d.state.speed || 'low' : 'off';
    const want = p.want ? (p.want.on === false ? 'off' : p.want.speed || '') : '';
    for (const [v, b] of btns) {
      b.classList.toggle('active', v === cur);
      b.classList.toggle('wanted', p.busy && v === want);
    }
    s.textContent = !d ? '' : !d.online ? ' · 연결 안 됨' : p.busy ? ' · ' + busyText(p, d.state.on) : '';
    el.classList.toggle('on', !!d && d.state.on);
    el.classList.toggle('busy', p.busy);
    el.classList.toggle('lost', !d || !d.online);
  };
  return { el, update };
}

/**
 * Builds every room card and returns, per device id, what to call when it changes.
 * @param {HTMLElement} root
 * @param {Store} store
 * @param {import('../store.js').Room[]} rooms
 * @returns {Binders}
 */
export function buildRooms(root, store, rooms) {
  root.replaceChildren();
  /** @type {Binders} */
  const binders = new Map();
  /** @param {string} id @param {Updater} u */
  const bind = (id, u) => binders.set(id, [...(binders.get(id) || []), u]);

  for (const r of rooms) {
    const lights = h('div', { class: 'lights' });
    const rest = h('div', { class: 'rest' });
    const temp = h('span', { class: 'temp' });
    const card = h('article', { class: 'card' }, h('header', {}, h('h2', {}, r.name), temp), lights, rest);
    const lightIds = [];
    let warmth = false;
    for (const id of r.devices) {
      const kind = store.devices.get(id)?.kind ?? kindOf(id);
      if (kind === 'heater') {
        const c = heater(store, id);
        rest.append(c.el);
        bind(id, c.update);
        if (!warmth) {
          warmth = true;
          bind(id, (d) => { temp.textContent = d && d.state.current !== undefined ? '지금 ' + deg(d.state.current) : ''; });
        }
      } else if (kind === 'fan') {
        const c = fan(store, id);
        rest.append(c.el);
        bind(id, c.update);
      } else {
        const c = toggle(store, id);
        lights.append(c.el);
        bind(id, c.update);
        lightIds.push(id);
      }
    }
    if (!lightIds.length) lights.remove();
    if (lightIds.length > 1) lights.classList.add('many');
    for (const id of lightIds) bind(id, () => card.classList.toggle('lit', lightIds.some((x) => store.devices.get(x)?.state.on)));
    root.append(card);
  }
  root.dataset.count = String(rooms.length);
  return binders;
}
