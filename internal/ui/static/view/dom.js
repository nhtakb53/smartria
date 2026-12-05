// @ts-check
// A tiny element builder. No framework: each card is built once, then only
// its text and classes change when a device changes.

/**
 * @param {string} tag
 * @param {Record<string, any>} [attrs]
 * @param {...(Node | string | null | undefined | false)} kids
 * @returns {HTMLElement}
 */
export function h(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') e.className = v;
    else if (k.startsWith('on') && typeof v === 'function') e.addEventListener(k.slice(2), v);
    else e.setAttribute(k, v === true ? '' : String(v));
  }
  for (const c of kids) if (c) e.append(c);
  return e;
}

/** @param {number | undefined} t */
export function deg(t) {
  return t === undefined || t === null ? '–' : Math.round(t) + '°';
}

/**
 * Turns a long press into an action, for things that must not happen by a
 * brush of the hand (the feeder).
 * @param {HTMLElement} el
 * @param {number} ms
 * @param {() => boolean} allowed
 * @param {() => void} fire
 */
export function holdToAct(el, ms, allowed, fire) {
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let t;
  const cancel = () => {
    clearTimeout(t);
    el.classList.remove('holding');
  };
  el.addEventListener('pointerdown', (e) => {
    if (!allowed()) return;
    e.preventDefault();
    el.classList.add('holding');
    t = setTimeout(() => {
      el.classList.remove('holding');
      fire();
    }, ms);
  });
  for (const ev of ['pointerup', 'pointerleave', 'pointercancel']) el.addEventListener(ev, cancel);
  el.addEventListener('contextmenu', (e) => e.preventDefault());
}
