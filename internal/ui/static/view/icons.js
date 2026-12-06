// @ts-check
// Line icons drawn for this screen, one stroke weight, colour from the text.
// The lamp is the ceiling-light mark of a wiring plan: a circle with a cross.

const NS = 'http://www.w3.org/2000/svg';

const PATHS = /** @type {Record<string, string>} */ ({
  lamp: '<circle cx="12" cy="12" r="8.5"/><path d="M6 6l12 12M18 6L6 18"/>',
  heat: '<path d="M6 20c-1.6-2.4 1.6-4.6 0-7s1.6-4.6 0-7M12 20c-1.6-2.4 1.6-4.6 0-7s1.6-4.6 0-7M18 20c-1.6-2.4 1.6-4.6 0-7s1.6-4.6 0-7"/>',
  fan: '<circle cx="12" cy="12" r="1.8"/><path id="b" d="M12 10.2c-.6-3.6.4-6.7 3-6.9 2.5-.2 3.3 2.8.6 4.9l-2.1 1.6"/><use href="#b" transform="rotate(120 12 12)"/><use href="#b" transform="rotate(240 12 12)"/>',
  bowl: '<path d="M3 11.5h18c0 4.4-4 7.5-9 7.5s-9-3.1-9-7.5z"/><path d="M8.5 8.2h.01M12 7h.01M15.5 8.2h.01" stroke-width="2.6"/>',
  dog: '<path d="M7.5 8.5c0-2.5 2.1-4 4.5-4s4.5 1.5 4.5 4V13c0 3.6-2 6.5-4.5 6.5S7.5 16.6 7.5 13z"/><path d="M8 6.6C5.5 5.8 3 7.6 3.4 11c.3 2.4 1.8 3.6 3.6 3M16 6.6c2.5-.8 5 1 4.6 4.4-.3 2.4-1.8 3.6-3.6 3"/><path d="M10 10.6h.01M14 10.6h.01" stroke-width="2.6"/><path d="M11 14.3h2l-1 1.2z"/>',
  monitor: '<rect x="3" y="4" width="18" height="12" rx="1.5"/><path d="M9 20h6M12 16v4"/>',
});

/**
 * @param {string} name
 * @param {string} [cls]
 * @returns {SVGSVGElement}
 */
export function icon(name, cls = '') {
  const svg = /** @type {SVGSVGElement} */ (document.createElementNS(NS, 'svg'));
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('class', ('ic ' + cls).trim());
  // ids inside an icon must be unique on the page
  svg.innerHTML = PATHS[name].replace(/id="b"/, `id="b${++n}"`).replace(/#b"/g, `#b${n}"`);
  return svg;
}
let n = 0;
