// @ts-check
// Server-Sent Events over fetch. EventSource cannot send an Authorization
// header, and /api/events needs one (docs/dashboard.md 4절).

const IDLE_MS = 45000; // the server pings every 15 s; this much silence means the link is dead
const MAX_DELAY_MS = 30000;

/**
 * Opens the stream and keeps it open: on any failure it waits (1 s, doubling,
 * at most 30 s) and connects again, forever.
 * @param {string} url
 * @param {string} token
 * @param {{
 *   onOpen: () => void,
 *   onEvent: (type: string, data: string) => void,
 *   onClose: (info: {status?: number}) => void,
 * }} h
 * @returns {() => void} stop
 */
export function openStream(url, token, h) {
  let stopped = false;
  /** @type {AbortController | undefined} */
  let ctrl;

  async function once() {
    ctrl = new AbortController();
    const c = ctrl;
    /** @type {ReturnType<typeof setTimeout> | undefined} */
    let watchdog;
    const kick = () => {
      clearTimeout(watchdog);
      watchdog = setTimeout(() => c.abort(), IDLE_MS);
    };
    /** @type {number | undefined} */
    let status;
    try {
      kick();
      const res = await fetch(url, {
        headers: { Authorization: 'Bearer ' + token, Accept: 'text/event-stream' },
        cache: 'no-store',
        signal: c.signal,
      });
      status = res.status;
      if (!res.ok || !res.body) return status;
      h.onOpen();
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
      let buf = '';
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        kick();
        buf += value.replace(/\r\n?/g, '\n');
        let i;
        while ((i = buf.indexOf('\n\n')) >= 0) {
          dispatch(buf.slice(0, i));
          buf = buf.slice(i + 2);
        }
      }
    } catch (e) {
      // network error or watchdog abort: fall through and reconnect
    } finally {
      clearTimeout(watchdog);
    }
    return status;
  }

  /** @param {string} block */
  function dispatch(block) {
    let type = 'message';
    const data = [];
    for (const line of block.split('\n')) {
      if (line === '' || line.startsWith(':')) continue;
      const k = line.indexOf(':');
      const field = k < 0 ? line : line.slice(0, k);
      const val = k < 0 ? '' : line.slice(k + 1).replace(/^ /, '');
      if (field === 'event') type = val;
      else if (field === 'data') data.push(val);
    }
    if (data.length) h.onEvent(type, data.join('\n'));
  }

  (async () => {
    let delay = 1000;
    while (!stopped) {
      const t0 = Date.now();
      const status = await once();
      if (stopped) break;
      h.onClose({ status });
      if (Date.now() - t0 > 60000) delay = 1000; // it was up for a while: start over
      await new Promise((r) => setTimeout(r, delay));
      delay = Math.min(delay * 2, MAX_DELAY_MS);
    }
  })();

  return () => {
    stopped = true;
    ctrl?.abort();
  };
}
