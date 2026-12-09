// @ts-check
// The controls outside the plan: the heating dial and the ventilation speeds
// in the side panel, and the big tiles under it for the things used from
// anywhere in the flat (the feeder, the PC, a light no room claims). Each
// returns its element and an update function called when its device changes.

import { h, deg, holdToAct } from './dom.js';
import { icon } from './icons.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Device} Device
 * @typedef {ReturnType<Store['progress']>} Progress
 * @typedef {(d: Device | undefined, p: Progress) => void} Updater
 * @typedef {{el: HTMLElement, update: Updater}} Control
 */

const HOLD_MS = 1000;
const FEED_COOLDOWN_MS = 60000; // the server ignores a second feed within a minute too
const SPEEDS = [['off', '끔'], ['low', '약'], ['medium', '중'], ['high', '강']];

/** @param {string} id */
export function kindOf(id) {
  if (id.startsWith('light')) return 'light';
  if (id.startsWith('heater')) return 'heater';
  if (id.startsWith('fan')) return 'fan';
  return 'switch';
}

/**
 * Words for a command in flight. While a command is pending the server
 * already shows the asked-for state (sHome, the feeder, the PC), so a command
 * from elsewhere (voice) is read from the state shown.
 * @param {Progress} p @param {boolean} shownOn
 */
export function busyText(p, shownOn) {
  if (p.slow) return '월패드 기다리는 중';
  const w = p.want;
  if (w && w.target !== undefined) return w.target + '°로 바꾸는 중';
  if (w && w.speed) return '바꾸는 중';
  const on = w && w.on !== undefined ? w.on : shownOn;
  return on ? '켜는 중' : '끄는 중';
}

const SPEED = /** @type {Record<string, string>} */ ({ low: '약', medium: '중', high: '강' });
const DAYS_AGO = ['', '어제 ', '그제 '];

/**
 * When the device last changed and who changed it: when "14:20", "어제 21:45"
 * or "12월 7일"; by "화면", "구글홈", "월패드" or empty. Undefined when the
 * server has not seen it change since it started.
 * @param {Device | undefined} d
 * @returns {{when: string, by: string} | undefined}
 */
export function changedText(d) {
  const c = d && d.changed;
  if (!c) return undefined;
  const at = new Date(c.at);
  if (isNaN(at.getTime())) return undefined;
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const day = new Date(at);
  day.setHours(0, 0, 0, 0);
  const ago = Math.round((today.getTime() - day.getTime()) / 864e5);
  const hm = String(at.getHours()).padStart(2, '0') + ':' + String(at.getMinutes()).padStart(2, '0');
  const when = ago >= 0 && ago < DAYS_AGO.length ? DAYS_AGO[ago] + hm : at.getMonth() + 1 + '월 ' + at.getDate() + '일';
  // no command from smartria: for the wallpad's devices that is the wall switch, the wallpad or its app
  const by = c.by === 'screen' ? '화면' : c.by === 'google' ? '구글홈' : /^(light|heater|fan)$/.test(d.kind) ? '월패드' : '';
  return { when, by };
}

/** What a device is doing now, after its name: "켜짐", "23°", "강". @param {Device} d */
export function stateWord(d) {
  if (!d.state.on) return '꺼짐';
  if (d.kind === 'heater') return deg(d.state.target);
  if (d.kind === 'fan') return SPEED[d.state.speed || ''] || '켜짐';
  return '켜짐';
}

/** The device if it can take a command now. @param {Store} store @param {string} id */
export function usable(store, id) {
  const d = store.devices.get(id);
  return d && d.online && store.connected && !store.progress(id).busy ? d : undefined;
}

/** Turns a light (or any on/off device) the other way. @param {Store} store @param {string} id */
export function flip(store, id) {
  const d = usable(store, id);
  if (d) store.command(id, { on: !d.state.on });
}

/** @param {Device | undefined} d @param {Progress} p @param {string} on @param {string} off */
function word(d, p, on, off) {
  if (!d) return '없음';
  if (!d.online) return '연결 안 됨';
  if (p.busy) return busyText(p, d.state.on);
  return d.state.on ? on : off;
}

/** @param {HTMLElement} el @param {Device | undefined} d @param {Progress} p */
function mark(el, d, p) {
  el.classList.toggle('on', !!d && d.state.on);
  el.classList.toggle('busy', p.busy);
  el.classList.toggle('lost', !d || !d.online);
}

/** A switch drawn for a row; the row itself is the button. */
function knob() {
  return h('span', { class: 'switch', 'aria-hidden': 'true' }, h('i'));
}

/** @param {HTMLElement} n @param {HTMLElement} s */
function words(n, s) {
  return h('span', { class: 'txt' }, n, s);
}

/** A tile: one big button with an icon, a name and what it is doing. @param {string} cls @param {string} ic */
function tile(cls, ic) {
  const n = h('span', { class: 'n' });
  const s = h('span', { class: 's' });
  const el = h('button', { class: 'tile ' + cls, type: 'button' }, h('i', { class: 'fill', 'aria-hidden': 'true' }), icon(ic), words(n, s));
  return { el, n, s };
}

/** A light no room claims, or any device that only turns on and off. @param {Store} store @param {string} id @returns {Control} */
export function lightTile(store, id) {
  const { el, n, s } = tile('light', 'lamp');
  el.setAttribute('role', 'switch');
  el.addEventListener('click', () => flip(store, id));
  return {
    el,
    update(d, p) {
      n.textContent = d ? d.name : id;
      s.textContent = word(d, p, '켜짐', '꺼짐');
      el.setAttribute('aria-checked', String(!!d && d.state.on));
      mark(el, d, p);
    },
  };
}

/** Heating: a power switch and a target dial that steps by 1°. @param {Store} store @param {string} id @returns {Control} */
export function heaterBlock(store, id) {
  /** @type {number | undefined} */
  let draft;
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let timer;
  const s = h('span', { class: 's' });
  const power = h('button', { class: 'row power', type: 'button', role: 'switch', onclick: () => flip(store, id) },
    icon('heat'), words(h('span', { class: 'n' }, '바닥 난방'), s), knob());
  const target = h('output', { class: 'target' });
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
  const minus = h('button', { class: 'step', type: 'button', 'aria-label': '1도 낮추기', onclick: () => step(-1) }, '−');
  const plus = h('button', { class: 'step', type: 'button', 'aria-label': '1도 올리기', onclick: () => step(1) }, '+');
  const dial = h('div', { class: 'dial' }, minus, h('div', { class: 'set' }, target, h('span', {}, '맞춘 온도')), plus);
  const el = h('div', { class: 'heater' }, power, dial);
  /** @type {Updater} */
  const update = (d, p) => {
    const on = !!d && d.state.on;
    s.textContent = word(d, p, '켜짐', '꺼짐');
    power.setAttribute('aria-checked', String(on));
    const shown = draft ?? (p.want && p.want.target !== undefined ? p.want.target : d && d.state.target);
    const changing = draft !== undefined || (!!p.want && p.want.target !== undefined);
    // the wallpad reports 5° for a heater that is off; that is not a setting anyone chose
    target.textContent = on || changing ? deg(shown) : '꺼짐';
    target.classList.toggle('off', !on && !changing);
    target.classList.toggle('draft', changing);
    mark(el, d, p);
    mark(power, d, p);
    // − and + do nothing while the heating is off: show them only when they work
    dial.hidden = !on && !changing;
  };
  return { el, update };
}

/** Ventilation: off and three speeds. @param {Store} store @param {string} id @returns {Control} */
export function fanBlock(store, id) {
  /** @type {Map<string, HTMLElement>} */
  const btns = new Map();
  const seg = h('div', { class: 'seg', role: 'group', 'aria-label': '환기 세기' });
  for (const [v, label] of SPEEDS) {
    const b = h('button', {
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
  const el = h('div', { class: 'fan' }, h('p', { class: 'label' }, icon('fan'), words(h('span', { class: 'n' }, '환기'), s)), seg);
  return {
    el,
    update(d, p) {
      const cur = !d ? '' : d.state.on ? d.state.speed || 'low' : 'off';
      const want = p.want ? (p.want.on === false ? 'off' : p.want.speed || '') : '';
      for (const [v, b] of btns) {
        b.setAttribute('aria-pressed', String(v === cur));
        b.classList.toggle('wanted', p.busy && v === want);
      }
      s.textContent = !d ? '' : !d.online ? '연결 안 됨' : p.busy ? busyText(p, d.state.on) : d.state.on ? '돌아가는 중' : '꺼짐';
      mark(el, d, p);
    },
  };
}

/** The feeder: hold the tile for a second, then a minute's rest. @param {Store} store @param {string} id @returns {Control} */
export function feederTile(store, id) {
  const { el, n, s } = tile('feed', 'bowl');
  // the last feed, so nobody feeds twice (on 2026-12-07 three feeds came within 25 minutes)
  const last = h('span', { class: 'w' });
  el.querySelector('.txt')?.append(last);
  const cooling = () => Date.now() - (store.done.get(id) || 0) < FEED_COOLDOWN_MS;
  holdToAct(el, HOLD_MS, () => !!usable(store, id) && !cooling(), () => store.command(id, { on: true }));
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let wake;
  /** @type {Updater} */
  const update = (d, p) => {
    n.textContent = d ? d.name : id;
    const cool = cooling();
    s.textContent = !d ? '없음' : !d.online ? '연결 안 됨' : p.busy ? '급식 중' : cool ? '방금 줬어요' : '1초 누르면 밥';
    const c = changedText(d);
    last.textContent = c ? '마지막 급식 ' + c.when + (c.by ? ' (' + c.by + ')' : '') : '';
    last.hidden = !c;
    mark(el, d, p);
    el.classList.toggle('cool', cool);
    clearTimeout(wake);
    if (cool) wake = setTimeout(() => update(store.devices.get(id), store.progress(id)), FEED_COOLDOWN_MS);
  };
  return { el, update };
}

/** The PC can be woken but not shut down. @param {Store} store @param {string} id @returns {Control} */
export function wakeTile(store, id) {
  const { el, n, s } = tile('wake', 'monitor');
  el.addEventListener('click', () => {
    const d = usable(store, id);
    if (d && !d.state.on) store.command(id, { on: true });
  });
  return {
    el,
    update(d, p) {
      n.textContent = d ? d.name : id;
      s.textContent = !d ? '없음' : !d.online ? '연결 안 됨' : p.busy ? '켜는 중' : d.state.on ? '켜져 있음' : '눌러서 켜기';
      mark(el, d, p);
    },
  };
}

/** Picks the control for a device in the panel or the tiles. @param {Store} store @param {string} id @returns {Control} */
export function controlFor(store, id) {
  const kind = store.devices.get(id)?.kind ?? kindOf(id);
  if (id.startsWith('feeder')) return feederTile(store, id);
  if (kind === 'heater') return heaterBlock(store, id);
  if (kind === 'fan') return fanBlock(store, id);
  if (id === 'pc') return wakeTile(store, id);
  return lightTile(store, id);
}
