// @ts-check
// The line at the top: what is on, by kind, readable from across the room.

import { h } from './dom.js';

const SPEED = /** @type {Record<string, string>} */ ({ low: '약', medium: '중', high: '강' });

/**
 * @param {HTMLElement} ul
 * @param {import('../store.js').Store} store
 */
export function renderSummary(ul, store) {
  const all = [...store.devices.values()];
  const lights = all.filter((d) => d.kind === 'light');
  const heaters = all.filter((d) => d.kind === 'heater');
  const fans = all.filter((d) => d.kind === 'fan');
  const lost = all.filter((d) => !d.online).length;

  /** @type {[string, string, boolean][]} class, text, on */
  const items = [];
  if (lights.length) {
    const n = lights.filter((d) => d.state.on).length;
    items.push(['k-light', n ? '조명 ' + n + '개 켜짐' : '조명 꺼짐', n > 0]);
  }
  if (heaters.length) {
    const n = heaters.filter((d) => d.state.on).length;
    items.push(['k-heat', n ? '난방 ' + n + '곳' : '난방 꺼짐', n > 0]);
  }
  for (const f of fans) {
    items.push(['k-fan', f.state.on ? '환기 ' + (SPEED[f.state.speed || ''] || '켜짐') : '환기 꺼짐', f.state.on]);
  }
  if (lost) items.push(['k-warn', '연결 안 됨 ' + lost, true]);

  ul.replaceChildren(...items.map(([cls, text, on]) => h('li', { class: cls + (on ? ' on' : '') }, h('i'), text)));
}
