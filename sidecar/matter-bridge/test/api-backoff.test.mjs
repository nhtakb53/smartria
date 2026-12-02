// SSE 재연결 간격 시험. 빌드 뒤 실행: npm test
import assert from "node:assert/strict";
import http from "node:http";
import { test } from "node:test";
import { SmartriaClient } from "../dist/api.js";

const MIN = 50;
const MAX = 400;
const handlers = (events) => ({
    onConnect: async () => events.push({ t: Date.now(), what: "connect" }),
    onDevice: () => {},
    onDisconnect: () => events.push({ t: Date.now(), what: "disconnect" }),
});

function listen(server) {
    return new Promise(resolve => server.listen(0, "127.0.0.1", () => resolve(server.address().port)));
}

test("붙었다가 끊기면 간격을 처음(최소)으로 돌린다", async () => {
    // 연결마다 ping(주석 줄)만 보내고 곧 닫는다. 기기 이벤트는 없다(조용한 집).
    const server = http.createServer((req, res) => {
        if (req.url === "/api/devices") return res.end(JSON.stringify({ devices: [] }));
        res.writeHead(200, { "Content-Type": "text/event-stream" });
        res.write(": ping\n\n");
        setTimeout(() => res.end(), 30);
    });
    const port = await listen(server);
    const client = new SmartriaClient(`http://127.0.0.1:${port}`, "", { backoffMinMs: MIN, backoffMaxMs: MAX });
    const events = [];
    const ac = new AbortController();
    const run = client.runEvents(handlers(events), ac.signal);
    await new Promise(r => setTimeout(r, 1500));
    ac.abort();
    await run;
    server.close();

    const connects = events.filter(e => e.what === "connect");
    // 간격이 늘어나면(50, 100, 200, 400 …) 1.5초에 6번쯤, 최소로 유지되면 15번 넘게 붙는다
    assert.ok(connects.length >= 10, `1.5초 동안 ${connects.length}번 붙었다(10번 이상이어야 한다)`);
});

test("서버가 꺼져 있으면 간격이 최대를 넘지 않는다", async () => {
    // 포트를 하나 받았다가 닫아서 연결이 거절되게 한다
    const probe = http.createServer();
    const port = await listen(probe);
    await new Promise(r => probe.close(r));
    const client = new SmartriaClient(`http://127.0.0.1:${port}`, "", { backoffMinMs: MIN, backoffMaxMs: MAX });
    const events = [];
    const ac = new AbortController();
    const run = client.runEvents(handlers(events), ac.signal);
    await new Promise(r => setTimeout(r, 2500));
    ac.abort();
    await run;

    const times = events.filter(e => e.what === "disconnect").map(e => e.t);
    assert.ok(times.length >= 5, `실패 ${times.length}번`);
    const gaps = times.slice(1).map((t, i) => t - times[i]);
    assert.ok(Math.max(...gaps) <= MAX + 200, `가장 긴 간격 ${Math.max(...gaps)}ms(최대 ${MAX}ms)`);
});
