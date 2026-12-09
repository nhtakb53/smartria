// @ts-check
// A fan as one row: 끔·2단·3단 and an off timer (30분·1시간·2시간).
// 1단 is left out: it is hardly ever used (Codex 12-09 "거의 2단 3단으로 킴
// 1단은 안킴"); a fan set to 1단 elsewhere shows "지금 1단". sHome flow
// rate 3 is 1단 (약), 2 is 2단, 1 is 3단 (강): device speeds low, medium, high.
//
// Titled just "환기" (12-09 사용자 "저거 환기 그냥 환기 로 해주고"); the
// device keeps its name for voice. A command on its way spins on the asked-for
// button, with no words: the wallpad takes 7 to 12 seconds and a line of text
// coming and going moved the buttons ("ui 왓다갓다 거리자나"). The notes
// ("지금 1단", "연결 안 됨") sit beside the title, in a column of fixed width.
//
// The wallpad has no fan timer, so the server keeps one (device.SetTimer) and
// sends "off" when the time comes. A timer on a fan that is off starts it at
// 2단. Pressing the chosen time again removes the timer; "끔" removes it too.

import { h, hm } from './dom.js';
import { usable, mark } from './controls.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('./controls.js').Updater} Updater
 */

const SPEEDS = [['off', '끔'], ['medium', '2단'], ['high', '3단']];
const MINUTES = [[30, '30분'], [60, '1시간'], [120, '2시간']];
const START = 'medium'; // the usual speed

/** @param {Store} store @param {string} id @returns {{el: HTMLElement, update: Updater}} */
export function ventCard(store, id) {
  const title = h('h2', { id: 'vent-' + id }, '환기');
  /** @type {Map<string, HTMLElement>} */
  const speeds = new Map();
  const seg = h('div', { class: 'segments', role: 'group', 'aria-label': '환기 세기' });
  for (const [v, word] of SPEEDS) {
    const b = h('button', {
      type: 'button',
      onclick: () => {
        const d = usable(store, id);
        if (!d) return;
        if (v === 'off') { if (d.state.on) store.command(id, { on: false }); }
        else if (!d.state.on || d.state.speed !== v) store.command(id, { speed: v });
      },
    }, word);
    speeds.set(v, b);
    seg.append(b);
  }
  const note = h('span', { class: 'external-speed' });
  const state = h('span', { class: 'timer-state', 'aria-live': 'polite' });
  /** @type {Map<number, HTMLElement>} */
  const timers = new Map();
  const tseg = h('div', { class: 'timer-buttons', role: 'group', 'aria-label': '환기 타이머: 이 시간 뒤에 끔' });
  for (const [m, word] of MINUTES) {
    const b = h('button', {
      type: 'button',
      onclick: () => {
        const d = store.devices.get(id);
        if (!d || !d.online || !store.connected) return;
        const same = !!d.timer && d.timer.minutes === m;
        store.timer(id, same ? 0 : Number(m), same ? '' : START);
      },
    }, String(word));
    timers.set(Number(m), b);
    tseg.append(b);
  }
  const el = h('section', { class: 'card vent', 'aria-labelledby': 'vent-' + id },
    h('div', { class: 'vent-head' }, title, note), seg, h('div', { class: 'vent-timer' }, state, tseg));

  /** @type {Updater} */
  const update = (d, p) => {
    const cur = !d ? '' : d.state.on ? d.state.speed || 'low' : 'off';
    // while pending, the server already shows the asked-for speed
    const want = p.want ? (p.want.on === false ? 'off' : p.want.speed || '') : p.busy ? cur : '';
    for (const [v, b] of speeds) {
      b.setAttribute('aria-pressed', String(v === cur && !p.busy));
      b.classList.toggle('wanted', p.busy && v === want);
      b.setAttribute('aria-busy', String(p.busy && v === want));
      b.toggleAttribute('disabled', !d || !d.online);
    }
    note.textContent = !d ? '' : !d.online ? '연결 안 됨' : cur === 'low' && !p.busy ? '지금 1단' : '';
    note.hidden = !note.textContent;
    const t = d && d.timer;
    const until = t ? new Date(t.until) : null;
    state.textContent = until && !isNaN(until.getTime()) ? hm(until) + '에 꺼짐' : '타이머';
    state.classList.toggle('set', !!t);
    for (const [m, b] of timers) {
      b.setAttribute('aria-pressed', String(!!t && t.minutes === m));
      b.toggleAttribute('disabled', !d || !d.online);
    }
    mark(el, d, { ...p, busy: false }); // the card dims when lost; the buttons show waiting
  };
  return { el, update };
}
