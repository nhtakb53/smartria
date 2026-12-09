// @ts-check
// The screen's pictures: the family picture and the dog stickers on the
// buttons. They come from the server's settings folder by token (/api/art),
// not with the open /ui/ files, so they stay out of the public repo. Until a
// picture arrives, or if the server has none, the plain icon stays.

const FILES = /** @type {Record<string, string>} */ ({
  lamp: 'ink-lamp.webp', // a lit lamp
  ac: 'ink-ac.webp',
  purifier: 'ink-purifier.webp',
  feed: 'ink-feed.webp', // waiting by the empty bowl
  fed: 'ink-fed.webp', // a full bowl, just after feeding
  family: 'family-dashboard.webp',
});

/** @type {Map<string, string>} picture name → object URL */
const urls = new Map();

/** The picture's address, or '' while there is none. @param {string} name */
export function art(name) {
  return urls.get(name) || '';
}

/**
 * Fetches every picture once; calls back as each arrives.
 * @param {string} token @param {() => void} arrived
 */
export function loadArt(token, arrived) {
  for (const [name, file] of Object.entries(FILES)) {
    fetch('/api/art/' + file, { headers: { Authorization: 'Bearer ' + token } })
      .then((r) => (r.ok ? r.blob() : null))
      .then((b) => {
        if (!b) return;
        const u = URL.createObjectURL(b);
        urls.set(name, u);
        if (name === 'lamp') {
          // a lit lamp shows the sticker in place of the bulb (style.css)
          document.documentElement.style.setProperty('--lamp-art', 'url("' + u + '")');
          document.documentElement.classList.add('lamp-art');
        }
        arrived();
      })
      .catch(() => { /* no picture: the icon stays */ });
  }
}

/**
 * Shows a picture in an <img> if there is one, else the icon beside it.
 * @param {HTMLImageElement} img @param {Element | null} ic @param {string} name
 */
export function showArt(img, ic, name) {
  const u = art(name);
  if (u && img.getAttribute('src') !== u) img.src = u;
  img.hidden = !u;
  if (ic) ic.toggleAttribute('hidden', !!u);
}
