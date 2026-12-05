// Bad token, then server loss and return. usage: node offline.mjs <port> <base> <out>
// Between "STOP NOW" and "START NOW" the caller stops and restarts the server.
import fs from 'node:fs';
import path from 'node:path';

const [port, base, out] = process.argv.slice(2);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const target = await (await fetch(`http://127.0.0.1:${port}/json/new?about:blank`, { method: 'PUT' })).json();
const ws = new WebSocket(target.webSocketDebuggerUrl);
let seq = 0;
const waiting = new Map();
const errs = [];
ws.onmessage = (e) => {
  const m = JSON.parse(e.data);
  if (m.id && waiting.has(m.id)) { waiting.get(m.id)(m); waiting.delete(m.id); }
  if (m.method === 'Runtime.exceptionThrown') errs.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
};
await new Promise((r) => (ws.onopen = r));
const send = (method, params = {}) => new Promise((r) => { const i = ++seq; waiting.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const ev = async (expr) => (await send('Runtime.evaluate', { expression: expr, returnByValue: true })).result?.result?.value;
const shot = async (name) => {
  const r = await send('Page.captureScreenshot', { format: 'png' });
  fs.writeFileSync(path.join(out, name + '.png'), Buffer.from(r.result.data, 'base64'));
};
const state = () => ev(`JSON.stringify({banner: document.getElementById('banner').hidden ? '' : document.getElementById('banner').textContent, conn: document.getElementById('conn').textContent, toast: document.getElementById('toast').hidden ? '' : document.getElementById('toast').textContent, offline: document.body.classList.contains('offline')})`);

await send('Page.enable');
await send('Runtime.enable');
await send('Emulation.setDeviceMetricsOverride', { width: 1024, height: 600, deviceScaleFactor: 1, mobile: false });

await send('Page.navigate', { url: base + '/ui/?night=0&idle=0&case=badtoken#t=wrong' });
await sleep(2500);
console.log('bad token:', await state());
await shot('o1-badtoken');

await send('Page.navigate', { url: base + '/ui/?night=0&idle=0&case=offline#t=demo' });
await sleep(2500);
console.log('connected:', await state());
console.log('STOP NOW');
await sleep(4000);
console.log('server gone:', await state());
await shot('o2-offline');
console.log('START NOW');
await sleep(9000);
console.log('server back:', await state());
console.log('errors:', errs.length ? errs : 'none');
ws.close();
process.exit(0);
