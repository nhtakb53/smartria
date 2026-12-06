// @ts-check
// Starts the screen: token, data, layout, clock, idle and night modes.
//
// Address: /ui/#t=<token> the first time; the token is then kept in this
// browser and dropped from the address bar. For checking looks:
// ?night=1 or ?night=0 forces night mode on or off; ?idle=1 shows the idle
// screen and ?idle=0 never shows it.

import { Store, isFeeder } from './store.js';
import { buildPlan } from './view/plan.js';
import { buildRoom, buildAlways } from './view/panel.js';
import { buildPet } from './view/pet.js';
import { kindOf } from './view/controls.js';
import { renderSummary } from './view/summary.js';
import { startCast } from './cast.js';

const IDLE_MS = 2 * 60 * 1000;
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

// ---- layout ---------------------------------------------------------------

/** @typedef {import('./view/controls.js').Updater} Updater */

/** @type {Map<string, Updater[]>} everything drawn for a device id */
let binders = new Map();
/** @type {Map<string, Updater[]>} */
let planBinders = new Map();
/** @type {Map<string, Updater[]>} */
let alwaysBinders = new Map();
/** @type {Map<string, Updater[]>} */
let roomBinders = new Map();
/** @type {Map<string, Updater[]>} the small plan on the idle screen */
let miniBinders = new Map();
/** @type {Map<string, Updater[]>} the dog, wherever it is drawn */
let petBinders = new Map();
let layoutKey = '';
/** @type {import('./store.js').Room[]} */
let roomList = [];
let selected = '';
/** @type {(id: string) => void} */
let markSelected = () => {};

/**
 * Rooms from home.json, and the devices shown under the panel: the favourites
 * plus whatever home.json leaves out of every room. Without home.json, one
 * room per kind of device.
 */
function rooms() {
  const home = store.home;
  const ids = [...store.devices.keys()];
  const favs = home ? home.favorites : ids.filter((id) => isFeeder({ id }) || id === 'pc');
  const fav = new Set(favs);
  if (!home || !home.rooms.length) {
    /** @type {[string, string][]} */
    const kinds = [['light', '조명'], ['heater', '난방'], ['fan', '환기']];
    const list = kinds.map(([k, name]) => ({ id: k, name, devices: ids.filter((id) => !fav.has(id) && (store.devices.get(id)?.kind ?? kindOf(id)) === k) }));
    const placed = new Set(list.flatMap((r) => r.devices));
    const rest = ids.filter((id) => !placed.has(id) && !fav.has(id));
    return { list: list.filter((r) => r.devices.length), always: [...favs, ...rest], grid: undefined };
  }
  const placed = new Set(home.rooms.flatMap((r) => r.devices));
  const rest = ids.filter((id) => !placed.has(id) && !fav.has(id));
  return { list: home.rooms, always: [...favs, ...rest], grid: home.plan };
}

/** The room the panel opens with: the one with the most devices. */
function firstRoom() {
  let best = roomList.find((r) => r.devices.length);
  for (const r of roomList) if (best && r.devices.length > best.devices.length) best = r;
  return best ? best.id : '';
}

function compose() {
  binders = new Map(planBinders);
  for (const m of [roomBinders, alwaysBinders, miniBinders, petBinders]) {
    for (const [id, us] of m) binders.set(id, [...(binders.get(id) || []), ...us]);
  }
}

/** Opens a room in the panel. @param {string} id */
function select(id) {
  if (id === selected) return;
  selected = id;
  markSelected(id);
  roomBinders = buildRoom($('room'), store, roomList.find((r) => r.id === id));
  compose();
  schedule(null);
}

function relayout() {
  const { list, always, grid } = rooms();
  const pet = store.home && store.home.pet;
  const key = JSON.stringify([list, always, grid, pet]);
  if (key === layoutKey) return false;
  layoutKey = key;
  roomList = list;
  const plan = buildPlan($('plan'), store, list, grid, select);
  planBinders = plan.binders;
  markSelected = plan.select;
  const mini = buildPlan($('idle-plan'), store, list, grid, () => {});
  miniBinders = mini.binders;
  alwaysBinders = buildAlways($('always'), store, always);
  petBinders = new Map();
  $('idle-pet').replaceChildren();
  if (pet && pet.name) {
    const room = list.find((r) => r.id === pet.room);
    const night = () => document.body.classList.contains('night');
    /** @param {HTMLElement | undefined} where @param {boolean} press */
    const place = (where, press) => {
      if (!where) return;
      const p = buildPet(store, pet, room, night, press);
      where.append(p.el);
      for (const [id, us] of p.binders) petBinders.set(id, [...(petBinders.get(id) || []), ...us]);
    };
    place(plan.cell(pet.room || ''), true);
    place(mini.cell(pet.room || ''), false);
    place($('idle-pet'), false);
  }
  if (!list.some((r) => r.id === selected && r.devices.length)) selected = firstRoom();
  markSelected(selected);
  roomBinders = buildRoom($('room'), store, list.find((r) => r.id === selected));
  compose();
  return true;
}

// ---- drawing, batched per frame ---------------------------------------------

/** @type {Set<string> | null} */
let dirty = new Set();
let all = true;
let queued = false;

/** @param {string[] | null} ids */
function schedule(ids) {
  if (ids === null) all = true;
  else if (dirty) for (const id of ids) dirty.add(id);
  if (!queued) {
    queued = true;
    requestAnimationFrame(draw);
  }
}

function draw() {
  queued = false;
  if (relayout()) all = true;
  const ids = all ? [...binders.keys()] : [...(dirty || [])];
  all = false;
  dirty = new Set();
  for (const id of ids) {
    const d = store.devices.get(id);
    const p = store.progress(id);
    for (const u of binders.get(id) || []) u(d, p);
  }
  renderSummary($('summary'), store);
  renderSummary($('idle-summary'), store);
  banner();
}

store.subscribe(schedule);

// ---- banner and notices -----------------------------------------------------

function hm(/** @type {Date} */ t) {
  return String(t.getHours()).padStart(2, '0') + ':' + String(t.getMinutes()).padStart(2, '0');
}

function banner() {
  const b = $('banner');
  const conn = $('conn');
  const wallpad = [...store.devices.values()].filter((d) => /^(light|heater|fan)-/.test(d.id));
  let msg = '';
  if (!store.token) msg = '토큰이 없어요. 주소 끝에 #t=토큰 을 붙여 여세요';
  else if (store.refused) msg = '토큰이 맞지 않아요. 주소 끝에 #t=토큰 을 붙여 다시 여세요';
  else if (!store.connected) msg = '서버와 연결이 끊겼어요. 다시 연결하는 중' + (store.lastUpdate ? ', 마지막 갱신 ' + hm(store.lastUpdate) : '');
  else if (wallpad.length && wallpad.every((d) => !d.online)) msg = '월패드(sHome)와 연결이 끊겼어요';
  b.textContent = msg;
  b.hidden = !msg;
  document.body.classList.toggle('offline', !store.connected);
  conn.classList.toggle('ok', store.connected);
  conn.textContent = store.connected ? '연결됨' : '연결 중';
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

// ---- clock, night, idle -----------------------------------------------------

const DAYS = ['일', '월', '화', '수', '목', '금', '토'];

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
  const date = now.getMonth() + 1 + '월 ' + now.getDate() + '일 ' + DAYS[now.getDay()] + '요일';
  $('time').textContent = hm(now);
  $('idle-time').textContent = hm(now);
  $('date').textContent = date;
  $('idle-date').textContent = date;
  const night = isNight(now);
  if (night !== document.body.classList.contains('night')) {
    document.body.classList.toggle('night', night);
    schedule(null); // the dog goes to sleep
  }
  setTimeout(tick,60000 - (now.getSeconds() * 1000 + now.getMilliseconds()) + 50);
}

/** @type {ReturnType<typeof setTimeout> | undefined} */
let idleTimer;
function setIdle(/** @type {boolean} */ on) {
  $('idle').hidden = !on;
  document.body.classList.toggle('idling', on);
  if (on) select(firstRoom()); // whoever comes next starts from the main room
}
function awake() {
  clearTimeout(idleTimer);
  if (params.get('idle') === null) idleTimer = setTimeout(() => setIdle(true), IDLE_MS);
}
// the touch that wakes the screen should not also press a button under it
$('idle').addEventListener('pointerdown', (e) => {
  e.preventDefault();
  e.stopPropagation();
  setIdle(false);
  awake();
});
document.addEventListener('pointerdown', awake, true);

// ---- start ------------------------------------------------------------------

tick();
setIdle(params.get('idle') === '1');
awake();
startCast();
schedule(null);
if (store.token) {
  store.loadHome();
  store.connect();
}
