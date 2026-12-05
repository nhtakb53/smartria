// @ts-check
// On a Cast device (Nest Hub) the page must start the Cast receiver SDK, or
// the Hub closes it. Settings follow the hubcheck measurements
// (docs/research/04-hubcheck-results.md): touch app, no idle timeout, no
// media player, and the media touch overlay hidden.

const SDK = 'https://www.gstatic.com/cast/sdk/libs/caf_receiver/v3/cast_receiver_framework.js';

export function startCast() {
  if (!/CrKey/.test(navigator.userAgent)) return;
  const s = document.createElement('script');
  s.src = SDK;
  s.onload = () => {
    const w = /** @type {any} */ (window);
    const ctx = w.cast.framework.CastReceiverContext.getInstance();
    const opts = new w.cast.framework.CastReceiverOptions();
    opts.disableIdleTimeout = true;
    opts.touchScreenOptimizedApp = true;
    opts.skipPlayersLoad = true;
    opts.statusText = 'smartria';
    ctx.start(opts);
    const hide = () => document.querySelectorAll('touch-controls').forEach((el) => /** @type {HTMLElement} */ (el).style.setProperty('display', 'none', 'important'));
    hide();
    new MutationObserver(hide).observe(document.body, { childList: true, subtree: true });
  };
  document.head.append(s);
}
