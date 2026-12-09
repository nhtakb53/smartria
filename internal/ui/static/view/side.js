// @ts-check
// The right-hand column: the family picture with the feed button under it,
// then rooms that have nothing to press yet (the dining room's washer and
// dryer, still to be connected).

import { h, icon } from './dom.js';
import { usable, changedText, mark } from './controls.js';
import { art, showArt } from './art.js';
import { label, bind } from './rooms.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('./controls.js').Updater} Updater
 */

const REST_MS = 60000; // the server ignores a second feed within a minute too

/**
 * The feeder: one tap feeds (Codex 12-09 "밥주기도 그냥 누르기로 가자"), then a
 * minute's rest, and the last feed stays under the words so nobody feeds
 * twice (on the evening of 12-07 three feeds went out within 25 minutes).
 * @param {Store} store @param {string} id @param {boolean} portrait
 */
function feederCard(store, id, portrait) {
  const photo = /** @type {HTMLImageElement} */ (h('img', { alt: '가족 그림' }));
  const frame = h('div', { class: 'portrait' }, photo);
  const pic = /** @type {HTMLImageElement} */ (h('img', { class: 'feed-art', alt: '' }));
  const ic = icon('bowl');
  const words = h('span', { 'aria-live': 'polite' });
  const last = h('small', { class: 'last' });
  const restAt = () => {
    const d = store.devices.get(id);
    const at = d && d.changed ? Date.parse(d.changed.at) : 0;
    return Math.max(store.done.get(id) || 0, at || 0);
  };
  const resting = () => Date.now() - restAt() < REST_MS;
  const btn = /** @type {HTMLButtonElement} */ (h('button', {
    class: 'feed-action',
    type: 'button',
    onclick: () => {
      if (usable(store, id) && !resting()) store.command(id, { on: true });
    },
  }, pic, ic, h('span', { class: 'feed-words' }, words, last)));
  const el = h('section', { class: 'card feeder', 'aria-label': '급식' }, portrait ? frame : null, btn);
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let wake;
  /** @type {Updater} */
  const update = (d, p) => {
    const rest = resting();
    words.textContent = !d ? '없음' : !d.online ? '연결 안 됨' : p.busy ? '급식 중' : rest ? '방금 줬어요' : label(store, id);
    const c = changedText(d);
    last.textContent = c ? '마지막 ' + c.when + (c.by ? ' (' + c.by + ')' : '') : '';
    last.hidden = !c;
    btn.disabled = !d || !d.online || p.busy || rest;
    btn.classList.toggle('fed', rest && !p.busy);
    showArt(pic, ic, rest && !p.busy && art('fed') ? 'fed' : 'feed');
    if (portrait) showArt(photo, null, 'family');
    frame.hidden = !portrait || !art('family');
    el.classList.toggle('no-portrait', frame.hidden);
    mark(el, d, { ...p, busy: false });
    clearTimeout(wake);
    if (rest) wake = setTimeout(() => update(store.devices.get(id), store.progress(id)), REST_MS - (Date.now() - restAt()) + 50);
  };
  return { el, update };
}

/** A room with nothing to press yet: its planned devices, each "연결 전". @param {Room} room */
function sideRoom(room) {
  const names = /** @type {Record<string, string>} */ ({ washer: '세탁기', dryer: '건조기' });
  const list = h('dl', { class: 'laundry' }, ...(room.planned || []).map((p) => h('div', {},
    h('dt', {}, icon(p.kind === 'dryer' ? 'dryer' : 'washer'), p.name || names[p.kind] || p.kind),
    h('dd', { class: 'soon' }, '연결 전'))));
  return h('section', { class: 'card dining', 'aria-labelledby': 'side-' + room.id }, h('h2', { id: 'side-' + room.id }, room.name), list);
}

/**
 * @param {HTMLElement} root @param {Store} store
 * @param {import('./rooms.js').Layout} layout
 * @returns {{binders: Map<string, Updater[]>, arts: (() => void)[]}}
 */
export function buildSide(root, store, layout) {
  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  const cards = layout.feeders.map((id, i) => {
    const c = feederCard(store, id, i === 0); // the picture once, over the first feeder
    bind(binders, id, c.update);
    return c.el;
  });
  cards.push(...layout.side.map(sideRoom));
  root.replaceChildren(...cards);
  root.hidden = !cards.length;
  root.classList.toggle('alone', cards.length === 1);
  document.body.classList.toggle('no-side', !cards.length);
  return { binders, arts: [] };
}
