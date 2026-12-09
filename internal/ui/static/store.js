// @ts-check
// Device state, the room layout, and commands. The server is the only source
// of truth: a command is shown as "in progress" until the server reports the
// new state, never drawn as done ahead of time (docs/dashboard.md 5절).

import { openStream } from './sse.js';

/**
 * @typedef {{on: boolean, current?: number, target?: number, min?: number, max?: number, speed?: string}} State
 * @typedef {{at: string, by?: string}} Change  when the state last changed while the server was up; by: "screen", "google" or empty (the wallpad, the device's own app)
 * @typedef {{until: string, minutes: number}} Timer  an off timer the server keeps (the wallpad has none for the fan)
 * @typedef {{id: string, kind: string, name: string, online: boolean, pending: boolean, state: State, changed?: Change, timer?: Timer}} Device
 * @typedef {{on?: boolean, target?: number, speed?: string}} Command
 * @typedef {{kind: string, name?: string}} Planned  a device the home has that smartria does not reach yet (kind: light, ac, purifier, camera, washer, dryer …)
 * @typedef {{id: string, name: string, devices: string[], planned?: Planned[]}} Room
 * @typedef {{rooms: Room[], favorites: string[], hidden?: string[], labels?: Record<string, string>, night?: {from: string, to: string}}} Home  hidden: device ids never drawn; labels: words on a device's button in place of its name
 * @typedef {{cmd: Command, at: number, seenPending: boolean}} Want
 */

const SLOW_MS = 10000; // after this, say we are waiting for the wallpad
const GIVE_UP_MS = 60000;

export class Store {
  /** @param {string} token */
  constructor(token) {
    this.token = token;
    /** @type {Map<string, Device>} */
    this.devices = new Map();
    /** @type {Map<string, Want>} commands sent and not yet settled */
    this.wants = new Map();
    /** @type {Map<string, number>} when a command last finished well, by device id */
    this.done = new Map();
    /** @type {Home | null} */
    this.home = null;
    this.connected = false;
    this.refused = false; // the server said the token is wrong
    this.ui = ''; // the screen files' version, from the first hello event
    /** @type {Date | null} */
    this.lastUpdate = null;
    /** @type {Set<(ids: string[] | null) => void>} null means "everything" */
    this.listeners = new Set();
    /** @type {Set<(msg: string) => void>} */
    this.notices = new Set();
    setInterval(() => this.sweep(), 1000);
  }

  /** @param {(ids: string[] | null) => void} fn */
  subscribe(fn) { this.listeners.add(fn); }
  /** @param {(msg: string) => void} fn */
  onNotice(fn) { this.notices.add(fn); }
  /** @param {string[] | null} ids */
  emit(ids) { for (const fn of this.listeners) fn(ids); }
  /** @param {string} msg */
  notice(msg) { for (const fn of this.notices) fn(msg); }

  /** @param {string} path @param {RequestInit} [init] */
  async api(path, init = {}) {
    const res = await fetch(path, {
      ...init,
      headers: { Authorization: 'Bearer ' + this.token, 'Content-Type': 'application/json' },
      cache: 'no-store',
    });
    if (!res.ok) throw new Error(path + ': HTTP ' + res.status);
    return res.json();
  }

  async loadHome() {
    try {
      this.home = await this.api('/api/home');
    } catch (e) {
      this.home = null; // the screen falls back to grouping by kind
    }
    this.emit(null);
  }

  connect() {
    openStream('/api/events', this.token, {
      onOpen: () => {
        this.connected = true;
        this.refused = false;
        this.emit(null);
      },
      onEvent: (type, data) => {
        if (type === 'hello') {
          // the screen files this page loaded with; a new deploy brings others
          const ui = JSON.parse(data).ui || '';
          if (this.ui && ui && ui !== this.ui) location.reload();
          else this.ui = ui;
          return;
        }
        if (type !== 'device') return;
        /** @type {Device} */
        const d = JSON.parse(data);
        this.devices.set(d.id, d);
        this.lastUpdate = new Date();
        this.settle(d);
        this.emit([d.id]);
      },
      onClose: ({ status }) => {
        this.connected = false;
        this.refused = status === 401; // shown in the banner, not as a notice on every retry
        this.emit(null);
      },
    });
  }

  /**
   * @param {string} id
   * @param {Command} cmd
   */
  async command(id, cmd) {
    this.wants.set(id, { cmd, at: Date.now(), seenPending: false });
    this.emit([id]);
    try {
      const r = await this.api('/api/devices/' + encodeURIComponent(id) + '/command', {
        method: 'POST',
        body: JSON.stringify(cmd),
      });
      const w = this.wants.get(id);
      if (w && r.device && r.device.pending) w.seenPending = true;
    } catch (e) {
      this.wants.delete(id);
      this.notice(this.name(id) + ': 명령을 보내지 못했어요');
      this.emit([id]);
    }
  }

  /**
   * Sets the device's off timer, or removes it (minutes 0). With a speed, a
   * fan that is off starts at that speed; that start is followed like any
   * other command.
   * @param {string} id @param {number} minutes @param {string} [speed]
   */
  async timer(id, minutes, speed) {
    const d = this.devices.get(id);
    const starting = !!speed && !!d && !d.state.on;
    if (starting) {
      this.wants.set(id, { cmd: { speed }, at: Date.now(), seenPending: false });
      this.emit([id]);
    }
    try {
      const r = await this.api('/api/devices/' + encodeURIComponent(id) + '/timer', {
        method: 'POST',
        body: JSON.stringify({ minutes, speed: starting ? speed : '' }),
      });
      const w = this.wants.get(id);
      if (starting && w && r.device && r.device.pending) w.seenPending = true;
    } catch (e) {
      if (starting) this.wants.delete(id);
      this.notice(this.name(id) + ': 타이머를 맞추지 못했어요');
      this.emit([id]);
    }
  }

  /** Decides whether a command in flight is done, given a new device state. @param {Device} d */
  settle(d) {
    const w = this.wants.get(d.id);
    if (!w) return;
    if (d.pending) {
      w.seenPending = true;
      return;
    }
    // A feeder looks the same before and after feeding, so only a finished
    // run (pending seen, then cleared) settles it.
    const ok = isFeeder(d) ? w.seenPending : matches(d, w.cmd);
    if (ok) {
      this.wants.delete(d.id);
      this.done.set(d.id, Date.now()); // success shows on the control itself; notices are for failures
    } else if (w.seenPending) {
      // the server finished with the command and the state did not change
      this.wants.delete(d.id);
      this.notice(d.name + ': 바뀌지 않았어요. 다시 해 보세요');
    }
  }

  sweep() {
    const now = Date.now();
    for (const [id, w] of this.wants) {
      if (now - w.at > GIVE_UP_MS) {
        this.wants.delete(id);
        this.notice(this.name(id) + ': 응답이 없어요');
        this.emit([id]);
      } else if (now - w.at > SLOW_MS && now - w.at < SLOW_MS + 1000) {
        this.emit([id]); // switch the label to "waiting for the wallpad"
      }
    }
  }

  /** @param {string} id */
  name(id) { return this.devices.get(id)?.name ?? id; }

  /**
   * What the screen should say about a device right now.
   * @param {string} id
   * @returns {{busy: boolean, slow: boolean, want?: Command}}
   */
  progress(id) {
    const d = this.devices.get(id);
    const w = this.wants.get(id);
    const busy = !!(w || d?.pending);
    return { busy, slow: !!w && Date.now() - w.at > SLOW_MS, want: w?.cmd };
  }
}

/**
 * Whether the device now shows what the command asked for.
 * @param {Device} d
 * @param {Command} cmd
 */
export function matches(d, cmd) {
  if (cmd.on !== undefined && d.state.on !== cmd.on) return false;
  if (cmd.target !== undefined && d.state.target !== cmd.target) return false;
  if (cmd.speed && d.state.speed !== cmd.speed) return false;
  return true;
}

/** @param {{id: string}} d */
export function isFeeder(d) { return d.id.startsWith('feeder'); }
