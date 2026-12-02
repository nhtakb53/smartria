// 실제 서버 시험: Matter 명령으로 실제 조명 하나를 켰다 끈다. 실제 집 조명이 움직인다.
// 시험용 브리지(임시 저장소)에만 쓰고, 끝나면 브리지와 컨트롤러 저장소를 모두 지운다.
//
//   docker run --rm --network host -e MATTER_STORAGE_PATH=/ctrl -e MATTER_LOG_LEVEL=warn \
//     -e SMARTRIA_URL=http://127.0.0.1:8730 -e SMARTRIA_TOKEN=... -e LIGHT=light-01 \
//     -v $PWD/ctrl:/ctrl -v $PWD/real-light.mjs:/app/real.mjs:ro smartria-matter-bridge node real.mjs
import { ServerNode } from "@matter/main";

const PAIRING = process.env.PAIRING ?? "34970112332";
const API = process.env.SMARTRIA_URL ?? "http://127.0.0.1:8730";
const TOKEN = process.env.SMARTRIA_TOKEN ?? "";
const LIGHT = process.env.LIGHT ?? "light-01";
const t0 = Date.now();
const ts = () => `+${((Date.now() - t0) / 1000).toFixed(1)}s`;
const sleep = ms => new Promise(r => setTimeout(r, ms));

async function server(id) {
    const r = await fetch(`${API}/api/devices`, { headers: { Authorization: `Bearer ${TOKEN}` } });
    return (await r.json()).devices.find(d => d.id === id);
}

async function waitServer(id, on, ms = 30000) {
    const end = Date.now() + ms;
    while (Date.now() < end) {
        const d = await server(id);
        if (d && d.state.on === on && !d.pending) return true;
        await sleep(500);
    }
    return false;
}

const controller = await ServerNode.create(ServerNode.RootEndpointWithoutGroupcast, {
    id: "controller",
    network: { port: 5561 },
    commissioning: { enabled: false },
});
console.log(`${ts()} 브리지 등록 중`);
await controller.peers.commission({ id: "bridge", pairingCode: PAIRING });
const peer = controller.peers.get("bridge");
await peer.start();
await sleep(4000);

let ep;
for (const p of peer.parts) for (const s of [p, ...p.parts]) {
    if (s.maybeStateOf?.("bridgedDeviceBasicInformation")?.serialNumber === LIGHT) ep = s;
}
if (!ep) throw new Error(`${LIGHT} 엔드포인트를 못 찾음`);
console.log(`${ts()} ${LIGHT} = ep${ep.number} "${ep.stateOf("bridgedDeviceBasicInformation").nodeLabel}", 서버 상태 ${JSON.stringify((await server(LIGHT)).state)}`);

let ok = true;
for (const on of [true, false]) {
    const start = Date.now();
    await (on ? ep.commandsOf("onOff").on() : ep.commandsOf("onOff").off());
    const done = await waitServer(LIGHT, on);
    console.log(`${ts()} Matter ${on ? "켜기" : "끄기"} → 실제 기기 확인 ${done ? "성공" : "실패"} (${((Date.now() - start) / 1000).toFixed(1)}초)`);
    ok &&= done;
    await sleep(2000);
}
await controller.close();
process.exit(ok ? 0 : 1);
