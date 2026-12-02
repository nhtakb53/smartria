// 시작점. matter.js를 불러오기 전에 환경 변수를 정리한다.
//
// matter.js는 MATTER_* 환경 변수를 자기 설정으로 읽는다(MATTER_FOO_BAR -> foo.bar).
// 우리가 쓰는 MATTER_STORAGE는 matter.js의 storage.* 설정과 겹쳐서 storage.path를 덮어 버린다.
// 그래서 import 전에 MATTER_STORAGE_PATH로 옮기고 원래 변수는 지운다.

const storagePath = process.env.MATTER_STORAGE || "/data";
delete process.env.MATTER_STORAGE;
process.env.MATTER_STORAGE_PATH = storagePath;

// matter.js 기본 로그는 많다. 따로 정하지 않았으면 notice 이상만 남긴다.
process.env.MATTER_LOG_LEVEL ??= "notice";

// 종료 신호는 우리가 직접 처리한다(SSE 연결을 닫고 노드를 닫은 뒤 끝낸다).
process.env.MATTER_RUNTIME_SIGNALS = "false";

const { main } = await import("./bridge.js");
await main(storagePath);
