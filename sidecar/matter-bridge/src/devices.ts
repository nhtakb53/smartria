// smartria 기기 하나를 Matter 브리지 엔드포인트 하나로 옮기는 어댑터.
//
// 상태 흐름
// - 서버 상태(SSE, 명령 응답) -> update() -> Matter 속성. 로컬 쓰기라 명령으로 되돌아가지 않는다.
// - Matter 컨트롤러의 쓰기(원격) -> request() -> 잠깐 모았다가 서버에 명령.
//   명령은 몇 초 뒤에 실제로 적용되므로 보낸 값을 낙관적으로 보여 주고, 서버가 확인하거나 유지 시간이 지나면 서버 값으로 돌아간다.
// - 브리지가 보는 상태는 벽 스위치 때문에 최대 폴링 간격만큼 늦을 수 있다. 그래서 같은 값 요청도 서버로 넘긴다.
//   서버는 조명과 난방을 바로 보내고(값 자체라 같은 값이어도 해가 없다), 환기는 기기를 읽어 이미 그 상태면 보내지 않는다.
//   on/off는 속성 변경 이벤트가 같은 값이면 나오지 않으므로 명령 자체(On, Off, Toggle 등)를 가로챈다.

import { createHash } from "node:crypto";
import { Endpoint, type ActionContext } from "@matter/main";
import { BridgedDeviceBasicInformationServer } from "@matter/main/behaviors/bridged-device-basic-information";
import { FanControlServer } from "@matter/main/behaviors/fan-control";
import { OnOffServer } from "@matter/main/behaviors/on-off";
import { ThermostatServer } from "@matter/main/behaviors/thermostat";
import { ThermostatUserInterfaceConfigurationServer } from "@matter/main/behaviors/thermostat-user-interface-configuration";
import { FanControl } from "@matter/main/clusters/fan-control";
import { Thermostat } from "@matter/main/clusters/thermostat";
import { ThermostatUserInterfaceConfiguration } from "@matter/main/clusters/thermostat-user-interface-configuration";
import { FanDevice } from "@matter/main/devices/fan";
import { OnOffLightDevice } from "@matter/main/devices/on-off-light";
import { OnOffPlugInUnitDevice } from "@matter/main/devices/on-off-plug-in-unit";
import { ThermostatDevice } from "@matter/main/devices/thermostat";
import { StatusResponse } from "@matter/main/types";
import type { Command, Device, FanSpeed } from "./api.js";
import { errorText, log } from "./log.js";

export interface AdapterContext {
    /** 서버에 명령을 보낸다. 서버가 돌려준 기기 상태가 있으면 준다 */
    send(id: string, command: Command): Promise<Device | undefined>;
}

export const SUPPORTED_KINDS = ["light", "heater", "fan", "switch"] as const;

// ---------------------------------------------------------------------------
// 공통 도구

/** 원격(컨트롤러)에서 온 변경인지. 우리가 endpoint.set()으로 바꾼 것은 offline 컨텍스트다 */
function isRemote(context: ActionContext | undefined) {
    return context !== undefined && context.offline !== true;
}

/** Matter 문자열 속성은 32바이트(UTF-8)까지다. 한글은 글자당 3바이트 */
function fitBytes(text: string, max = 32) {
    let out = "";
    for (const ch of text) {
        if (Buffer.byteLength(out + ch, "utf8") > max) break;
        out += ch;
    }
    return out;
}

/** 엔드포인트 id. 저장소에서 엔드포인트 번호를 찾는 열쇠라서 기기 id가 같으면 번호도 같다 */
export function endpointIdFor(device: Device) {
    return `${device.kind}_${device.id}`.replace(/[^A-Za-z0-9_-]/g, "_");
}

/** BridgedDeviceBasicInformation.uniqueId. 기기 id에서 만들어 재시작해도 같다 */
function uniqueIdFor(device: Device) {
    const readable = `smartria-${device.id}`;
    if (/^[\x20-\x7e]{1,32}$/.test(readable)) return readable;
    return createHash("sha256").update(`smartria:${device.id}`).digest("hex").slice(0, 32);
}

function initialBasicInfo(device: Device, product: string) {
    return {
        vendorName: "smartria",
        productName: product,
        nodeLabel: fitBytes(device.name || device.id),
        serialNumber: fitBytes(device.id),
        uniqueId: uniqueIdFor(device),
        reachable: device.online,
    };
}

function basicInfo(device: Device) {
    return { nodeLabel: fitBytes(device.name || device.id), reachable: device.online };
}

function bool(value: unknown, fallback = false) {
    return typeof value === "boolean" ? value : fallback;
}

function num(value: unknown, fallback: number) {
    return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}

function clamp(value: number, min: number, max: number) {
    return Math.min(max, Math.max(min, value));
}

// ---------------------------------------------------------------------------
// on/off 명령 가로채기
//
// matter.js는 속성 값이 실제로 바뀔 때만 onOff$Changed를 낸다. 브리지가 꺼짐으로 알고 있는 불에 Off가 오면
// 아무 이벤트도 없어서 서버까지 가지 않는다. 그래서 명령 처리기를 덮어써서 받은 명령을 그대로 어댑터에 알린다.
// Toggle, OffWithEffect, OnWithTimedOff 등도 내부에서 on()/off()를 부르므로 함께 잡힌다.

/** 엔드포인트 id -> 컨트롤러가 보낸 on/off 명령을 받는 함수 */
const onOffCommands = new Map<string, (on: boolean) => void>();

/** 조명과 콘센트(스위치)용. 두 기기 타입 모두 OnOff에 Lighting 기능이 필수다 */
class LightingOnOffServer extends OnOffServer.with("Lighting") {
    override async on() {
        await super.on();
        onOffCommands.get(this.endpoint.id)?.(true);
    }

    override async off() {
        await super.off();
        onOffCommands.get(this.endpoint.id)?.(false);
    }
}

class FanOnOffServer extends OnOffServer {
    override async on() {
        await super.on();
        onOffCommands.get(this.endpoint.id)?.(true);
    }

    override async off() {
        await super.off();
        onOffCommands.get(this.endpoint.id)?.(false);
    }
}

// ---------------------------------------------------------------------------
// 어댑터 공통 부분

interface Planned<S> {
    command: Command;
    expect: Partial<S>;
}

export abstract class BridgedDevice<S extends object = object> {
    abstract readonly endpoint: Endpoint;
    /** 컨트롤러 쓰기를 모으는 시간. 슬라이더나 +/- 연타를 명령 하나로 만든다 */
    protected abstract readonly debounceMs: number;
    /** 서버가 확인하지 않아도 낙관 값을 유지하는 시간 */
    protected abstract readonly holdMs: number;

    #server: Device;
    #sent: Partial<S> = {};
    #sentUntil = 0;
    #outbox: Partial<S> = {};
    #flushTimer?: NodeJS.Timeout;
    #holdTimer?: NodeJS.Timeout;
    #renderQueued = false;
    #renderChain: Promise<void> = Promise.resolve();
    #sendChain: Promise<void> = Promise.resolve();
    #closed = false;

    constructor(
        device: Device,
        protected readonly ctx: AdapterContext,
    ) {
        this.#server = device;
    }

    get id() {
        return this.#server.id;
    }

    get kind() {
        return this.#server.kind;
    }

    get device() {
        return this.#server;
    }

    /** 서버 상태를 S로 읽는다 */
    protected abstract parse(state: Record<string, unknown>): S;
    /**
     * 요청을 명령 목록으로 바꾼다. 브리지가 아는 상태와 같아도 보낸다.
     * 브리지 상태는 늦을 수 있어서, 보낼지 말지는 서버가 정한다.
     */
    protected abstract plan(changes: Partial<S>): Planned<S>[];
    /** 보여 줄 상태를 Matter 속성에 쓴다 */
    protected abstract render(view: S, device: Device): Promise<void>;
    /** 컨트롤러 쓰기 이벤트를 연결한다 */
    protected abstract listen(): void;
    protected abstract describe(state: S): string;

    /** 서버 상태 + 보낸 명령 + 아직 안 보낸 요청 */
    protected get view(): S {
        return { ...this.parse(this.#server.state), ...this.#sent, ...this.#outbox };
    }

    /** 엔드포인트를 브리지에 붙인 뒤 한 번 부른다 */
    async attach() {
        this.listen();
        await this.#renderNow();
    }

    /** 서버에서 온 상태 */
    update(device: Device) {
        if (this.#closed) return;
        const before = this.#server;
        this.#server = device;
        const actual = this.parse(device.state);

        // 서버가 확인한 값은 낙관 목록에서 뺀다
        for (const key of Object.keys(this.#sent) as (keyof S)[]) {
            if (actual[key] === this.#sent[key]) delete this.#sent[key];
        }
        if (!device.pending && Date.now() >= this.#sentUntil) this.#sent = {};

        if (
            before.online !== device.online ||
            before.pending !== device.pending ||
            before.name !== device.name ||
            JSON.stringify(this.parse(before.state)) !== JSON.stringify(actual)
        ) {
            const flags = `${device.online ? "" : " offline"}${device.pending ? " pending" : ""}`;
            log.info(`upd ${device.id} ${this.describe(actual)}${flags}`);
        }

        this.scheduleRender();
        this.#armHold();
    }

    /** SSE가 오래 끊겼을 때 */
    markUnreachable() {
        if (this.#closed || !this.#server.online) return;
        this.#server = { ...this.#server, online: false };
        this.scheduleRender();
    }

    /** 컨트롤러가 바꾼 값. 잠깐 모았다가 보낸다 */
    protected request(patch: Partial<S>) {
        if (this.#closed) return;
        Object.assign(this.#outbox, patch);
        clearTimeout(this.#flushTimer);
        this.#flushTimer = setTimeout(() => this.#flush(), this.debounceMs);
        this.scheduleRender();
    }

    #flush() {
        const changes = this.#outbox;
        this.#outbox = {};
        this.#sendChain = this.#sendChain.then(() => this.#send(changes));
    }

    async #send(changes: Partial<S>) {
        if (this.#closed) return;
        const planned = this.plan(changes);
        if (planned.length === 0) {
            this.scheduleRender();
            return;
        }
        for (const { command, expect } of planned) {
            if (this.#closed) return;
            Object.assign(this.#sent, expect);
            this.#sentUntil = Date.now() + this.holdMs;
            const text = JSON.stringify(command);
            try {
                const device = await this.ctx.send(this.id, command);
                log.info(`cmd ${this.id} ${text} ok`);
                if (device) this.update(device);
            } catch (e) {
                log.warn(`cmd ${this.id} ${text} 실패: ${errorText(e)}`);
                // 실패한 명령의 낙관 값을 버리고 서버 값으로 되돌린다
                for (const key of Object.keys(expect) as (keyof S)[]) {
                    if (this.#sent[key] === expect[key]) delete this.#sent[key];
                }
                this.scheduleRender();
            }
        }
        this.#armHold();
    }

    /** 낙관 값 유지 시간이 끝나면 다시 그린다. 서버가 아직 pending이면 조금 더 기다린다 */
    #armHold() {
        if (this.#holdTimer || Object.keys(this.#sent).length === 0) return;
        const wait = Math.max(this.#sentUntil - Date.now(), 0) + 50;
        this.#holdTimer = setTimeout(() => {
            this.#holdTimer = undefined;
            if (this.#closed || Object.keys(this.#sent).length === 0) return;
            if (Date.now() < this.#sentUntil) return this.#armHold();
            if (this.#server.pending && Date.now() < this.#sentUntil + this.holdMs) {
                this.#holdTimer = setTimeout(() => {
                    this.#holdTimer = undefined;
                    this.#armHold();
                }, 2_000);
                return;
            }
            const dropped = JSON.stringify(this.#sent);
            this.#sent = {};
            log.warn(`hold ${this.id} 서버가 ${dropped}를 확인하지 않아 서버 값으로 되돌린다`);
            this.scheduleRender();
        }, wait);
    }

    /** 렌더는 기기마다 한 줄로 세우고, 실행할 때의 최신 상태를 쓴다 */
    protected scheduleRender() {
        if (this.#renderQueued || this.#closed) return;
        this.#renderQueued = true;
        this.#renderChain = this.#renderChain.then(async () => {
            // 컨트롤러 쓰기 트랜잭션이 끝난 뒤에 쓰도록 한 틱 미룬다
            await new Promise(resolve => setImmediate(resolve));
            this.#renderQueued = false;
            await this.#renderNow();
        });
    }

    async #renderNow() {
        if (this.#closed) return;
        try {
            await this.render(this.view, this.#server);
        } catch (e) {
            log.warn(`render ${this.id} 실패: ${errorText(e)}`);
        }
    }

    /** 엔드포인트와 저장된 상태를 지운다(기기가 서버 목록에서 빠졌을 때) */
    async remove() {
        this.close();
        await this.#renderChain;
        await this.endpoint.delete();
    }

    close() {
        this.#closed = true;
        clearTimeout(this.#flushTimer);
        clearTimeout(this.#holdTimer);
        const id = this.endpoint.id;
        if (this.#onOffCommand && onOffCommands.get(id) === this.#onOffCommand) onOffCommands.delete(id);
    }

    #onOffCommand?: (on: boolean) => void;

    /** 컨트롤러의 on/off 명령을 값이 같아도 받는다(조명, 환기) */
    protected listenOnOffCommands(handler: (on: boolean) => void) {
        this.#onOffCommand = handler;
        onOffCommands.set(this.endpoint.id, handler);
    }
}

// ---------------------------------------------------------------------------
// 조명: OnOffLight

interface LightState {
    on: boolean;
}

const LightType = OnOffLightDevice.with(BridgedDeviceBasicInformationServer, LightingOnOffServer);

class LightAdapter extends BridgedDevice<LightState> {
    readonly endpoint: Endpoint<typeof LightType>;
    protected readonly debounceMs = 150;
    protected readonly holdMs = 15_000;

    constructor(device: Device, ctx: AdapterContext) {
        super(device, ctx);
        const s = this.parse(device.state);
        this.endpoint = new Endpoint(LightType, {
            id: endpointIdFor(device),
            bridgedDeviceBasicInformation: initialBasicInfo(device, "smartria light"),
            onOff: { onOff: s.on },
        });
    }

    protected parse(state: Record<string, unknown>): LightState {
        return { on: bool(state.on) };
    }

    protected plan(changes: Partial<LightState>): Planned<LightState>[] {
        if (changes.on === undefined) return [];
        return [{ command: { on: changes.on }, expect: { on: changes.on } }];
    }

    protected async render(view: LightState, device: Device) {
        await this.endpoint.set({
            bridgedDeviceBasicInformation: basicInfo(device),
            onOff: { onOff: view.on },
        });
    }

    protected listen() {
        // onOff 속성은 컨트롤러가 직접 쓸 수 없고 명령으로만 바뀐다
        this.listenOnOffCommands(on => this.request({ on }));
    }

    protected describe(s: LightState) {
        return `on=${s.on}`;
    }
}

// ---------------------------------------------------------------------------
// 난방: Thermostat(Heating만)

interface HeaterState {
    on: boolean;
    current: number | null;
    target: number;
    min: number;
    max: number;
}

/** 난방 전용 온도 조절기. systemMode는 Off와 Heat만 받는다 */
class HeaterThermostatServer extends ThermostatServer.with("Heating") {
    override async initialize() {
        await super.initialize();
        this.reactTo(this.events.systemMode$Changing, this.#offOrHeatOnly);
    }

    #offOrHeatOnly(mode: Thermostat.SystemMode) {
        if (mode !== Thermostat.SystemMode.Off && mode !== Thermostat.SystemMode.Heat) {
            throw new StatusResponse.ConstraintErrorError(`systemMode ${mode}는 지원하지 않는다(Off, Heat만)`);
        }
    }
}

const HeaterType = ThermostatDevice.with(
    BridgedDeviceBasicInformationServer,
    HeaterThermostatServer,
    ThermostatUserInterfaceConfigurationServer,
);

/** 섭씨 -> Matter 온도 단위(0.01도) */
const centi = (celsius: number) => Math.round(celsius * 100);

class HeaterAdapter extends BridgedDevice<HeaterState> {
    readonly endpoint: Endpoint<typeof HeaterType>;
    protected readonly debounceMs = 1_000;
    protected readonly holdMs = 30_000;

    constructor(device: Device, ctx: AdapterContext) {
        super(device, ctx);
        this.endpoint = new Endpoint(HeaterType, {
            id: endpointIdFor(device),
            bridgedDeviceBasicInformation: initialBasicInfo(device, "smartria heater"),
            thermostat: {
                controlSequenceOfOperation: Thermostat.ControlSequenceOfOperation.HeatingOnly,
                ...this.#thermostatState(this.parse(device.state)),
            },
            thermostatUserInterfaceConfiguration: {
                temperatureDisplayMode: ThermostatUserInterfaceConfiguration.TemperatureDisplayMode.Celsius,
                keypadLockout: ThermostatUserInterfaceConfiguration.KeypadLockout.NoLockout,
            },
        });
    }

    protected parse(state: Record<string, unknown>): HeaterState {
        let min = num(state.min, 5);
        let max = num(state.max, 40);
        if (min > max) [min, max] = [max, min];
        const current = typeof state.current === "number" && Number.isFinite(state.current) ? state.current : null;
        return { on: bool(state.on), current, target: num(state.target, 20), min, max };
    }

    #thermostatState(s: HeaterState) {
        const min = centi(s.min);
        const max = centi(s.max);
        return {
            systemMode: s.on ? Thermostat.SystemMode.Heat : Thermostat.SystemMode.Off,
            localTemperature: s.current === null ? null : centi(s.current),
            occupiedHeatingSetpoint: clamp(centi(s.target), min, max),
            absMinHeatSetpointLimit: min,
            minHeatSetpointLimit: min,
            maxHeatSetpointLimit: max,
            absMaxHeatSetpointLimit: max,
        };
    }

    protected plan(changes: Partial<HeaterState>): Planned<HeaterState>[] {
        const out: Planned<HeaterState>[] = [];
        if (changes.on !== undefined) {
            out.push({ command: { on: changes.on }, expect: { on: changes.on } });
        }
        if (changes.target !== undefined) {
            out.push({ command: { target: changes.target }, expect: { target: changes.target } });
        }
        return out;
    }

    protected async render(view: HeaterState, device: Device) {
        await this.endpoint.set({
            bridgedDeviceBasicInformation: basicInfo(device),
            thermostat: this.#thermostatState(view),
        });
    }

    protected listen() {
        const events = this.endpoint.events.thermostat;
        events.systemMode$Changed.on((mode, _old, context) => {
            if (isRemote(context)) this.request({ on: mode !== Thermostat.SystemMode.Off });
        });
        // 쓰기와 SetpointRaiseLower 명령 모두 여기로 온다
        events.occupiedHeatingSetpoint$Changed.on((value, _old, context) => {
            if (!isRemote(context)) return;
            const { min, max } = this.view;
            this.request({ target: clamp(Math.round(value / 100), Math.ceil(min), Math.floor(max)) });
        });
    }

    protected describe(s: HeaterState) {
        return `on=${s.on} current=${s.current ?? "-"} target=${s.target}`;
    }
}

// ---------------------------------------------------------------------------
// 환기: Fan(FanControl MultiSpeed+Step, OnOff)

interface FanState {
    on: boolean;
    speed: FanSpeed;
}

const SPEEDS: FanSpeed[] = ["low", "medium", "high"];
const SPEED_PERCENT: Record<FanSpeed, number> = { low: 33, medium: 66, high: 100 };
const SPEED_MODE: Record<FanSpeed, FanControl.FanMode> = {
    low: FanControl.FanMode.Low,
    medium: FanControl.FanMode.Medium,
    high: FanControl.FanMode.High,
};

function speedFromPercent(percent: number): FanSpeed {
    if (percent <= 33) return "low";
    if (percent <= 66) return "medium";
    return "high";
}

/** 3단 팬. Auto 계열 모드는 거절하고 Step 명령은 speedSetting을 한 단씩 옮긴다 */
class BridgeFanControlServer extends FanControlServer.with("MultiSpeed", "Step") {
    override initialize() {
        super.initialize();
        this.reactTo(this.events.fanMode$Changing, this.#noAutoMode);
    }

    #noAutoMode(mode: FanControl.FanMode) {
        if (mode === FanControl.FanMode.Auto || mode === FanControl.FanMode.Smart) {
            throw new StatusResponse.ConstraintErrorError(`fanMode ${mode}는 지원하지 않는다`);
        }
    }

    override step({ direction, wrap, lowestOff }: FanControl.StepRequest) {
        const lowest = (lowestOff ?? true) ? 0 : 1;
        const max = this.state.speedMax;
        const current = this.state.speedSetting ?? this.state.speedCurrent;
        let next = direction === FanControl.StepDirection.Increase ? current + 1 : current - 1;
        if (next > max) next = wrap ? lowest : max;
        if (next < lowest) next = wrap ? max : lowest;
        this.state.speedSetting = next;
    }
}

const FanType = FanDevice.with(BridgedDeviceBasicInformationServer, FanOnOffServer, BridgeFanControlServer);

class FanAdapter extends BridgedDevice<FanState> {
    readonly endpoint: Endpoint<typeof FanType>;
    protected readonly debounceMs = 700;
    protected readonly holdMs = 30_000;

    constructor(device: Device, ctx: AdapterContext) {
        super(device, ctx);
        const s = this.parse(device.state);
        this.endpoint = new Endpoint(FanType, {
            id: endpointIdFor(device),
            bridgedDeviceBasicInformation: initialBasicInfo(device, "smartria fan"),
            onOff: { onOff: s.on },
            fanControl: {
                fanModeSequence: FanControl.FanModeSequence.OffLowMedHigh,
                speedMax: SPEEDS.length,
                ...this.#fanState(s, null),
            },
        });
    }

    protected parse(state: Record<string, unknown>): FanState {
        const speed = SPEEDS.includes(state.speed as FanSpeed) ? (state.speed as FanSpeed) : "medium";
        return { on: bool(state.on), speed };
    }

    /** keepPercent: 컨트롤러가 쓴 퍼센트가 같은 단을 가리키면 그대로 둔다(슬라이더와 싸우지 않게) */
    #fanState(s: FanState, keepPercent: number | null) {
        const level = s.on ? SPEEDS.indexOf(s.speed) + 1 : 0;
        const percent = s.on ? SPEED_PERCENT[s.speed] : 0;
        const keep = s.on && keepPercent !== null && keepPercent > 0 && speedFromPercent(keepPercent) === s.speed;
        return {
            fanMode: s.on ? SPEED_MODE[s.speed] : FanControl.FanMode.Off,
            percentSetting: keep ? keepPercent : percent,
            percentCurrent: percent,
            speedSetting: level,
            speedCurrent: level,
        };
    }

    protected plan(changes: Partial<FanState>): Planned<FanState>[] {
        if (changes.on === false) {
            return [{ command: { on: false }, expect: { on: false } }];
        }
        if (changes.speed !== undefined) {
            // 단을 정하면 서버가 팬도 켠다
            return [{ command: { speed: changes.speed }, expect: { on: true, speed: changes.speed } }];
        }
        if (changes.on === true) {
            return [{ command: { on: true }, expect: { on: true } }];
        }
        return [];
    }

    protected async render(view: FanState, device: Device) {
        await this.endpoint.set({
            bridgedDeviceBasicInformation: basicInfo(device),
            onOff: { onOff: view.on },
            fanControl: this.#fanState(view, this.endpoint.state.fanControl.percentSetting),
        });
    }

    protected listen() {
        const fan = this.endpoint.events.fanControl;
        this.listenOnOffCommands(on => this.request({ on }));
        // 아래 속성 쓰기는 값이 같으면 이벤트가 없다. 그 경우는 다음 폴링까지 늦을 수 있다
        fan.fanMode$Changed.on((mode, _old, context) => {
            if (!isRemote(context)) return;
            switch (mode) {
                case FanControl.FanMode.Off:
                    return this.request({ on: false });
                case FanControl.FanMode.Low:
                    return this.request({ on: true, speed: "low" });
                case FanControl.FanMode.Medium:
                    return this.request({ on: true, speed: "medium" });
                case FanControl.FanMode.High:
                case FanControl.FanMode.On: // 명세: On은 High로 처리한다. Google이 퍼센트 앞에 보낸다
                    return this.request({ on: true, speed: "high" });
                default:
                    return this.scheduleRender();
            }
        });
        fan.percentSetting$Changed.on((percent, _old, context) => {
            if (!isRemote(context)) return;
            if (percent === null) return this.scheduleRender();
            this.request(percent === 0 ? { on: false } : { on: true, speed: speedFromPercent(percent) });
        });
        fan.speedSetting$Changed.on((level, _old, context) => {
            if (!isRemote(context)) return;
            if (level === null) return this.scheduleRender();
            const speed = SPEEDS[clamp(level, 1, SPEEDS.length) - 1];
            this.request(level === 0 ? { on: false } : { on: true, speed });
        });
    }

    protected describe(s: FanState) {
        return `on=${s.on} speed=${s.speed}`;
    }
}

// ---------------------------------------------------------------------------
// 스위치(PC 켜기 등): OnOffPlugInUnit
//
// 서버의 "switch"는 켜기만 되는 기기도 있다(PC 켜기는 Wake-on-LAN이라 끌 수 없다).
// 끄기가 거절되면 공통 부분이 낙관 값을 버리고 서버 값(켜짐)으로 되돌린다.

const SwitchType = OnOffPlugInUnitDevice.with(BridgedDeviceBasicInformationServer, LightingOnOffServer);

class SwitchAdapter extends BridgedDevice<LightState> {
    readonly endpoint: Endpoint<typeof SwitchType>;
    protected readonly debounceMs = 150;
    // PC가 켜지는 데 1~2분 걸린다. 그동안 서버가 pending으로 켜짐을 보여 준다
    protected readonly holdMs = 15_000;

    constructor(device: Device, ctx: AdapterContext) {
        super(device, ctx);
        const s = this.parse(device.state);
        this.endpoint = new Endpoint(SwitchType, {
            id: endpointIdFor(device),
            bridgedDeviceBasicInformation: initialBasicInfo(device, "smartria switch"),
            onOff: { onOff: s.on },
        });
    }

    protected parse(state: Record<string, unknown>): LightState {
        return { on: bool(state.on) };
    }

    protected plan(changes: Partial<LightState>): Planned<LightState>[] {
        if (changes.on === undefined) return [];
        return [{ command: { on: changes.on }, expect: { on: changes.on } }];
    }

    protected async render(view: LightState, device: Device) {
        await this.endpoint.set({
            bridgedDeviceBasicInformation: basicInfo(device),
            onOff: { onOff: view.on },
        });
    }

    protected listen() {
        this.listenOnOffCommands(on => this.request({ on }));
    }

    protected describe(s: LightState) {
        return `on=${s.on}`;
    }
}

// ---------------------------------------------------------------------------

export function createAdapter(device: Device, ctx: AdapterContext): BridgedDevice | undefined {
    switch (device.kind) {
        case "light":
            return new LightAdapter(device, ctx);
        case "heater":
            return new HeaterAdapter(device, ctx);
        case "fan":
            return new FanAdapter(device, ctx);
        case "switch":
            return new SwitchAdapter(device, ctx);
        default:
            return undefined;
    }
}
