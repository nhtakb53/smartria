// Matter 브리지 본체. ServerNode + Aggregator를 만들고 smartria 기기 목록과 맞춘다.

import { mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { Endpoint, ServerNode, VendorId } from "@matter/main";
import { AggregatorEndpoint } from "@matter/main/endpoints/aggregator";
import { CommandError, type Device, type DeviceList, SmartriaClient } from "./api.js";
import { type Config, loadConfig } from "./config.js";
import { type BridgedDevice, createAdapter, SUPPORTED_KINDS } from "./devices.js";
import { errorText, log, stamp } from "./log.js";

const VENDOR_ID = 0xfff1; // 테스트용 VID
const PRODUCT_ID = 0x8000; // 테스트용 PID
const PRODUCT_NAME = "smartria bridge";
const SOFTWARE_VERSION = "0.1.0";
const DEVICE_CACHE = "smartria-devices.json";
// SSE가 이만큼 끊겨 있으면 모든 기기를 연결 끊김(reachable=false)으로 표시한다
const UNREACHABLE_AFTER_MS = 20_000;
// 서버 목록에서 빠진 기기는 바로 지우지 않고 연결 끊김으로 두다가 이 시간이 지나면 지운다.
// 지우면 Google Home에서도 기기와 방 배정, 루틴 연결이 사라지기 때문이다.
const REMOVE_AFTER_MS = 24 * 60 * 60 * 1000;
// SSE가 붙어 있는 동안에도 가끔 전체 목록을 다시 받아 추가/삭제를 맞춘다
const RELIST_INTERVAL_MS = 10 * 60 * 1000;

interface DeviceCache {
    devices: Device[];
    /** 기기 id -> 서버 목록에서 처음 빠진 시각(ms) */
    missingSince: Record<string, number>;
}

function isSupported(device: Device) {
    return (SUPPORTED_KINDS as readonly string[]).includes(device.kind);
}

class Bridge {
    #adapters = new Map<string, BridgedDevice>();
    #missingSince: Map<string, number>;
    #chain: Promise<void> = Promise.resolve();
    #unreachableTimer?: NodeJS.Timeout;
    #relistTimer?: NodeJS.Timeout;
    #connected = false;
    #skippedKinds = new Set<string>();
    #lastCache = "";

    constructor(
        private readonly aggregator: Endpoint<typeof AggregatorEndpoint>,
        private readonly client: SmartriaClient,
        private readonly config: Config,
        private readonly cachePath: string,
        missingSince: Record<string, number>,
    ) {
        this.#missingSince = new Map(Object.entries(missingSince));
    }

    /** 구조 변경(추가/삭제)과 상태 반영을 한 줄로 세운다 */
    #enqueue(job: () => Promise<void>) {
        const next = this.#chain.then(job).catch(e => log.error(`브리지 작업 실패: ${errorText(e)}`));
        this.#chain = next;
        return next;
    }

    /**
     * 기기 목록과 엔드포인트를 맞춘다. 목록에 있는 기기는 추가하거나 상태를 반영한다.
     * authoritative: 서버에서 방금 받은 전체 목록이면 true. 이때만 빠진 기기를 따진다.
     */
    reconcile(devices: Device[], authoritative: boolean) {
        return this.#enqueue(async () => {
            const wanted = new Map<string, Device>();
            for (const device of devices) {
                if (isSupported(device)) {
                    wanted.set(device.id, device);
                } else if (!this.#skippedKinds.has(device.kind)) {
                    this.#skippedKinds.add(device.kind);
                    log.warn(`지원하지 않는 종류 ${device.kind}는 건너뛴다 (예: ${device.id})`);
                }
            }

            if (authoritative && wanted.size === 0 && this.#adapters.size > 0) {
                // 서버 쪽 일시 문제로 빈 목록이 와도 기기를 빼지 않는다
                log.warn("서버가 빈 기기 목록을 줬다. 기존 기기를 그대로 둔다");
                authoritative = false;
            }

            if (authoritative) {
                const now = Date.now();
                for (const [id, adapter] of this.#adapters) {
                    const next = wanted.get(id);
                    if (next !== undefined) {
                        this.#missingSince.delete(id);
                        continue;
                    }
                    const since = this.#missingSince.get(id) ?? now;
                    if (now - since >= REMOVE_AFTER_MS) {
                        this.#missingSince.delete(id);
                        await this.#remove(adapter);
                        continue;
                    }
                    if (!this.#missingSince.has(id)) {
                        this.#missingSince.set(id, since);
                        log.warn(`${id}가 서버 목록에서 빠졌다. 연결 끊김으로 두고 24시간 뒤에도 없으면 지운다`);
                    }
                    adapter.markUnreachable();
                }
            }

            for (const device of wanted.values()) {
                let adapter = this.#adapters.get(device.id);
                if (adapter !== undefined && adapter.kind !== device.kind) {
                    // 같은 id인데 종류가 바뀌면 다른 기기로 본다
                    await this.#remove(adapter);
                    adapter = undefined;
                }
                if (adapter === undefined) await this.#add(device);
                else adapter.update(device);
            }

            if (authoritative) await this.#saveCache();
        });
    }

    onDevice(device: Device) {
        this.#markConnected();
        const adapter = this.#adapters.get(device.id);
        if (adapter !== undefined && adapter.kind === device.kind) {
            adapter.update(device);
            return;
        }
        // 처음 보는 기기는 바로 추가한다. 빠진 기기 처리는 전체 목록을 받았을 때만 한다
        void this.reconcile([device], false);
    }

    /** SSE 연결 직후. 전체 목록으로 추가/삭제를 맞춘다 */
    async onConnect() {
        const { devices, complete } = await this.client.listDevices();
        log.info(`SSE 연결됨, 기기 ${devices.length}개${complete ? "" : " (서버가 아직 모든 기기를 읽지 못함. 빠진 기기는 따지지 않는다)"}`);
        await this.reconcile(devices, complete);
        this.#markConnected();
        this.#connected = true;
        this.#relistTimer ??= setInterval(() => void this.#relist(), RELIST_INTERVAL_MS);
    }

    async #relist() {
        if (!this.#connected) return;
        try {
            const { devices, complete } = await this.client.listDevices();
            await this.reconcile(devices, complete);
        } catch (e) {
            log.warn(`기기 목록 다시 받기 실패: ${errorText(e)}`);
        }
    }

    onDisconnect(reason: string) {
        this.#connected = false;
        log.warn(`SSE 끊김: ${reason}. 다시 연결한다`);
        if (this.#unreachableTimer) return;
        this.#unreachableTimer = setTimeout(() => {
            log.warn("서버와 연결이 계속 끊겨 있어 모든 기기를 연결 끊김으로 표시한다");
            for (const adapter of this.#adapters.values()) adapter.markUnreachable();
        }, UNREACHABLE_AFTER_MS);
    }

    #markConnected() {
        clearTimeout(this.#unreachableTimer);
        this.#unreachableTimer = undefined;
    }

    async #add(device: Device) {
        const adapter = createAdapter(device, {
            send: (id, command) => this.#send(id, command),
        });
        if (adapter === undefined) return;
        await this.aggregator.add(adapter.endpoint);
        this.#adapters.set(device.id, adapter);
        await adapter.attach();
        log.info(`add ${device.id} (${device.kind}, "${device.name}") endpoint ${adapter.endpoint.number}`);
    }

    async #remove(adapter: BridgedDevice) {
        this.#adapters.delete(adapter.id);
        await adapter.remove();
        log.info(`remove ${adapter.id} (${adapter.kind})`);
    }

    async #send(id: string, command: Record<string, boolean | number | string>) {
        if (this.config.readOnly) {
            throw new CommandError("SMARTRIA_READONLY라서 보내지 않았다");
        }
        return this.client.command(id, command);
    }

    /** 지금 브리지에 있는 기기(빠진 기기 포함)를 저장한다. 서버 없이 다시 시작할 때 쓴다 */
    async #saveCache() {
        const cache: DeviceCache = {
            devices: [...this.#adapters.values()].map(a => a.device),
            missingSince: Object.fromEntries(this.#missingSince),
        };
        const body = JSON.stringify(cache, null, 2);
        if (body === this.#lastCache) return;
        try {
            const tmp = `${this.cachePath}.tmp`;
            await writeFile(tmp, body);
            await rename(tmp, this.cachePath);
            this.#lastCache = body;
        } catch (e) {
            log.warn(`기기 목록 캐시 저장 실패: ${errorText(e)}`);
        }
    }

    close() {
        clearTimeout(this.#unreachableTimer);
        clearInterval(this.#relistTimer);
        for (const adapter of this.#adapters.values()) adapter.close();
    }
}

async function readCache(path: string): Promise<DeviceCache> {
    try {
        const body = JSON.parse(await readFile(path, "utf8")) as Partial<DeviceCache>;
        return {
            devices: Array.isArray(body.devices) ? body.devices : [],
            missingSince: typeof body.missingSince === "object" && body.missingSince ? body.missingSince : {},
        };
    } catch {
        return { devices: [], missingSince: {} };
    }
}

/**
 * 시작할 때 쓸 기기 목록. 서버 목록이 있으면 그것을, 없으면 null.
 * 서버가 응답하지 않아도 지난번 목록이 있으면 기다리지 않는다(연결 끊김 상태로 먼저 띄운다).
 */
async function fetchInitialDevices(client: SmartriaClient, cache: DeviceCache): Promise<DeviceList | null> {
    let delay = 2_000;
    for (let attempt = 1; ; attempt++) {
        try {
            return await client.listDevices();
        } catch (e) {
            if (cache.devices.length > 0) {
                log.warn(`서버 응답 없음(${errorText(e)}). 지난번 기기 ${cache.devices.length}개를 연결 끊김 상태로 띄운다`);
                return null;
            }
            log.warn(`서버 응답 없음(${errorText(e)}). ${delay / 1000}초 뒤 다시 시도 (${attempt})`);
            await new Promise(resolve => setTimeout(resolve, delay));
            delay = Math.min(delay * 2, 30_000);
        }
    }
}

async function writePairing(server: ServerNode, config: Config, banner: boolean) {
    const { commissioned, pairingCodes } = server.state.commissioning;
    const { qrPairingCode } = pairingCodes;
    // 11자리 수동 코드를 앱에 보이는 모양(4-3-4)으로
    const manualPairingCode = pairingCodes.manualPairingCode.replace(/^(\d{4})(\d{3})(\d{4})$/, "$1-$2-$3");
    const fabrics = server.state.operationalCredentials.commissionedFabrics;
    const qrUrl = `https://project-chip.github.io/connectedhomeip/qrcode.html?data=${encodeURIComponent(qrPairingCode)}`;
    const text = [
        `smartria Matter bridge 페어링 정보`,
        ``,
        `수동 페어링 코드: ${manualPairingCode}`,
        `QR 내용:         ${qrPairingCode}`,
        `QR 그림:         ${qrUrl}`,
        `passcode ${config.passcode}, discriminator ${config.discriminator}, VID 0x${VENDOR_ID.toString(16).toUpperCase()}, PID 0x${PRODUCT_ID.toString(16).toUpperCase()}`,
        `등록 상태:       ${commissioned ? `등록됨 (패브릭 ${fabrics}개)` : "아직 등록 안 됨"}`,
        `기록 시각:       ${stamp()}`,
        ``,
    ].join("\n");

    if (banner) {
        const bar = "=".repeat(64);
        console.log(`\n${bar}\n${text}${bar}\n`);
    }
    try {
        await writeFile(join(config.storagePath, "pairing.txt"), text);
    } catch (e) {
        log.warn(`pairing.txt 쓰기 실패: ${errorText(e)}`);
    }
}

export async function main(storagePath: string) {
    const config = loadConfig(storagePath);
    log.info(
        `시작: 서버 ${config.smartriaUrl}${config.smartriaToken ? "" : " (토큰 없음)"}` +
            `${config.readOnly ? " [읽기 전용: 명령을 보내지 않음]" : ""}, 저장소 ${storagePath}, 포트 ${config.port}`,
    );

    try {
        await mkdir(storagePath, { recursive: true });
        const probe = join(storagePath, ".write-test");
        await writeFile(probe, "");
        await rm(probe);
    } catch (e) {
        log.error(`저장소 ${storagePath}에 쓸 수 없다: ${errorText(e)}. 볼륨 폴더 권한을 확인한다 (컨테이너 사용자 uid 1000)`);
        process.exit(1);
    }

    const client = new SmartriaClient(config.smartriaUrl, config.smartriaToken);
    const cachePath = join(storagePath, DEVICE_CACHE);
    const cache = await readCache(cachePath);
    const fresh = await fetchInitialDevices(client, cache);

    const server = await ServerNode.create({
        id: "smartria-bridge",
        network: { port: config.port },
        commissioning: { passcode: config.passcode, discriminator: config.discriminator },
        productDescription: { name: PRODUCT_NAME, deviceType: AggregatorEndpoint.deviceType },
        basicInformation: {
            vendorName: "smartria",
            vendorId: VendorId(VENDOR_ID),
            productName: PRODUCT_NAME,
            productLabel: "Matter bridge",
            productId: PRODUCT_ID,
            nodeLabel: PRODUCT_NAME,
            serialNumber: "smartria-bridge-1",
            hardwareVersion: 1,
            hardwareVersionString: "1",
            softwareVersion: 1,
            softwareVersionString: SOFTWARE_VERSION,
        },
    });

    const aggregator = new Endpoint(AggregatorEndpoint, { id: "aggregator" });
    await server.add(aggregator);

    const bridge = new Bridge(aggregator, client, config, cachePath, cache.missingSince);
    // 지난번 기기를 먼저 연결 끊김으로 만들어 두면 서버 목록에서 잠깐 빠진 기기도 엔드포인트 번호를 지킨다
    const freshDevices = fresh?.devices ?? [];
    const freshIds = new Set(freshDevices.map(d => d.id));
    const stale = cache.devices.filter(d => !freshIds.has(d.id)).map(d => ({ ...d, online: false, pending: false }));
    await bridge.reconcile([...stale, ...freshDevices], false);
    if (fresh?.complete) await bridge.reconcile(freshDevices, true);

    await server.start();
    await writePairing(server, config, true);

    // 등록 상태는 이벤트 직후에 바뀌므로 조금 뒤에 다시 쓴다
    const refreshPairing = () => setTimeout(() => void writePairing(server, config, false), 1_000);
    server.lifecycle.commissioned.on(() => {
        log.info("컨트롤러에 등록됐다");
        refreshPairing();
    });
    server.lifecycle.decommissioned.on(() => {
        log.warn("모든 컨트롤러에서 등록이 풀렸다. 다시 등록할 수 있다");
        refreshPairing();
    });

    const stop = new AbortController();
    const events = client.runEvents(
        {
            onConnect: () => bridge.onConnect(),
            onDevice: device => bridge.onDevice(device),
            onDisconnect: reason => bridge.onDisconnect(reason),
        },
        stop.signal,
    );

    let stopping = false;
    const shutdown = async (signal: string) => {
        if (stopping) return;
        stopping = true;
        log.info(`${signal} 받음, 종료한다`);
        stop.abort();
        bridge.close();
        const force = setTimeout(() => process.exit(1), 8_000);
        try {
            await server.close();
        } catch (e) {
            log.warn(`노드 닫기 실패: ${errorText(e)}`);
        }
        clearTimeout(force);
        process.exit(0);
    };
    process.once("SIGTERM", () => void shutdown("SIGTERM"));
    process.once("SIGINT", () => void shutdown("SIGINT"));

    await events;
}
