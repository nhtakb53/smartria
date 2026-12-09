// @ts-check
// What every control shares: which kind a device is, whether it can take a
// command now, and the words for a command on its way or a past change.

import { hm } from './dom.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Device} Device
 * @typedef {ReturnType<Store['progress']>} Progress
 * @typedef {(d: Device | undefined, p: Progress) => void} Updater
 */

/** @param {string} id */
export function kindOf(id) {
  if (id.startsWith('light')) return 'light';
  if (id.startsWith('heater')) return 'heater';
  if (id.startsWith('fan')) return 'fan';
  if (id.startsWith('feeder')) return 'feeder';
  return 'switch';
}

/** The device's kind, from the server or else from its id. @param {Store} store @param {string} id */
export function kind(store, id) {
  if (id.startsWith('feeder')) return 'feeder';
  return store.devices.get(id)?.kind ?? kindOf(id);
}

/**
 * Words for an on/off command in flight. While a command is pending the
 * server already shows the asked-for state (sHome, the feeder), so a command
 * from elsewhere (voice) is read from the state shown.
 * @param {Progress} p @param {boolean} shownOn
 */
export function waitWord(p, shownOn) {
  if (p.slow) return '기다리는 중'; // the wallpad takes 7 to 12 seconds, now and then more
  const on = p.want && p.want.on !== undefined ? p.want.on : shownOn;
  return on ? '켜는 중' : '끄는 중';
}

const DAYS_AGO = ['', '어제 ', '그제 '];

/**
 * When the device last changed and who changed it: when "14:20", "어제 21:45"
 * or "12월 7일"; by "화면", "구글홈", "타이머", "월패드" or empty. Undefined
 * when the server has not seen it change since it started.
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
  const when = ago >= 0 && ago < DAYS_AGO.length ? DAYS_AGO[ago] + hm(at) : at.getMonth() + 1 + '월 ' + at.getDate() + '일';
  // no command from smartria: for the wallpad's devices that is the wall switch, the wallpad or its app
  const by = c.by === 'screen' ? '화면' : c.by === 'google' ? '구글홈' : c.by === 'timer' ? '타이머'
    : /^(light|heater|fan)$/.test(d.kind) ? '월패드' : '';
  return { when, by };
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

/** Marks a control: waiting on a command, or out of reach. @param {Element} el @param {Device | undefined} d @param {Progress} p */
export function mark(el, d, p) {
  el.classList.toggle('busy', p.busy);
  el.classList.toggle('lost', !d || !d.online);
}
