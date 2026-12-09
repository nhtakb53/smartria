// @ts-check
// The idle screen (2026-12-09 "대기화면은 사진이랑 시계가 메인이되고
// 넘어갈수있게", "3명있는거", "시계랑 날짜좀 크게", "1분으로"): after a minute with no
// touch, a picture fills the screen with a big clock and the date over it.
// With several pictures they change on their own every 30 seconds, and a
// swipe left or right turns to the next or the last one; a tap goes back to
// the buttons, and that tap presses nothing.
//
// A picture with a plain left side (the family picture, now on a dark ground:
// 12-09 "빛감지는 잘되는데 밝은 배경이라 눈부셔", "원래 시계떠잇던것도 어두운
// 배경이야") gets the big clock standing free there; on a busy photo it sits
// on a charcoal card. A plain light side (the old cream picture) takes dark ink.
//
// Photos (1024x600) come from the server's settings folder by token
// (/api/photos), like the pictures on the buttons. Without photos the idle
// screen is the clock alone. Only a landscape screen (the Hub, a PC) goes
// idle; a phone in the hand does not. ?idle=1 shows it at once, ?idle=0 never.

import { hm } from './dom.js';

const IDLE_MS = 60 * 1000;
const EVERY_MS = 30 * 1000;
const SWIPE_PX = 60;
const DAYS = ['일', '월', '화', '수', '목', '금', '토'];

/**
 * @param {HTMLElement} root  the #idle element
 * @param {string} token
 * @param {string | null} forced  the ?idle= value
 */
export function startIdle(root, token, forced) {
  const imgs = /** @type {HTMLImageElement[]} */ ([...root.querySelectorAll('.photo')]);
  const time = /** @type {HTMLElement} */ (root.querySelector('.idle-time'));
  const date = /** @type {HTMLElement} */ (root.querySelector('.idle-date'));
  /** @type {string[] | null} */
  let names = null;
  let at = -1;
  let front = 0;
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let idleTimer;
  /** @type {ReturnType<typeof setInterval> | undefined} */
  let turnTimer;
  /** @type {ReturnType<typeof setInterval> | undefined} */
  let clockTimer;
  /** @type {Map<string, Promise<string>>} photo name → object URL */
  const cache = new Map();

  const get = (/** @type {string} */ path) => fetch(path, { headers: { Authorization: 'Bearer ' + token } });

  async function list() {
    if (names) return names;
    try {
      const r = await get('/api/photos');
      const all = r.ok ? (await r.json()).photos || [] : [];
      // a different order every time the screen starts
      for (let i = all.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [all[i], all[j]] = [all[j], all[i]];
      }
      names = all;
    } catch (e) {
      names = []; // the clock alone; try again on the next start
      setTimeout(() => { names = null; }, 60000);
    }
    return /** @type {string[]} */ (names);
  }

  /** @param {string} name */
  function load(name) {
    let p = cache.get(name);
    if (!p) {
      p = get('/api/photos/' + encodeURIComponent(name))
        .then((r) => (r.ok ? r.blob() : Promise.reject(new Error('HTTP ' + r.status))))
        .then((b) => URL.createObjectURL(b));
      p.catch(() => cache.delete(name));
      cache.set(name, p);
    }
    return p;
  }

  /** Keeps only the photos around the one shown, so memory stays small. @param {string[]} keep */
  function trim(keep) {
    for (const [name, p] of cache) {
      if (!keep.includes(name)) {
        cache.delete(name);
        p.then((u) => setTimeout(() => URL.revokeObjectURL(u), 2000)).catch(() => {});
      }
    }
  }

  /** Shows the photo step places on from the one shown (1 next, -1 last). @param {number} step */
  async function turn(step) {
    const all = await list();
    if (!all.length) return;
    at = (at + step + all.length) % all.length;
    const name = all[at];
    try {
      const url = await load(name);
      const next = imgs[1 - front];
      next.src = url;
      await next.decode().catch(() => {});
      const g = ground(next);
      root.classList.toggle('plain', g.plain);
      root.classList.toggle('light', g.light);
      next.classList.add('shown');
      imgs[front].classList.remove('shown');
      front = 1 - front;
    } catch (e) { /* skip a photo that does not come */ }
    const after = all[(at + 1) % all.length];
    const before = all[(at - 1 + all.length) % all.length];
    trim([name, after, before]);
    load(after).catch(() => {}); // ready for the next turn
  }

  /**
   * The left part of the picture, under the clock: plain (one colour) or not,
   * light or dark. @param {HTMLImageElement} img
   */
  function ground(img) {
    try {
      const c = document.createElement('canvas');
      c.width = 32;
      c.height = 19;
      const g = /** @type {CanvasRenderingContext2D} */ (c.getContext('2d'));
      g.drawImage(img, 0, 0, 32, 19);
      const d = g.getImageData(0, 0, 13, 19).data;
      let sum = 0;
      let sq = 0;
      const n = d.length / 4;
      for (let i = 0; i < d.length; i += 4) {
        const y = 0.2126 * d[i] + 0.7152 * d[i + 1] + 0.0722 * d[i + 2];
        sum += y;
        sq += y * y;
      }
      const mean = sum / n;
      return { plain: sq / n - mean * mean < 150, light: mean > 170 };
    } catch (e) {
      return { plain: false, light: false };
    }
  }

  function clock() {
    const now = new Date();
    time.textContent = hm(now);
    date.textContent = now.getMonth() + 1 + '월 ' + now.getDate() + '일 ' + DAYS[now.getDay()] + '요일';
  }

  function show() {
    if (!root.hidden) return;
    clock();
    root.hidden = false;
    document.body.classList.add('idling');
    turn(1);
    clearInterval(turnTimer);
    turnTimer = setInterval(() => turn(1), EVERY_MS);
    clearInterval(clockTimer);
    clockTimer = setInterval(clock, 5000);
  }

  function hide() {
    root.hidden = true;
    document.body.classList.remove('idling');
    clearInterval(turnTimer);
    clearInterval(clockTimer);
    awake();
  }

  function awake() {
    clearTimeout(idleTimer);
    if (forced === '0') return;
    if (innerWidth <= innerHeight && forced !== '1') return; // a phone in the hand
    idleTimer = setTimeout(show, IDLE_MS);
  }

  // on the idle screen: a swipe turns the photos, a tap goes back; neither reaches the buttons below
  /** @type {{x: number, y: number} | null} */
  let down = null;
  root.addEventListener('pointerdown', (e) => {
    e.preventDefault();
    down = { x: e.clientX, y: e.clientY };
  });
  root.addEventListener('pointerup', (e) => {
    e.preventDefault();
    if (!down) return;
    const dx = e.clientX - down.x;
    const dy = e.clientY - down.y;
    down = null;
    if (Math.abs(dx) > SWIPE_PX && Math.abs(dx) > Math.abs(dy)) {
      turn(dx < 0 ? 1 : -1);
      clearInterval(turnTimer);
      turnTimer = setInterval(() => turn(1), EVERY_MS); // a full 30 s for the photo just chosen
    } else {
      hide();
    }
  });
  root.addEventListener('pointercancel', () => { down = null; });
  root.addEventListener('click', (e) => e.stopPropagation());
  root.addEventListener('contextmenu', (e) => e.preventDefault());
  // any touch on the buttons starts the minute again
  document.addEventListener('pointerdown', () => { if (root.hidden) awake(); }, true);
  addEventListener('resize', awake);

  if (forced === '1') show();
  else awake();
}
