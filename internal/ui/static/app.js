// @ts-check
// Starts the screen: token, data, layout, banners, night dimming, and the
// zoom that shows the Nest Hub's screen on a bigger window.
//
// Address: /ui/#t=<token> the first time; the token is then kept in this
// browser and dropped from the address bar. ?night=1 or ?night=0 forces the
// night dimming on or off.
//
// The look follows private/dashboard-concept/DESIGN.md (2026-12-09): no
// clock, no title, no "connected" words; only trouble is announced.

import { Store } from './store.js';
import { layoutOf, buildRooms } from './view/rooms.js';
import { buildSide } from './view/side.js';
import { loadArt } from './view/art.js';
import { hm } from './view/dom.js';
import { startCast } from './cast.js';

const params = new URLSearchParams(location.search);
const $ = (/** @type {string} */ id) => /** @type {HTMLElement} */ (document.getElementById(id));

function token() {
  const m = /[#&]t=([^&]+)/.exec(location.hash);
  if (m) {
    const t = decodeURIComponent(m[1]);
    try { localStorage.setItem('smartria.token', t); } catch (e) { /* private mode */ }
    history.replaceState(null, '', location.pathname + location.search);
    return t;
  }
  try { return localStorage.getItem('smartria.token') || ''; } catch (e) { return ''; }
}

const store = new Store(token());
// a new #t=… on an open page: start over with it
addEventListener('hashchange', () => { if (/[#&]t=/.test(location.hash)) location.reload(); });

// ---- layout -----------------------------------------------------------------

/** @typedef {import('./view/controls.js').Updater} Updater */

/** @type {Map<string, Updater[]>} everything drawn for a device id */
let binders = new Map();
/** @type {(() => void)[]} pictures to put in once they arrive */
let arts = [];
let layoutKey = '';

function relayout() {
  const layout = layoutOf(store);
  const key = JSON.stringify([layout, store.home && store.home.labels]);
  if (key === layoutKey) return false;
  layoutKey = key;
  const rooms = buildRooms($('rooms'), store, layout);
  const side = buildSide($('side'), store, layout);
  binders = new Map(rooms.binders);
  for (const [id, us] of side.binders) binders.set(id, [...(binders.get(id) || []), ...us]);
  arts = [...rooms.arts, ...side.arts];
  return true;
}

// ---- drawing, batched per frame ---------------------------------------------

/** @type {Set<string>} */
let dirty = new Set();
let all = true;
let queued = false;

/** @param {string[] | null} ids  null: everything */
function schedule(ids) {
  if (ids === null) all = true;
  else for (const id of ids) dirty.add(id);
  if (!queued) {
    queued = true;
    requestAnimationFrame(draw);
  }
}

function draw() {
  queued = false;
  if (relayout()) all = true;
  const ids = all ? [...binders.keys()] : [...dirty];
  if (all) for (const show of arts) show();
  all = false;
  dirty = new Set();
  for (const id of ids) {
    const d = store.devices.get(id);
    const p = store.progress(id);
    for (const u of binders.get(id) || []) u(d, p);
  }
  banner();
}

store.subscribe(schedule);

// ---- banner and notices -----------------------------------------------------

function banner() {
  const b = $('banner');
  const wallpad = [...store.devices.values()].filter((d) => /^(light|heater|fan)-/.test(d.id));
  let msg = '';
  if (!store.token) msg = '토큰이 없어요. 주소 끝에 #t=토큰 을 붙여 여세요';
  else if (store.refused) msg = '토큰이 맞지 않아요. 주소 끝에 #t=토큰 을 붙여 다시 여세요';
  else if (!store.connected) msg = '서버와 연결이 끊겼어요. 다시 연결하는 중' + (store.lastUpdate ? ' · 마지막 갱신 ' + hm(store.lastUpdate) : '');
  else if (wallpad.length && wallpad.every((d) => !d.online)) msg = '월패드(sHome)와 연결이 끊겼어요';
  b.textContent = msg;
  b.hidden = !msg;
  document.body.classList.toggle('offline', !store.connected);
}

/** @type {string[]} */
const toasts = [];
let toasting = false;
function nextToast() {
  const t = $('toast');
  const msg = toasts.shift();
  if (!msg) {
    toasting = false;
    t.hidden = true;
    return;
  }
  toasting = true;
  t.textContent = msg;
  t.hidden = false;
  setTimeout(nextToast, 4000);
}
store.onNotice((msg) => {
  toasts.push(msg);
  if (!toasting) nextToast();
});

// ---- night ------------------------------------------------------------------

/** @param {string} s "HH:MM" */
function minutes(s) {
  const [h, m] = s.split(':').map(Number);
  return h * 60 + m;
}

function isNight(/** @type {Date} */ now) {
  const forced = params.get('night');
  if (forced !== null) return forced === '1';
  const n = store.home && store.home.night;
  if (!n) return false;
  const t = now.getHours() * 60 + now.getMinutes();
  const a = minutes(n.from);
  const b = minutes(n.to);
  return a <= b ? t >= a && t < b : t >= a || t < b;
}

function tick() {
  const now = new Date();
  document.body.classList.toggle('night', isNight(now));
  schedule(null); // "18:04에 꺼짐", "마지막 급식 어제 21:45" age with the clock
  setTimeout(tick, 60000 - (now.getSeconds() * 1000 + now.getMilliseconds()) + 50);
}

// ---- size -------------------------------------------------------------------

// The screen is drawn for the Nest Hub (1024x600). A bigger window, such as a
// PC or a tablet on its side, shows that same screen scaled up instead of
// stretching the tiles (2026-12-09, a 2560x1440 PC looked "이상한").
// Narrow windows (phone, tablet upright) keep their own layout.
function fit() {
  const side = innerWidth > 870;
  const zoom = side ? Math.max(1, Math.min(innerWidth / 1024, innerHeight / 600)) : 1;
  document.body.style.setProperty('zoom', zoom === 1 ? '' : String(zoom));
  document.documentElement.style.setProperty('--vh', innerHeight / zoom + 'px');
}
addEventListener('resize', fit);

// ---- start ------------------------------------------------------------------

fit();
startCast();
tick();
if (store.token) {
  loadArt(store.token, () => schedule(null));
  store.loadHome();
  store.connect();
}
