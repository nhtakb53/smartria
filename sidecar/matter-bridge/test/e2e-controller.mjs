// 끝에서 끝까지 시험. matter.js 컨트롤러로 브리지를 등록하고 기기를 움직인 뒤 모의 서버가 받은 명령을 확인한다.
// 모의 서버(mock-server.mjs)에만 쓴다. 실제 서버에 붙은 브리지에 돌리면 실제 기기가 움직인다.
//
// 브리지 이미지 안에서 돌린다(@matter/main이 있다).
//   docker run --rm --network host -e MATTER_STORAGE_PATH=/ctrl -e MATTER_LOG_LEVEL=warn \
//     -e MOCK_URL=http://127.0.0.1:8731 -v $PWD/ctrl-data:/ctrl -v $PWD/test/e2e-controller.mjs:/app/e2e.mjs:ro \
//     smartria-matter-bridge node e2e.mjs [list]
// 환경 변수: PAIRING(수동 코드, 기본 34970112332), MOCK_URL, CTRL_PORT(기본 5560)
// list를 주면 등록과 엔드포인트 목록만 본다(명령 없음).
import { ServerNode } from "@matter/main";

const PAIRING = process.env.PAIRING ?? "34970112332";
const MOCK = process.env.MOCK_URL ?? "http://127.0.0.1:8731";
const PHASE = process.argv[2] ?? "all";

let failures = 0;
const t0 = Date.now();
const ts = () => `+${((Date.now() - t0) / 1000).toFixed(1)}s`;
function check(ok, label, extra = "") {
    console.log(`${ts()} ${ok ? "PASS" : "FAIL"} ${label}${extra ? ` :: ${extra}` : ""}`);
    if (!ok) failures++;
}
const sleep = ms => new Promise(r => setTimeout(r, ms));
async function waitFor(fn, timeoutMs = 15000, every = 200) {
    const end = Date.now() + timeoutMs;
    let last;
    while (Date.now() < end) {
        try {
            last = await fn();
            if (last) return last;
        } catch (e) {
            last = e;
        }
        await sleep(every);
    }
    return false;
}
async function mockDevices() {
    const r = await fetch(`${MOCK}/api/devices`);
    return Object.fromEntries((await r.json()).devices.map(d => [d.id, d]));
}
async function mockCommands() {
    return (await (await fetch(`${MOCK}/mock/commands`)).json()).commands;
}
async function mockSet(id, body) {
    await fetch(`${MOCK}/mock/devices/${id}`, { method: "POST", body: JSON.stringify(body) });
}

const controller = await ServerNode.create(ServerNode.RootEndpointWithoutGroupcast, {
    id: "controller",
    network: { port: Number(process.env.CTRL_PORT ?? 5560) },
    commissioning: { enabled: false },
});

let peer = controller.peers.get("bridge");
if (!peer) {
    console.log(`${ts()} commissioning with ${PAIRING} ...`);
    await controller.peers.commission({ id: "bridge", pairingCode: PAIRING });
    peer = controller.peers.get("bridge");
    check(!!peer, "commissioned bridge");
}
await peer.start();
await sleep(3000);

// serialNumber(기기 id)로 브리지 엔드포인트를 찾는다
function endpoints() {
    const map = {};
    for (const ep of peer.parts) {
        for (const sub of [ep, ...ep.parts]) {
            const info = sub.maybeStateOf?.("bridgedDeviceBasicInformation");
            if (info?.serialNumber) map[info.serialNumber] = sub;
        }
    }
    return map;
}
const eps = await waitFor(() => {
    const m = endpoints();
    return Object.keys(m).length >= 10 ? m : false;
}, 20000);
const all = eps || endpoints();
console.log(`${ts()} bridged endpoints:`);
for (const [id, ep] of Object.entries(all)) {
    const info = ep.stateOf("bridgedDeviceBasicInformation");
    const types = ep.stateOf("descriptor").deviceTypeList.map(d => `0x${d.deviceType.toString(16)}`).join(",");
    console.log(`   ep${ep.number} ${id} label="${info.nodeLabel}" reachable=${info.reachable} uniqueId=${info.uniqueId} types=${types}`);
}
check(Object.keys(all).length >= 10, "10 bridged endpoints visible", `${Object.keys(all).length}`);

if (PHASE === "list") {
    await controller.close();
    process.exit(failures ? 1 : 0);
}

const light1 = all["light-01"];
const light2 = all["light-02"];
const light3 = all["light-03"];
const heater = all["heater-01"];
const fan = all["fan-01"];

let before = (await mockCommands()).length;
const newCommands = async () => (await mockCommands()).slice(before);

// ---- 조명
console.log(`${ts()} --- light-01 on`);
await light1.commandsOf("onOff").on();
check(light1.stateOf("onOff").onOff === true || (await waitFor(() => light1.stateOf("onOff").onOff === true, 3000)), "light-01 onOff true on controller (optimistic)");
check(!!(await waitFor(async () => (await mockDevices())["light-01"].state.on === true, 10000)), "mock light-01 on=true");
let cmds = await newCommands();
check(cmds.length === 1 && cmds[0].id === "light-01" && JSON.stringify(cmds[0].command) === '{"on":true}', "exactly one POST {on:true}", JSON.stringify(cmds));
await sleep(2000);
check(light1.stateOf("onOff").onOff === true, "light-01 stays on after SSE confirm");

// ---- SSE에서 Matter로 (명령이 되돌아가지 않는지)
console.log(`${ts()} --- wallpad-side change light-02 on (SSE only)`);
before = (await mockCommands()).length;
await mockSet("light-02", { on: true });
check(!!(await waitFor(() => light2.stateOf("onOff").onOff === true, 5000)), "light-02 onOff true via SSE");
await sleep(1500);
cmds = await newCommands();
check(cmds.length === 0, "no echo command for SSE update", JSON.stringify(cmds));

console.log(`${ts()} --- light-03 offline`);
await mockSet("light-03", { online: false });
check(!!(await waitFor(() => light3.stateOf("bridgedDeviceBasicInformation").reachable === false, 5000)), "light-03 reachable false");
await mockSet("light-03", { online: true });
check(!!(await waitFor(() => light3.stateOf("bridgedDeviceBasicInformation").reachable === true, 5000)), "light-03 reachable true again");

// ---- 같은 값 명령도 서버로 간다. 브리지 상태는 벽 스위치 때문에 늦을 수 있어서 판단은 서버가 기기를 읽고 한다
console.log(`${ts()} --- light-04 Off while the bridge already shows off`);
const light4 = all["light-04"];
before = (await mockCommands()).length;
check(light4.stateOf("onOff").onOff === false, "light-04 starts off");
await light4.commandsOf("onOff").off();
check(
    !!(await waitFor(async () => (await newCommands()).some(c => c.id === "light-04" && JSON.stringify(c.command) === '{"on":false}'), 5000)),
    "same-value Off still reaches the server",
    JSON.stringify(await newCommands()),
);

// ---- 난방
console.log(`${ts()} --- heater: initial`);
const th = () => heater.stateOf("thermostat");
console.log(`   ${JSON.stringify({ sys: th().systemMode, local: th().localTemperature, sp: th().occupiedHeatingSetpoint, min: th().minHeatSetpointLimit, max: th().maxHeatSetpointLimit, absMin: th().absMinHeatSetpointLimit, absMax: th().absMaxHeatSetpointLimit, seq: th().controlSequenceOfOperation, ui: heater.maybeStateOf("thermostatUserInterfaceConfiguration") })}`);
const heaterMock = (await mockDevices())["heater-01"].state;
check(th().localTemperature === heaterMock.current * 100 && th().occupiedHeatingSetpoint === 1600 && th().systemMode === 0, `heater initial local=${heaterMock.current * 100} setpoint=1600 mode=Off`);
before = (await mockCommands()).length;
console.log(`${ts()} --- heater systemMode Heat + setpoint 22`);
await heater.setStateOf("thermostat", { systemMode: 4 });
await heater.setStateOf("thermostat", { occupiedHeatingSetpoint: 2200 });
check(!!(await waitFor(async () => {
    const s = (await mockDevices())["heater-01"].state;
    return s.on === true && s.target === 22;
}, 15000)), "mock heater on=true target=22");
cmds = await newCommands();
check(cmds.length === 2 && JSON.stringify(cmds.map(c => c.command)) === '[{"on":true},{"target":22}]', "POSTs {on:true},{target:22}", JSON.stringify(cmds.map(c => c.command)));
check(th().systemMode === 4 && th().occupiedHeatingSetpoint === 2200, "controller sees Heat/2200");

console.log(`${ts()} --- heater SetpointRaiseLower +1.0 twice quickly (debounced)`);
before = (await mockCommands()).length;
await heater.commandsOf("thermostat").setpointRaiseLower({ mode: 0, amount: 10 });
await heater.commandsOf("thermostat").setpointRaiseLower({ mode: 0, amount: 10 });
check(!!(await waitFor(async () => (await mockDevices())["heater-01"].state.target === 24, 15000)), "mock heater target=24");
cmds = await newCommands();
check(cmds.length === 1 && JSON.stringify(cmds[0].command) === '{"target":24}', "single POST {target:24}", JSON.stringify(cmds.map(c => c.command)));

console.log(`${ts()} --- heater setpoint 22.5 (rounds) and invalid mode Cool`);
before = (await mockCommands()).length;
await heater.setStateOf("thermostat", { occupiedHeatingSetpoint: 2250 });
check(!!(await waitFor(async () => (await mockDevices())["heater-01"].state.target === 23, 15000)), "mock heater target=23 after 22.5");
check(!!(await waitFor(() => th().occupiedHeatingSetpoint === 2300, 5000)), "controller setpoint normalized to 2300");
let coolErr = "";
try {
    await heater.setStateOf("thermostat", { systemMode: 3 });
} catch (e) {
    coolErr = e.message;
}
check(coolErr !== "", "systemMode Cool rejected", coolErr.slice(0, 100));
let rangeErr = "";
try {
    await heater.setStateOf("thermostat", { occupiedHeatingSetpoint: 4500 });
} catch (e) {
    rangeErr = e.message;
}
check(rangeErr !== "", "setpoint 45C rejected", rangeErr.slice(0, 100));

console.log(`${ts()} --- heater SSE current temperature change`);
await mockSet("heater-01", { current: 21 });
check(!!(await waitFor(() => th().localTemperature === 2100, 5000)), "localTemperature 2100 via SSE");

console.log(`${ts()} --- heater off`);
before = (await mockCommands()).length;
await heater.setStateOf("thermostat", { systemMode: 0 });
check(!!(await waitFor(async () => (await mockDevices())["heater-01"].state.on === false, 15000)), "mock heater on=false");

// ---- 환기
const fc = () => fan.stateOf("fanControl");
const fanSummary = () => JSON.stringify({ mode: fc().fanMode, pct: fc().percentSetting, pctCur: fc().percentCurrent, spd: fc().speedSetting, spdCur: fc().speedCurrent, max: fc().speedMax, seq: fc().fanModeSequence, onOff: fan.stateOf("onOff").onOff });
console.log(`${ts()} --- fan initial ${fanSummary()}`);
check(fc().fanMode === 0 && fc().percentSetting === 0 && fan.stateOf("onOff").onOff === false && fc().speedMax === 3, "fan initial off");

console.log(`${ts()} --- fan fanMode High`);
before = (await mockCommands()).length;
await fan.setStateOf("fanControl", { fanMode: 3 });
check(!!(await waitFor(() => fc().percentSetting === 100 && fc().speedSetting === 3 && fan.stateOf("onOff").onOff === true, 3000)), "controller sees pct=100 spd=3 onOff=true", fanSummary());
check(!!(await waitFor(async () => { const s = (await mockDevices())["fan-01"].state; return s.on && s.speed === "high"; }, 15000)), "mock fan high");
cmds = await newCommands();
check(cmds.length === 1 && JSON.stringify(cmds[0].command) === '{"speed":"high"}', "single POST {speed:high}", JSON.stringify(cmds.map(c => c.command)));

console.log(`${ts()} --- fan Google-style: fanMode On then percentSetting 50`);
before = (await mockCommands()).length;
await fan.setStateOf("fanControl", { fanMode: 4 });
await fan.setStateOf("fanControl", { percentSetting: 50 });
check(!!(await waitFor(async () => (await mockDevices())["fan-01"].state.speed === "medium", 15000)), "mock fan medium");
cmds = await newCommands();
check(cmds.length === 1 && JSON.stringify(cmds[0].command) === '{"speed":"medium"}', "single POST {speed:medium}", JSON.stringify(cmds.map(c => c.command)));
await sleep(500);
check(fc().percentSetting === 50 && fc().fanMode === 2 && fc().speedSetting === 2, "controller keeps pct=50, mode=Medium, spd=2", fanSummary());

console.log(`${ts()} --- fan Step decrease`);
before = (await mockCommands()).length;
await fan.commandsOf("fanControl").step({ direction: 1 });
check(!!(await waitFor(async () => (await mockDevices())["fan-01"].state.speed === "low", 15000)), "mock fan low after Step decrease");
check(!!(await waitFor(() => fc().fanMode === 1 && fc().percentSetting === 33, 3000)), "controller mode=Low pct=33", fanSummary());

console.log(`${ts()} --- fan OnOff off, then on`);
before = (await mockCommands()).length;
await fan.commandsOf("onOff").off();
check(!!(await waitFor(() => fc().fanMode === 0 && fc().percentSetting === 0, 3000)), "controller fanMode Off pct 0 after OnOff off", fanSummary());
check(!!(await waitFor(async () => (await mockDevices())["fan-01"].state.on === false, 15000)), "mock fan off");
await fan.commandsOf("onOff").on();
check(!!(await waitFor(async () => { const s = (await mockDevices())["fan-01"].state; return s.on === true && s.speed === "low"; }, 15000)), "mock fan on (keeps low)");
check(!!(await waitFor(() => fc().fanMode === 1, 5000)), "controller fanMode Low after on", fanSummary());
cmds = await newCommands();
check(JSON.stringify(cmds.map(c => c.command)) === '[{"on":false},{"on":true}]', "POSTs {on:false},{on:true}", JSON.stringify(cmds.map(c => c.command)));

let autoErr = "";
try {
    await fan.setStateOf("fanControl", { fanMode: 5 });
} catch (e) {
    autoErr = e.message;
}
check(autoErr !== "", "fanMode Auto rejected", autoErr.slice(0, 100));

console.log(`${ts()} --- fan percentSetting 0 turns off`);
await fan.setStateOf("fanControl", { percentSetting: 0 });
check(!!(await waitFor(async () => (await mockDevices())["fan-01"].state.on === false, 15000)), "mock fan off via pct 0");

// ---- 스위치(PC 켜기): 켜기만 되고 끄기는 서버가 거절한다
const pc = all["pc"];
check(!!pc, "switch endpoint (pc) visible");
if (pc) {
    const types = pc.stateOf("descriptor").deviceTypeList.map(d => d.deviceType);
    check(types.includes(0x10a), "pc is an OnOffPlugInUnit (0x010a)", types.map(t => `0x${t.toString(16)}`).join(","));
    console.log(`${ts()} --- pc on`);
    before = (await mockCommands()).length;
    await pc.commandsOf("onOff").on();
    check(!!(await waitFor(async () => (await mockDevices())["pc"].state.on === true, 15000)), "mock pc on");
    cmds = await newCommands();
    check(cmds.length === 1 && JSON.stringify(cmds[0].command) === '{"on":true}', "single POST {on:true} for pc", JSON.stringify(cmds.map(c => c.command)));
    console.log(`${ts()} --- pc off (rejected by server)`);
    before = (await mockCommands()).length;
    await pc.commandsOf("onOff").off();
    // 모의 서버는 거절한 명령도 기록한다. 끄기가 서버에 닿은 것을 본 뒤에 되돌아왔는지 본다
    check(!!(await waitFor(async () => (await newCommands()).some(c => c.id === "pc" && c.command.on === false), 5000)), "pc off reached the server");
    await sleep(500);
    check(!!(await waitFor(() => pc.stateOf("onOff").onOff === true, 5000)), "controller pc back to on after the server refused off");
    check(!!(await waitFor(async () => (await mockDevices())["pc"].state.on === true, 2000)), "mock pc still on");
}

console.log(`${ts()} --- final command list`);
for (const c of await mockCommands()) console.log(`   ${c.at} ${c.id} ${JSON.stringify(c.command)}`);
console.log(`${ts()} done, failures=${failures}`);
await controller.close();
process.exit(failures ? 1 : 0);
