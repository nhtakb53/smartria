// Drives the smartria demo screen through the Chrome DevTools Protocol and
// saves screenshots. usage: node ui.mjs <debug-port> <base-url> <out-dir>
import fs from 'node:fs';
import path from 'node:path';

const [port, base, out] = process.argv.slice(2);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const target = await (await fetch(`http://127.0.0.1:${port}/json/new?about:blank`, { method: 'PUT' })).json();
const ws = new WebSocket(target.webSocketDebuggerUrl);
let seq = 0;
const errs = [];
const waiting = new Map();
ws.onmessage = (e) => {
  const m = JSON.parse(e.data);
  if (m.id && waiting.has(m.id)) { waiting.get(m.id)(m); waiting.delete(m.id); }
  if (m.method === 'Runtime.exceptionThrown') errs.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
  if (m.method === 'Runtime.consoleAPICalled' && m.params.type === 'error') errs.push(JSON.stringify(m.params.args.map(a => a.value || a.description)));
};
await new Promise((r) => (ws.onopen = r));
const send = (method, params = {}) => new Promise((r) => { const i = ++seq; waiting.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async (expr) => {
  const r = await send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true });
  if (r.result && r.result.exceptionDetails) return 'EXCEPTION ' + JSON.stringify(r.result.exceptionDetails).slice(0, 300);
  return r.result && r.result.result ? r.result.result.value : undefined;
};
const shot = async (name) => {
  const r = await send('Page.captureScreenshot', { format: 'png' });
  fs.writeFileSync(path.join(out, name + '.png'), Buffer.from(r.result.data, 'base64'));
};
const size = (w, h, mobile) => send('Emulation.setDeviceMetricsOverride', { width: w, height: h, deviceScaleFactor: 1, mobile });
const go = async (q) => { await send('Page.navigate', { url: base + q }); await sleep(2500); };
const log = (...a) => console.log(...a);
// a room card: its temperature and heating
const heat = (room) => ev(`(() => { const c = [...document.querySelectorAll('.room')].find(c => c.querySelector('h2').textContent === ${JSON.stringify(room)}); return c ? c.querySelector('.room-temp').textContent + ' ' + c.querySelector('.heat-state').textContent : 'none'; })()`);
// the fan row: pressed speed (*), waiting (~), timer
const fan = () => ev(`[...document.querySelectorAll('.vent .segments button, .vent .timer-buttons button')].map(b => b.textContent + (b.getAttribute('aria-pressed') === 'true' ? '*' : '') + (b.classList.contains('wanted') ? '~' : '')).join(' ') + ' | ' + document.querySelector('.timer-state').textContent + ' | ' + document.querySelector('.external-speed').textContent`);
const press = (sel, text) => ev(`[...document.querySelectorAll(${JSON.stringify(sel)})].find(b => b.textContent === ${JSON.stringify(text)}).click()`);
const feeder = () => ev(`(() => { const b = document.querySelector('.feed-action'); return b.textContent.trim().replace(/\\s+/g, ' ') + (b.disabled ? ' (disabled)' : ''); })()`);
const toast = () => ev(`(() => { const t = document.getElementById('toast'); return t.hidden ? '(none)' : t.textContent; })()`);
// every button: the smallest, overlaps, anything off screen, cards that overflow
const sizes = () => ev(`(() => {
  const bs = [...document.querySelectorAll('button')].filter(b => b.offsetParent);
  const r = bs.map(b => b.getBoundingClientRect());
  const min = r.reduce((m, x) => Math.min(m, x.width, x.height), 1e9);
  const least = bs[r.findIndex(x => Math.min(x.width, x.height) === min)];
  let overlap = 0;
  for (let i = 0; i < r.length; i++) for (let j = i + 1; j < r.length; j++) {
    const a = r[i], b = r[j];
    if (a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1) overlap++;
  }
  const out = r.filter(x => x.right > innerWidth + 1 || x.bottom > innerHeight + 1).length;
  const clipped = [...document.querySelectorAll('.card')].filter(c => c.scrollHeight > c.clientHeight + 1 || c.scrollWidth > c.clientWidth + 1).length;
  return bs.length + ' buttons, smallest ' + Math.round(min) + 'px (' + (least ? least.textContent.trim() : '') + '), overlapping ' + overlap + ', off screen ' + out + ', cards overflowing ' + clipped;
})()`);

await send('Page.enable');
await send('Runtime.enable');
await size(1024, 600, false);

await go('/ui/?night=0&idle=0#t=demo');
log('errors on load:', errs.length ? errs : 'none');
log('rooms:', await ev(`[...document.querySelectorAll('.room h2')].map(h => h.textContent).join(', ')`), '| fans:', await ev(`[...document.querySelectorAll('.vent h2')].map(h => h.textContent).join(',')`), '| side:', await ev(`[...document.querySelectorAll('aside .card')].map(c => c.getAttribute('aria-label') || '').join(',')`), '| lamps drawn:', await ev(`document.querySelectorAll('.lamp').length`));
log('buttons:', await sizes());
log('scroll:', await ev(`[document.documentElement.scrollWidth, document.documentElement.scrollHeight].join('x')`));
await shot('t0-start');

// 3. heating is shown, not set
log('거실 heating:', await heat('거실'), '| 작은방:', await heat('작은방'));

// 4. the fan: 2단, then a timer; the same time again removes it; 끔; a timer on an off fan starts 2단
log('fan:', await fan());
await press('.vent .segments button', '2단');
await sleep(300);
log('fan 2단 after 0.3s:', await fan());
await sleep(7500);
log('fan 2단 settled:', await fan());
await press('.vent .timer-buttons button', '30분');
await sleep(500);
log('fan 30분:', await fan());
await press('.vent .timer-buttons button', '30분');
await sleep(500);
log('fan 30분 again:', await fan());
await press('.vent .segments button', '끔');
await sleep(7500);
log('fan off:', await fan());
await press('.vent .timer-buttons button', '1시간');
await sleep(500);
log('fan off then 1시간:', await fan());
await sleep(7500);
log('fan settled:', await fan());
await shot('t4-fan');

// 5. feeder: one tap feeds, then a minute's rest
log('feeder:', await feeder());
await ev(`document.querySelector('.feed-action').click()`);
await sleep(300);
log('feeder after tap:', await feeder());
await sleep(4500);
log('feeder done:', await feeder(), '| toast:', await toast());
await ev(`document.querySelector('.feed-action').click()`);
await sleep(500);
log('feeder tapped again while resting:', await feeder());
await shot('t5-feeder');

// 6. wrong token
await go('/ui/?night=0&idle=0#t=wrong');
await sleep(1500);
log('bad token banner:', await ev(`document.getElementById('banner').textContent`), '| toast:', await toast());
await shot('t6-badtoken');
await ev(`localStorage.setItem('smartria.token', 'demo')`);

// 7. other sizes, night
for (const [w, h, mobile] of [[390, 844, true], [800, 1280, false], [2560, 1300, false]]) {
  await size(w, h, mobile);
  await go('/ui/?night=0&idle=0#t=demo');
  log(w + 'x' + h + ':', await sizes(), '| zoom', await ev(`document.body.style.zoom || 1`));
  await shot('t7-' + w + 'x' + h);
}
await size(1024, 600, false);
await go('/ui/?night=1&idle=0#t=demo');
await shot('t8-night');

// 9. the idle screen (demo -photos): a swipe turns the photo, a tap goes back and presses nothing
await go('/ui/?night=0&idle=1#t=demo');
await sleep(1500);
const photo = () => ev(`(document.querySelector('#idle .photo.shown') || {}).src || ''`);
const swipe = (x0, x1) => ev(`(() => { const el = document.getElementById('idle');
  const p = (t, x) => el.dispatchEvent(new PointerEvent(t, { bubbles: true, cancelable: true, clientX: x, clientY: 300, pointerId: 1 }));
  p('pointerdown', ${x0}); p('pointerup', ${x1}); })()`);
const first = await photo();
log('idle:', await ev(`[!document.getElementById('idle').hidden, document.querySelector('.idle-time').textContent, document.querySelector('.idle-date').textContent].join(' | ')`), '| photo', first ? 'yes' : 'none');
await shot('t9-idle');
await swipe(700, 400);
await sleep(1500);
log('idle swipe left: new photo', (await photo()) !== first, '| still idle', await ev(`!document.getElementById('idle').hidden`));
// a tap where the fan's 3단 button is under the idle screen
const pressedBefore = await fan();
const at = await ev(`(() => { const b = [...document.querySelectorAll('.vent .segments button')].find(b => b.textContent === '3단'); const r = b.getBoundingClientRect(); return [Math.round(r.left + r.width / 2), Math.round(r.top + r.height / 2)]; })()`);
await ev(`(() => { const el = document.getElementById('idle');
  const p = (t) => el.dispatchEvent(new PointerEvent(t, { bubbles: true, cancelable: true, clientX: ${at[0]}, clientY: ${at[1]}, pointerId: 1 }));
  p('pointerdown'); p('pointerup'); el.dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: ${at[0]}, clientY: ${at[1]} })); })()`);
await sleep(500);
log('idle tap: gone', await ev(`document.getElementById('idle').hidden`), '| fan unchanged', (await fan()) === pressedBefore);

log('errors total:', errs.length ? errs : 'none');
ws.close();
process.exit(0);
