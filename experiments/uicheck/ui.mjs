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
const status = (name) => ev(`(() => { const b = [...document.querySelectorAll('.row')].find(b => b.textContent.includes(${JSON.stringify(name)})); return b ? b.className + ' | ' + b.querySelector('.s').textContent : 'none'; })()`);
const room = (name) => ev(`(() => { const c = [...document.querySelectorAll('#plan .cell')].find(c => c.querySelector('.n').textContent === ${JSON.stringify(name)}); c.querySelector('.pick').click(); return c.className; })()`);
const lamp = (name) => ev(`(() => { const b = [...document.querySelectorAll('#plan .fx')].find(b => b.getAttribute('aria-label') === ${JSON.stringify(name)}); b.click(); return b.className; })()`);
const cell = (name) => ev(`(() => { const c = [...document.querySelectorAll('#plan .cell')].find(c => c.querySelector('.n').textContent === ${JSON.stringify(name)}); return c.className + ' | ' + c.querySelector('.m')?.textContent; })()`);
const dog = () => ev(`(() => { const p = document.querySelector('#plan .pet'); return p ? p.className + ' | ' + p.getAttribute('aria-label') : 'none'; })()`);
const toast = () => ev(`(() => { const t = document.getElementById('toast'); return t.hidden ? '(none)' : t.textContent; })()`);

await send('Page.enable');
await send('Runtime.enable');
await size(1024, 600, false);

await go('/ui/?night=0&idle=0#t=demo');
log('errors on load:', errs.length ? errs : 'none');
log('conn:', await ev(`document.getElementById('conn').textContent`));
log('plan:', await ev(`[...document.querySelectorAll('#plan .cell .n')].map(h => h.textContent).join(',')`), '| panel:', await ev(`document.querySelector('.room h2').textContent`));
await shot('t0-start');

// 1. a lamp tapped on the plan: pending, then on (the panel shows it too)
log('식탁 lamp tap:', await lamp('식탁 불'));
await sleep(300);
log('식탁 after 0.3s:', await status('식탁'));
await shot('t1-pending');
await sleep(3500);
log('식탁 after 3.8s:', await status('식탁'), '| 거실 cell:', await cell('거실'));

// 2. light that never takes: pending, then back and a notice
log('주방 selected:', await room('주방'), await ev(`document.querySelector('.room h2').textContent`));
await ev(`[...document.querySelectorAll('.row.light')].find(b => b.textContent.includes('베란다')).click()`);
await sleep(300);
log('베란다 after 0.3s:', await status('베란다'));
await sleep(3500);
log('베란다 after 3.8s:', await status('베란다'), '| toast:', await toast());
await shot('t2-fail');

// 3. heater: two taps up, one command after the pause
await room('거실');
await ev(`(() => { const h = [...document.querySelectorAll('.heater')][0]; const plus = h.querySelectorAll('.step')[1]; plus.click(); plus.click(); })()`);
await sleep(200);
log('거실 난방 target while tapping:', await ev(`document.querySelector('.heater .target').className + ' ' + document.querySelector('.heater .target').textContent`));
await sleep(1200);
log('거실 난방 after send:', await status('난방'));
await shot('t3-heater');
await sleep(7500);
log('거실 난방 settled:', await status('난방'), await ev(`document.querySelector('.heater .target').textContent`), '| cell:', await cell('거실'));

// 3b. all lights in the room off with one press
await ev(`document.querySelector('.alloff').click()`);
await sleep(300);
log('all off after 0.3s:', await status('거실 불'), '/', await status('식탁 불'));
await sleep(3500);
log('all off after 3.8s:', await status('거실 불'), '/', await status('식탁 불'), '| cell:', await cell('거실'), '| button hidden:', await ev(`document.querySelector('.alloff').hidden`));
log('dog in the dark room:', await dog());

// 3c. the dog: a press wakes it for a moment and marks the feeder
await ev(`document.querySelector('#plan .pet').click()`);
await sleep(300);
log('dog pressed:', await dog(), '| feeder row:', await ev(`document.querySelector('.row.feed').className`));
await sleep(2000);
log('dog after 2.3s:', await dog());

// 4. feeder: a short press does nothing, a 1 s press feeds
const press = (ms) => ev(`new Promise(r => { const f = document.querySelector('.feed'); f.dispatchEvent(new PointerEvent('pointerdown', {bubbles: true})); setTimeout(() => { f.dispatchEvent(new PointerEvent('pointerup', {bubbles: true})); r(); }, ${ms}); })`);
await press(300);
await sleep(300);
log('feeder after short press:', await status('밥'));
await press(1150);
await sleep(300);
log('feeder after long press:', await status('밥'));
await sleep(4500);
log('feeder done:', await status('밥'), '| toast:', await toast(), '| dog:', await dog());
await shot('t4-feeder');

// 5. wrong token
await go('/ui/?night=0&idle=0#t=wrong');
await sleep(1500);
log('bad token banner:', await ev(`document.getElementById('banner').textContent`), '| toast:', await toast());
await shot('t5-badtoken');
await ev(`localStorage.setItem('smartria.token', 'demo')`);

// 6. phone and idle
await size(390, 844, true);
await go('/ui/?night=0&idle=0#t=demo');
await shot('t6-phone');
await size(1024, 600, false);
await go('/ui/?night=0&idle=1#t=demo');
await shot('t7-idle');
await go('/ui/?night=1&idle=0#t=demo');
await shot('t8-night');

log('errors total:', errs.length ? errs : 'none');
ws.close();
process.exit(0);
