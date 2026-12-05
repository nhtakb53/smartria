// @ts-check
// The column of things used every day. The feeder needs a long press: a test
// on 2026-12-03 sent out 20 portions in 8 minutes (docs/dashboard.md 5절).

import { h, holdToAct } from './dom.js';
import { isFeeder } from '../store.js';
import { toggle } from './room.js';

const HOLD_MS = 1000;
const FEED_COOLDOWN_MS = 60000; // the server ignores a second feed within a minute too

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('./room.js').Binders} Binders
 * @typedef {import('./room.js').Updater} Updater
 */

/** @param {Store} store @param {string} id */
function feeder(store, id) {
  const n = h('span', { class: 'n' });
  const s = h('span', { class: 's' });
  const el = h('button', { class: 'fav feeder', type: 'button' }, h('i', { class: 'fill' }), n, s);
  const cooling = () => Date.now() - (store.done.get(id) || 0) < FEED_COOLDOWN_MS;
  holdToAct(el, HOLD_MS, () => {
    const d = store.devices.get(id);
    return !!d && d.online && store.connected && !store.progress(id).busy && !cooling();
  }, () => store.command(id, { on: true }));
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let wake;
  /** @type {Updater} */
  const update = (d, p) => {
    n.textContent = d ? d.name : id;
    const cool = cooling();
    s.textContent = !d ? '없음' : !d.online ? '연결 안 됨' : p.busy ? '급식 중' : cool ? '방금 급식함' : '길게 눌러 급식';
    el.classList.toggle('busy', p.busy);
    el.classList.toggle('lost', !d || !d.online);
    el.classList.toggle('cool', cool);
    clearTimeout(wake);
    if (cool) wake = setTimeout(() => update(store.devices.get(id), store.progress(id)), FEED_COOLDOWN_MS);
  };
  return { el, update };
}

/** The PC can be woken but not shut down. @param {Store} store @param {string} id */
function waker(store, id) {
  const n = h('span', { class: 'n' });
  const s = h('span', { class: 's' });
  const el = h('button', {
    class: 'fav',
    type: 'button',
    onclick: () => {
      const d = store.devices.get(id);
      if (d && d.online && store.connected && !d.state.on && !store.progress(id).busy) store.command(id, { on: true });
    },
  }, n, s);
  /** @type {Updater} */
  const update = (d, p) => {
    n.textContent = d ? d.name : id;
    s.textContent = !d ? '없음' : !d.online ? '연결 안 됨' : p.busy ? '켜는 중' : d.state.on ? '켜져 있음' : '눌러서 켜기';
    el.classList.toggle('on', !!d && d.state.on);
    el.classList.toggle('busy', p.busy);
    el.classList.toggle('lost', !d || !d.online);
  };
  return { el, update };
}

/**
 * @param {HTMLElement} root
 * @param {Store} store
 * @param {string[]} ids
 * @returns {Binders}
 */
export function buildFavorites(root, store, ids) {
  root.replaceChildren();
  /** @type {Binders} */
  const binders = new Map();
  for (const id of ids) {
    const d = store.devices.get(id);
    let c;
    if (isFeeder({ id })) c = feeder(store, id);
    else if (id === 'pc' || (d && d.kind === 'switch')) c = waker(store, id);
    else {
      c = toggle(store, id);
      c.el.classList.add('fav');
    }
    root.append(c.el);
    binders.set(id, [c.update]);
  }
  root.hidden = ids.length === 0;
  return binders;
}
