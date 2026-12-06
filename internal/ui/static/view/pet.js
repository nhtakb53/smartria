// @ts-check
// The dog. It lies in its room on the plan and on top of the clock on the
// idle screen. What it does follows the home, so it shows state rather than
// decorating:
//   eats    while its feeder runs and for a minute after,
//   sleeps  when its room is dark, or at night,
//   lies    with its head up otherwise.
// Pressing it wakes it for a moment, wags the tail and points at the feeder.
// Nothing moves for long: a sleeping dog is still, so the Hub draws nothing
// all night.

import { h } from './dom.js';
import { kindOf } from './controls.js';
import { isFeeder } from '../store.js';

/**
 * @typedef {import('../store.js').Store} Store
 * @typedef {import('../store.js').Room} Room
 * @typedef {import('../store.js').Pet} Pet
 * @typedef {import('./controls.js').Updater} Updater
 */

const NS = 'http://www.w3.org/2000/svg';
const EAT_MS = 60000; // as long as the feeder row says "방금 줬어요"
const HAPPY_MS = 1800;

// Facing left, lying down, floor at y 50. Back to front: tail, far foreleg,
// body, near foreleg, head (pivots at the neck), bowl, then the marks.
const ART = `
<g class="tail"><path class="o" d="M81 37C87 34 90 28 88 22"/><path class="f" d="M81 37C87 34 90 28 88 22"/></g>
<path class="coat2" d="M34 47H21a3.5 3.5 0 0 1 0-7H32"/>
<path class="coat" d="M34 50C27 50 26 38 33 33C42 27 64 26 74 30C83 33 86 44 80 50Z"/>
<path class="line" d="M63 50C61 43 66 38 72 39"/>
<path class="coat" d="M38 50H16a3.5 3.5 0 0 1 0-7H31"/>
<path class="line" d="M16.5 46.5v3"/>
<g class="head">
<path class="coat" d="M22 19C25 14 34 13 38 17C42 21 41 30 36 33C33 35 27 35 24 34L18 34C14 34 12 31.5 12 29C12 26 14 24 17 24L20 24C21 24 21 21 22 19Z"/>
<path class="coat2" d="M30 15.5C35 13.5 40 16 39.5 23C39 29 36 32 33.5 31C31 30 30.5 26 30.5 22C30.5 19 29.5 17 30 15.5Z"/>
<ellipse class="ink" cx="13.2" cy="26.4" rx="2" ry="1.6"/>
<circle class="ink open" cx="24.5" cy="22.5" r="1.5"/>
<path class="line shut" d="M22.6 23q1.9 1.3 3.8 0"/>
<path class="line" d="M14.5 31.2q2.5 1.3 5 0"/>
</g>
<g class="bowl"><circle cx="8.5" cy="40.3" r="1.7"/><circle cx="12.5" cy="39.4" r="1.7"/><circle cx="16.5" cy="40.3" r="1.7"/><path class="dish" d="M3 41.5H23C23 46.5 19.5 50 13 50S3 46.5 3 41.5Z"/></g>
<g class="zz"><text x="41" y="17">z</text><text x="47" y="10">z</text></g>
<path class="heart" d="M47 13c-1.4-2.6-5.2-1.8-5.2.9 0 2.4 5.2 5.4 5.2 5.4s5.2-3 5.2-5.4c0-2.7-3.8-3.5-5.2-.9z"/>
`;

function art() {
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 2 94 50');
  svg.setAttribute('aria-hidden', 'true');
  svg.innerHTML = ART;
  return svg;
}

/** Briefly marks the feeder rows, so a press on the dog says where its food is. */
function nudgeFeeder() {
  for (const f of document.querySelectorAll('.row.feed')) {
    f.classList.add('nudge');
    setTimeout(() => f.classList.remove('nudge'), HAPPY_MS);
  }
}

/**
 * One dog on the screen.
 * @param {Store} store
 * @param {Pet} pet
 * @param {Room | undefined} room  where it lies; when its lights go out, it sleeps
 * @param {() => boolean} night
 * @param {boolean} press  false: a picture only (idle screen, small plan)
 * @returns {{el: HTMLElement, binders: Map<string, Updater[]>}}
 */
export function buildPet(store, pet, room, night, press) {
  const feeder = pet.feeder || [...store.devices.keys()].find((id) => isFeeder({ id })) || '';
  const lights = room ? room.devices.filter((id) => (store.devices.get(id)?.kind ?? kindOf(id)) === 'light') : [];
  const el = press
    ? h('button', { class: 'pet', type: 'button' }, art())
    : h('span', { class: 'pet', role: 'img' }, art());
  if (pet.coat) el.style.setProperty('--coat', pet.coat);
  if (pet.ear) el.style.setProperty('--coat-2', pet.ear);

  let happyUntil = 0;
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let later;
  const update = () => {
    const now = Date.now();
    const fedAt = (feeder && store.done.get(feeder)) || 0;
    const eating = (!!feeder && store.progress(feeder).busy) || now - fedAt < EAT_MS;
    const happy = now < happyUntil;
    const dark = lights.length > 0 && lights.every((id) => !store.devices.get(id)?.state.on);
    const asleep = !eating && !happy && (dark || night());
    el.classList.toggle('eat', eating);
    el.classList.toggle('sleep', asleep);
    el.classList.toggle('happy', happy);
    el.setAttribute('aria-label', pet.name + ', ' + (eating ? '밥 먹는 중' : asleep ? '자는 중' : '쉬는 중'));
    // come back when the meal or the wag is over
    clearTimeout(later);
    const next = [fedAt + EAT_MS, happyUntil].filter((t) => t > now);
    if (next.length) later = setTimeout(update, Math.min(...next) - now + 20);
  };
  if (press) {
    el.addEventListener('click', () => {
      happyUntil = Date.now() + HAPPY_MS;
      update();
      nudgeFeeder();
    });
  }

  /** @type {Map<string, Updater[]>} */
  const binders = new Map();
  for (const id of [...lights, feeder]) if (id) binders.set(id, [update]);
  update();
  return { el, binders };
}
