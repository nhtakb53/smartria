// @ts-check
// One line of what is on, by kind, readable from across the room.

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

  /** @type {[string, string][]} class, text */
  const items = [];
  if (lights.length) {
    const n = lights.filter((d) => d.state.on).length;
    items.push(['k-light' + (n ? ' on' : ''), n ? '불 ' + n + '개 켜짐' : '불 모두 꺼짐']);
  }
  if (heaters.length) {
    const n = heaters.filter((d) => d.state.on).length;
    items.push(['k-heat' + (n ? ' on' : ''), n ? '난방 ' + n + '곳' : '난방 꺼짐']);
  }
  for (const f of fans) {
    items.push(['k-fan' + (f.state.on ? ' on' : ''), f.state.on ? '환기 ' + (SPEED[f.state.speed || ''] || '켜짐') : '환기 꺼짐']);
  }
  if (lost) items.push(['k-warn on', '연결 안 됨 ' + lost]);

  ul.replaceChildren(...items.map(([cls, text]) => h('li', { class: cls }, text)));
}
