// smartria Go 서버의 로컬 HTTP API 클라이언트.

import { errorText, log } from "./log.js";

export type FanSpeed = "low" | "medium" | "high";

export interface Device {
    id: string;
    kind: string;
    name: string;
    online: boolean;
    pending: boolean;
    state: Record<string, unknown>;
}

export type Command = Record<string, boolean | number | string>;

/**
 * GET /api/devices 결과. complete가 false면 서버가 막 켜져서 아직 모든 기기를 내보내지 못한 것이다.
 * 이때 목록에 없는 기기는 늦는 것일 뿐이라 빠진 기기로 보면 안 된다. 값이 없는 옛 서버는 완전한 목록으로 본다.
 */
export interface DeviceList {
    devices: Device[];
    complete: boolean;
}

/** 서버가 명령을 거절했거나 응답이 이상할 때 */
export class CommandError extends Error {}

const LIST_TIMEOUT_MS = 10_000;
const COMMAND_TIMEOUT_MS = 15_000;
// 서버는 15초마다 ping을 보낸다. 이만큼 아무것도 안 오면 끊긴 것으로 본다.
const SSE_IDLE_MS = 45_000;
// 서버는 같은 기계(127.0.0.1)에 있어서 자주 다시 붙어도 부담이 없다. 최대 간격이 길면 서버를 다시 켤 때
// 다시 붙기 전에 브리지의 '연결 끊김' 표시(20초)가 먼저 켜진다(2026-12-02 실측, 30초 → 5초).
const BACKOFF_MIN_MS = 1_000;
const BACKOFF_MAX_MS = 5_000;

export interface ClientOptions {
    backoffMinMs?: number;
    backoffMaxMs?: number;
}

function isDevice(value: unknown): value is Device {
    if (typeof value !== "object" || value === null) return false;
    const d = value as Record<string, unknown>;
    return (
        typeof d.id === "string" &&
        typeof d.kind === "string" &&
        typeof d.name === "string" &&
        typeof d.state === "object" &&
        d.state !== null
    );
}

function normalize(d: Device): Device {
    return { ...d, online: d.online !== false, pending: d.pending === true };
}

function sleep(ms: number, signal: AbortSignal) {
    return new Promise<void>(resolve => {
        if (signal.aborted) return resolve();
        const timer = setTimeout(done, ms);
        function done() {
            clearTimeout(timer);
            signal.removeEventListener("abort", done);
            resolve();
        }
        signal.addEventListener("abort", done, { once: true });
    });
}

export interface EventHandlers {
    /** SSE가 열린 직후. 여기서 실패하면 다시 연결한다 */
    onConnect(): Promise<void>;
    onDevice(device: Device): void;
    onDisconnect(reason: string): void;
}

export class SmartriaClient {
    readonly #backoffMin: number;
    readonly #backoffMax: number;

    constructor(
        readonly baseUrl: string,
        private readonly token: string,
        options: ClientOptions = {},
    ) {
        this.#backoffMin = options.backoffMinMs ?? BACKOFF_MIN_MS;
        this.#backoffMax = options.backoffMaxMs ?? BACKOFF_MAX_MS;
    }

    #headers(extra: Record<string, string> = {}) {
        const headers: Record<string, string> = { ...extra };
        if (this.token) headers.Authorization = `Bearer ${this.token}`;
        return headers;
    }

    async listDevices(): Promise<DeviceList> {
        const res = await fetch(`${this.baseUrl}/api/devices`, {
            headers: this.#headers({ Accept: "application/json" }),
            signal: AbortSignal.timeout(LIST_TIMEOUT_MS),
        });
        if (!res.ok) throw new Error(`GET /api/devices HTTP ${res.status}`);
        const body = (await res.json()) as { devices?: unknown; complete?: unknown };
        if (!Array.isArray(body.devices)) throw new Error("GET /api/devices 응답에 devices 배열이 없다");
        return { devices: body.devices.filter(isDevice).map(normalize), complete: body.complete !== false };
    }

    /** 명령을 보내고 서버가 돌려준 기기 상태를 받는다 */
    async command(id: string, command: Command): Promise<Device | undefined> {
        const res = await fetch(`${this.baseUrl}/api/devices/${encodeURIComponent(id)}/command`, {
            method: "POST",
            headers: this.#headers({ "Content-Type": "application/json", Accept: "application/json" }),
            body: JSON.stringify(command),
            signal: AbortSignal.timeout(COMMAND_TIMEOUT_MS),
        });
        let body: { ok?: boolean; device?: unknown; error?: string } = {};
        try {
            body = (await res.json()) as typeof body;
        } catch {
            // 본문이 JSON이 아니면 상태 코드로만 판단한다
        }
        if (!res.ok) throw new CommandError(`HTTP ${res.status}${body.error ? ` ${body.error}` : ""}`);
        return isDevice(body.device) ? normalize(body.device) : undefined;
    }

    /** SSE를 계속 받는다. 끊기면 간격을 늘려 가며 다시 붙는다. signal로 멈춘다 */
    async runEvents(handlers: EventHandlers, signal: AbortSignal) {
        let backoff = this.#backoffMin;
        while (!signal.aborted) {
            const ac = new AbortController();
            const stop = () => ac.abort();
            signal.addEventListener("abort", stop, { once: true });
            let idle: NodeJS.Timeout | undefined;
            const kick = () => {
                clearTimeout(idle);
                idle = setTimeout(() => ac.abort(new Error(`${SSE_IDLE_MS / 1000}초 동안 데이터 없음`)), SSE_IDLE_MS);
            };
            try {
                const res = await fetch(`${this.baseUrl}/api/events`, {
                    headers: this.#headers({ Accept: "text/event-stream", "Cache-Control": "no-cache" }),
                    signal: ac.signal,
                });
                if (!res.ok || !res.body) throw new Error(`GET /api/events HTTP ${res.status}`);
                kick();
                await handlers.onConnect();
                // 붙는 데 성공했으면 간격을 처음으로 돌린다. 예전에는 기기 이벤트가 와야 돌렸는데,
                // 조용할 때는 ping(주석 줄)만 와서 늘어난 간격이 남아 있었다.
                backoff = this.#backoffMin;
                for await (const message of parseSse(res.body, kick)) {
                    if (message.event !== "device") continue;
                    let parsed: unknown;
                    try {
                        parsed = JSON.parse(message.data);
                    } catch {
                        log.warn(`SSE device 이벤트의 JSON을 읽지 못했다: ${message.data.slice(0, 120)}`);
                        continue;
                    }
                    if (isDevice(parsed)) handlers.onDevice(normalize(parsed));
                }
                throw new Error("서버가 연결을 닫았다");
            } catch (e) {
                if (signal.aborted) break;
                const reason = ac.signal.aborted && ac.signal.reason instanceof Error ? ac.signal.reason : e;
                handlers.onDisconnect(errorText(reason));
            } finally {
                clearTimeout(idle);
                signal.removeEventListener("abort", stop);
                ac.abort();
            }
            await sleep(backoff, signal);
            backoff = Math.min(backoff * 2, this.#backoffMax);
        }
    }
}

interface SseMessage {
    event: string;
    data: string;
}

/** text/event-stream 본문을 메시지 단위로 나눈다. 주석 줄(: ping)도 kick으로 알린다 */
async function* parseSse(body: ReadableStream<Uint8Array>, kick: () => void): AsyncGenerator<SseMessage> {
    const decoder = new TextDecoder();
    let buffer = "";
    let event = "";
    let data: string[] = [];
    for await (const chunk of body) {
        kick();
        buffer += decoder.decode(chunk, { stream: true });
        let newline: number;
        while ((newline = buffer.indexOf("\n")) >= 0) {
            let line = buffer.slice(0, newline);
            buffer = buffer.slice(newline + 1);
            if (line.endsWith("\r")) line = line.slice(0, -1);

            if (line === "") {
                if (data.length > 0) yield { event: event || "message", data: data.join("\n") };
                event = "";
                data = [];
                continue;
            }
            if (line.startsWith(":")) continue;

            const colon = line.indexOf(":");
            const field = colon < 0 ? line : line.slice(0, colon);
            let value = colon < 0 ? "" : line.slice(colon + 1);
            if (value.startsWith(" ")) value = value.slice(1);
            if (field === "event") event = value;
            else if (field === "data") data.push(value);
        }
    }
}
