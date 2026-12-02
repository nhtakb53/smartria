// smartria Go 서버 API 흉내. 개발용이다. 의존성 없음.
//
// 환경 변수
//   MOCK_PORT   기본 8730 (Jetson에서 실제 서버와 같이 돌리면 8731처럼 다른 포트를 쓴다)
//   MOCK_HOST   기본 127.0.0.1
//   MOCK_TOKEN  정하면 Authorization: Bearer 토큰을 검사한다
//   MOCK_FAST   1이면 적용 지연을 1/4로 줄인다
//   MOCK_LIGHTS 조명 개수, 기본 8 (기기 목록이 바뀌는 경우를 시험할 때)
//
// 실제 API 외에 시험용 경로가 하나 있다.
//   POST /mock/devices/{id}  본문의 state 일부를 바로 바꾸고 SSE로 알린다(월패드를 직접 만진 경우 흉내)
//   예: curl -X POST localhost:8730/mock/devices/light-01 -d '{"on":true}'
//   GET  /mock/commands      지금까지 받은 명령 목록

import http from "node:http";

const PORT = Number(process.env.MOCK_PORT || 8730);
const HOST = process.env.MOCK_HOST || "127.0.0.1";
const TOKEN = process.env.MOCK_TOKEN || "";
const SCALE = process.env.MOCK_FAST === "1" ? 0.25 : 1;
const DELAY = { light: 2000 * SCALE, heater: 9000 * SCALE, fan: 8000 * SCALE, switch: 4000 * SCALE };
const SPEEDS = ["low", "medium", "high"];

const devices = new Map();
const LIGHTS = Number(process.env.MOCK_LIGHTS ?? 8);
for (let i = 1; i <= LIGHTS; i++) {
    const id = `light-${String(i).padStart(2, "0")}`;
    devices.set(id, { id, kind: "light", name: `조명${i}`, online: true, pending: false, state: { on: false } });
}
devices.set("heater-01", {
    id: "heater-01",
    kind: "heater",
    name: "거실 난방",
    online: true,
    pending: false,
    state: { on: false, current: 20, target: 16, min: 5, max: 40 },
});
devices.set("fan-01", {
    id: "fan-01",
    kind: "fan",
    name: "주방 환기",
    online: true,
    pending: false,
    state: { on: false, speed: "medium" },
});
devices.set("pc", { id: "pc", kind: "switch", name: "컴퓨터", online: true, pending: false, state: { on: false } });

const clients = new Set();
const received = [];

function log(msg) {
    console.log(`${new Date().toISOString()} mock ${msg}`);
}

function broadcast(device) {
    const frame = `event: device\ndata: ${JSON.stringify(device)}\n\n`;
    for (const res of clients) res.write(frame);
}

function send(res, status, body) {
    res.writeHead(status, { "Content-Type": "application/json; charset=utf-8" });
    res.end(JSON.stringify(body));
}

function readJson(req) {
    return new Promise((resolve, reject) => {
        let raw = "";
        req.setEncoding("utf8");
        req.on("data", chunk => (raw += chunk));
        req.on("end", () => {
            try {
                resolve(raw ? JSON.parse(raw) : {});
            } catch {
                reject(new Error("JSON 형식이 아니다"));
            }
        });
        req.on("error", reject);
    });
}

/** 명령을 검사하고 적용할 state 조각을 돌려준다. 잘못되면 문자열(오류) */
function validate(device, cmd) {
    const keys = Object.keys(cmd);
    if (keys.length !== 1) return "명령은 키 하나만 받는다";
    const [key] = keys;
    const value = cmd[key];
    if (device.kind === "switch" && key === "on" && value === false) return "PC는 끌 수 없다. 켜기(Wake-on-LAN)만 된다";
    if (key === "on") return typeof value === "boolean" ? { on: value } : "on은 true/false";
    if (device.kind === "heater" && key === "target") {
        if (!Number.isInteger(value)) return "target은 정수";
        const { min, max } = device.state;
        if (value < min || value > max) return `target은 ${min}~${max}`;
        return { target: value };
    }
    if (device.kind === "fan" && key === "speed") {
        return SPEEDS.includes(value) ? { speed: value, on: true } : "speed는 low/medium/high";
    }
    return `${device.kind}에 ${key} 명령은 없다`;
}

const server = http.createServer(async (req, res) => {
    const url = new URL(req.url, `http://${req.headers.host || "localhost"}`);
    const path = url.pathname;

    if (path.startsWith("/api/") && TOKEN && req.headers.authorization !== `Bearer ${TOKEN}`) {
        return send(res, 401, { error: "unauthorized" });
    }

    if (req.method === "GET" && path === "/api/devices") {
        return send(res, 200, { devices: [...devices.values()] });
    }

    if (req.method === "GET" && path === "/api/events") {
        res.writeHead(200, {
            "Content-Type": "text/event-stream",
            "Cache-Control": "no-cache",
            Connection: "keep-alive",
        });
        for (const device of devices.values()) res.write(`event: device\ndata: ${JSON.stringify(device)}\n\n`);
        clients.add(res);
        log(`SSE 연결 (${clients.size})`);
        req.on("close", () => {
            clients.delete(res);
            log(`SSE 끊김 (${clients.size})`);
        });
        return;
    }

    let m = path.match(/^\/api\/devices\/([^/]+)\/command$/);
    if (req.method === "POST" && m) {
        const device = devices.get(decodeURIComponent(m[1]));
        if (!device) return send(res, 404, { error: "no such device" });
        let cmd;
        try {
            cmd = await readJson(req);
        } catch (e) {
            return send(res, 400, { error: e.message });
        }
        log(`POST ${device.id} ${JSON.stringify(cmd)}`);
        received.push({ at: new Date().toISOString(), id: device.id, command: cmd });
        const patch = validate(device, cmd);
        if (typeof patch === "string") {
            log(`  거절: ${patch}`);
            return send(res, 400, { error: patch });
        }
        device.pending = true;
        broadcast(device);
        send(res, 202, { ok: true, device });
        setTimeout(() => {
            Object.assign(device.state, patch);
            device.pending = false;
            log(`적용 ${device.id} ${JSON.stringify(device.state)}`);
            broadcast(device);
        }, DELAY[device.kind] ?? 2000);
        return;
    }

    if (req.method === "GET" && path === "/mock/commands") {
        return send(res, 200, { commands: received });
    }

    m = path.match(/^\/mock\/devices\/([^/]+)$/);
    if (req.method === "POST" && m) {
        const device = devices.get(decodeURIComponent(m[1]));
        if (!device) return send(res, 404, { error: "no such device" });
        try {
            const body = await readJson(req);
            if (typeof body.online === "boolean") device.online = body.online;
            if (typeof body.name === "string") device.name = body.name;
            const { online: _o, name: _n, ...state } = body;
            Object.assign(device.state, state);
        } catch (e) {
            return send(res, 400, { error: e.message });
        }
        log(`직접 변경 ${device.id} ${JSON.stringify(device)}`);
        broadcast(device);
        return send(res, 200, { ok: true, device });
    }

    send(res, 404, { error: "not found" });
});

// 15초마다 ping
setInterval(() => {
    for (const res of clients) res.write(": ping\n\n");
}, 15_000).unref();

// 난방이 켜져 있으면 현재 온도가 1분에 1도씩 목표 쪽으로 움직인다
setInterval(() => {
    const heater = devices.get("heater-01");
    const { on, current, target } = heater.state;
    const goal = on ? target : 18;
    if (current === goal) return;
    heater.state.current = current + (goal > current ? 1 : -1);
    broadcast(heater);
}, 60_000).unref();

server.listen(PORT, HOST, () => log(`listening on http://${HOST}:${PORT}`));

for (const sig of ["SIGINT", "SIGTERM"]) {
    process.on(sig, () => {
        for (const res of clients) res.end();
        server.close(() => process.exit(0));
        setTimeout(() => process.exit(0), 1000).unref();
    });
}
