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

// Drawn after the dog in the family photos: cream coat with a tan back and
// forehead, ginger upright ears, pink-brown nose, a plume tail. Facing left,
// lying down, floor at y 52. Back to front: tail, far foreleg, body, hind
// leg, near foreleg, neck, head (ears turn back in sleep), bowl, marks.
// Sleeping and eating hide the neck and move the head: onto the paws, or
// into the bowl.
const ART = `
<g class="tail"><path class="coat" d="M82.5 41.5C90 40 96.5 33.5 95.8 24.5C95.4 19.2 92 16.6 88.2 18.2C90.6 22.2 90.4 27.6 86.6 31.6C84.8 33.6 82.8 35 80.8 36Z"/></g>
<path class="far" d="M36 49.5H15a2.4 2.4 0 0 1 0-4.8H33"/>
<path class="coat" d="M31 52C27.5 50 26.5 42 29.5 36.5C33 31 42 29.5 50 30C60 30.5 72 29.5 81 32C89 34.5 92 44 88.5 52Z"/>
<path class="shade" d="M47 30.1C58 30.4 71 29.4 81 32C85.4 33.4 88.2 35.6 89.6 38.4C82 35.4 66 34.6 50 33.8C47 33.6 45.5 31.5 47 30.1Z"/>
<path class="line" d="M70 52C67.5 45 70 38.5 79 38"/>
<path class="coat" d="M73 52H61.5a2.3 2.3 0 0 1 0-4.6H68.5"/>
<path class="coat" d="M38 52H11.5a2.6 2.6 0 0 1 0-5.2H28"/>
<path class="line" d="M13.8 48.4v2.2"/>
<g class="neck"><path class="fill" d="M29.4 37C26.6 33.6 25.4 29.4 25.8 25L38.6 18.5C41 23.5 44 27.8 49 30.6L44 40H32Z"/><path class="line" d="M29.4 37C26.6 33.6 25.4 29.4 25.8 25M38.6 18.5C41 23.5 44 27.8 49 30.6"/></g>
<g class="head">
<g class="ear-f"><path class="ear far-ear" d="M22.8 12.8C22.6 8.8 23.2 5 24.4 2.6C24.9 1.7 25.9 1.6 26.5 2.4C28 4.6 29.2 7.4 29.6 10Z"/></g>
<g class="ear-n"><path class="ear" d="M28.6 11C29.6 7 31.4 3 33.4 0.8C34.2 0 35.2 0.2 35.6 1.2C37.2 4.6 38.4 9 38.4 13.2C35.4 11.6 31.8 10.8 28.6 11Z"/><path class="ear-in" d="M31.8 10.3C32.6 7.6 33.5 5.2 34.5 3.8C35.4 6.2 36 8.6 36.2 10.9C34.8 10.5 33.3 10.3 31.8 10.3Z"/></g>
<path class="coat" d="M14 17C16.5 16.2 18.8 15.6 20.5 14.8C22 11.4 24.8 9.6 28.4 9.4C33 9.2 37 11 38.4 14.6C39.4 17.2 39.3 20.4 37.6 22.6C35.4 25.2 30.4 26 26 25.6L17.5 24.6C14.4 24.2 12 22.6 11.8 20.6C11.7 18.8 12.6 17.6 14 17Z"/>
<path class="shade" d="M20.7 14.6C22.4 11.3 25.2 9.8 28.4 9.6C28.8 12.6 25.8 14.8 20.7 14.6Z"/>
<g class="open"><path class="ink" d="M20.6 17.2C21.5 15.6 23.5 15.2 24.9 16.2C24 17.8 21.8 18.1 20.6 17.2Z"/><circle class="glint" cx="23.3" cy="16.3" r=".45"/></g>
<path class="line shut" d="M20.5 16.9q2.1 1.5 4.3 0"/>
<ellipse class="nose" cx="13.2" cy="18.6" rx="2" ry="1.6"/>
<path class="line" d="M13.4 22C15.6 22.9 18.6 23 21 22.4"/>
</g>
<g class="bowl"><circle cx="6.5" cy="42.3" r="1.7"/><circle cx="10.5" cy="41.4" r="1.7"/><circle cx="14.5" cy="42.3" r="1.7"/><path class="dish" d="M2 43.5H20C20 48.5 16.8 52 11 52S2 48.5 2 43.5Z"/></g>
<g class="zz"><text x="44" y="24">z</text><text x="50" y="17">z</text></g>
<path class="heart" d="M46 10c-1.4-2.6-5.2-1.8-5.2.9 0 2.4 5.2 5.4 5.2 5.4s5.2-3 5.2-5.4c0-2.7-3.8-3.5-5.2-.9z"/>
`;

function art() {
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 -5 102 58');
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
  if (pet.ear) el.style.setProperty('--ear', pet.ear);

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
