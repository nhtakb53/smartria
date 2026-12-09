# 대시보드 조사: Go GUI, Go와 화면 연동, 스마트홈 대시보드 동향과 논문

2026-12-06 조사. 설계는 `docs/dashboard.md`.

별 수는 2026-12-06에 읽었다. 이 PC에 `gh`가 없고 로그인 없는 GitHub API는 한도에 금방 걸려서, 일부는 저장소 페이지의 `stargazerCount`나 GitHub API 미러(ungh.cc)로 읽었다. 공식 API와 하나하나 대조하지는 않았다.

## 요약

- Go에는 GPUI(Zed의 Rust GPU UI)만큼 성숙한 GPU UI가 없다. 생각이 가장 가까운 것은 Gio(v0.x, API가 자주 바뀜)다. 새로 나온 순수 Go WebGPU 툴킷 gogpu/ui는 WebGPU가 꼭 필요하다. Nest Hub에는 WebGPU가 없어서(`04-hubcheck-results.md`) 쓸 수 없다.
- Nest Hub 화면은 웹(Cast 수신기)만 된다. 같은 웹 화면을 벽 태블릿, 폰, PC 브라우저에서도 쓰는 것이 가장 오래 간다.
- Go와 화면을 잇는 방법은 이렇게 권한다.
  - 빌드 단계 없는 HTML/CSS/ES 모듈을 `go:embed`로 바이너리에 넣는다.
  - 상태는 지금 있는 SSE로 내보내고, 명령은 POST로 받는다.
  - Go 구조체에서 TypeScript 타입 정의(`.d.ts`)를 만들어 계약을 맞춘다.
- 대시보드는 Home Assistant 2026.2의 Home 대시보드처럼 "맨 위 요약 → 즐겨찾기 → 방" 순서로 짜는 흐름이 굳어졌다. 오래된 안드로이드 기기를 벽 패널로 쓰는 프로젝트가 빠르게 오르고 있다.
- 논문은 다섯 가지를 지지한다.
  - 기본 화면은 방 기준으로 짠다.
  - 설치하지 않은 가족도 쓸 수 있어야 한다.
  - 5초 안에 읽혀야 한다.
  - 숫자만 보여 주는 에너지 표시는 배경으로 묻힌다.
  - 자동화의 이유는 짧게, 원할 때만 보여 준다.

## 1. Go GUI: GPUI 같은 것이 Go에 있는가

| 이름 | 별 | 최신(2026) | 그리는 방식 | cgo | 대상 | 한글 IME |
|---|---|---|---|---|---|---|
| Gio | 2,319(GitHub 미러, 본 저장소는 sr.ht) | v0.10.3(09-28) | 자체 GPU 렌더러(GLES, Vulkan, D3D11, Metal), 웹은 WebGL | Linux·Android 필요 | 데스크톱, Android, iOS, WASM | 있음(X11 IBus, Wayland, 웹) |
| Fyne | 28,874 | v2.8.3(11-27) | OpenGL(GLFW), 웹은 WebGL | 필요 | 데스크톱, 모바일, WASM | 약함(조합 중 글자 표시 없음, #618) |
| Cogent Core | 2,357 | v0.5.x(11-30) | CPU 래스터 + WebGPU 합성, 웹은 canvas | 네이티브는 필요 | 데스크톱, 모바일, 웹 | 웹 IME 2026년 추가 |
| gogpu/ui | 554 | v0.1.55(11-08), 첫 태그 2025-12 | 순수 Go WebGPU | cgo를 켜면 빌드가 깨짐 | Win, Linux, mac. 브라우저는 WebGPU만 | Linux 없음 |
| Wails | 37,275 | v3.0.0 안정판(10-26) | OS 웹뷰 | v2 필요, v3 실험적 무cgo | 데스크톱(모바일은 실험) | 웹뷰가 처리 |
| go-app | 8,989 | v11.1.5(11-03) | Go WASM이 DOM을 그림 | 불필요 | 브라우저 | 브라우저가 처리 |
| giu(Dear ImGui) | 2,798 | v0.15.0(06-02) | OpenGL 3.3 | 필요(C++) | 데스크톱 | 언급 없음 |
| Ebitengine | 13,686 | v2.10.6(11-07) | GL, DirectX, Metal, 웹은 WebGL | Linux 필요(추정) | 데스크톱, 모바일, WASM | 실험 기능 |
| miqt(Qt) | 819 | v0.15.0(10-09) | Qt 5/6 | 필요 | Linux ARM64 포함 | Qt가 처리(추정) |
| gotk4(GTK4) | 714 | v0.4.1(08-09) | GTK4 | 필요 | 주로 Linux | GTK가 처리 |

- GPUI 자체는 crates.io에 `gpui` 0.2.2(2025-10)로 따로 올라가 있다. README에 "pre-1.0, breaking changes often"이라고 적혀 있다. 공식 웹 대상은 없다. **Go 바인딩은 찾지 못했다.**
- therecipe/qt(별 10,802)는 2020-09 이후 멈췄다.
- Jetson의 Ubuntu 20.04에는 GTK4 패키지가 없어서 gotk4는 바로 쓸 수 없다.

### WASM 크기 실측

집 PC, Go 1.27.4, `-s -w`, 한글 제목·버튼·입력칸 하나짜리 최소 앱이다.

| 대상 | 원본 | gzip |
|---|---|---|
| Go WASM 최소(글자만 바꿈) | 1.97MB | 575KB |
| Go WASM + `net/http`·`encoding/json` | 11.7MB | 3.1MB |
| go-app | 8.1MB | 2.2MB |
| Gio | 10.2MB | 2.7MB |
| Cogent Core | 28.7MB | 6.2MB |
| Fyne | 37.7MB | 11.8MB |

같은 화면을 바닐라 JS로 만들면 gzip 수 KB다(2절).

추정: Nest Hub(Mali-G31, 4코어 ARM)에서 수 MB짜리 WASM을 받아 컴파일하면 시작에 몇 초가 걸린다. Cast 수신기는 다시 띄울 일이 잦아서 이 비용이 반복된다. Hub에서 직접 재지는 않았다.

Gio와 Fyne은 시스템 글꼴을 찾아 쓴다. WASM에는 시스템 글꼴이 없어서 한글 글꼴 몇 MB를 따로 넣어야 할 것으로 본다(추정).

### 화면별 판단

| 화면 | 판단 |
|---|---|
| Nest Hub | 웹만 된다. 네이티브 Go GUI의 WASM 빌드는 크고 시작이 느리며, 글자를 직접 그려서 한글 품질이 불리하다 |
| 벽 안드로이드 태블릿 | 같은 웹 화면을 키오스크 브라우저로 띄운다. 네이티브가 꼭 필요하면 Fyne(회사가 있고 API가 안정) 또는 Gio(가볍지만 v0.x) |
| Windows 관리 앱 | 브라우저로 충분하다. 앱이 꼭 필요하면 웹 화면을 그대로 쓰는 Wails v3 |

## 2. Go와 화면 연동

### 방식 비교

| 방식 | 예 | 장점 | 단점 |
|---|---|---|---|
| 빌드 없는 바닐라 JS | HTML + ES 모듈 + CSS, `go:embed` | `go build` 하나로 끝난다. 의존성이 없어 낡지 않는다 | 화면 코드가 커지면 직접 관리해야 한다 |
| 서버 주도 하이퍼미디어 | htmx 2/4, Datastar 1.0, templ | 로직이 Go에 모인다 | 터치마다 서버를 다녀온다. htmx 2→4처럼 큰 판올림 때 고칠 일이 생긴다 |
| 빌드하는 SPA | Vite + Preact/Lit/Svelte | 큰 화면에 강하다 | Node 빌드가 배포 경로에 들어온다 |
| Go WASM | go-app, TinyGo | Go 한 언어 | 크고 느리다(1절). TinyGo는 표준 JSON 호환이 부족하다 |

**gzip 크기(직접 측정, 2026-12-06)**

| 대상 | gzip |
|---|---|
| Vite 8 기본 템플릿, 바닐라 | 1.8KB |
| Vite 8 기본 템플릿, Preact 11 | 7.3KB |
| Vite 8 기본 템플릿, Lit 3 | 8.7KB |
| Vite 8 기본 템플릿, Svelte 5 | 14.2KB |
| Vite 8 기본 템플릿, React 19 | 68.3KB |
| Preact + htm(빌드 없이) | 5.9KB |
| Lit 코어 | 6.1KB |
| htmx 2.0.11 + SSE 확장 | 17.9KB |
| Datastar 1.0.5 | 14.1KB |

### 오래 가는 사례와 낡은 사례

| 프로젝트 | 별 | 화면 | 실시간 |
|---|---|---|---|
| glanceapp/glance | 38,498 | `html/template` + JS 파일 몇 개 | 없음 |
| pocketbase/pocketbase | 61,637 | Svelte 4에서 빌드 없는 자체 도구로 바꾸는 중 | SSE |
| home-assistant/frontend | 5,848 | Lit 3 | WebSocket |
| evcc-io/evcc | 7,692 | Vue 3 + Vite | WebSocket |
| syncthing/syncthing | 91,314 | 지원이 끝난 AngularJS 1.3.20을 아직 씀 | 폴링 |
| AdguardTeam/AdGuardHome | 39,064 | React 16 + webpack에 머묾 | |

프레임워크에 묶인 화면은 그 프레임워크가 낡을 때 같이 낡는다(Syncthing, AdGuard Home). 가장 빨리 큰 Go 대시보드인 Glance는 프레임워크 없이 만들었다.

### 계약(서버와 화면이 주고받는 모양)

- Matter 브리지(`sidecar/matter-bridge/src/api.ts`)가 이미 `/api/devices`와 `/api/events`를 TypeScript로 읽고 있다. 그래서 화면과 상관없이 JSON 계약이 필요하다.
- 가장 가벼운 방법은 Go 구조체에서 `.d.ts`를 생성하는 것이다.
  - 도구는 `coder/guts`(별 327, v1.8.0, 2026-11)를 쓴다. Coder가 자기 제품에 쓰고 있다. `tygo`는 2026-02 이후 활동이 거의 없다.
  - 화면 JS는 `// @ts-check`와 JSDoc으로 편집기에서 타입을 확인한다.
  - Go 쪽에는 JSON 예시(golden) 비교 테스트를 둔다.
- OpenAPI(huma, oapi-codegen, ogen)나 Connect-RPC는 바깥 소비자가 생길 때나 고려한다. 혼자 하기에는 도구가 무겁다.

### 실시간 전송

- SSE를 유지한다. 이미 있고, 단방향 push + POST 명령 조합이 이 앱에 맞다.
- **지금 코드의 문제 두 가지**
  - 브라우저 기본 `EventSource`는 헤더를 못 붙인다. 그런데 `/api/events`는 `Authorization: Bearer`를 요구한다(`internal/web/server.go`). 화면은 fetch로 스트림을 읽는 작은 리더를 쓰거나, 서버가 다른 인증을 받아야 한다.
  - `device.Hub`는 느린 구독자에게 보낼 변경을 버린다(`PutAll`의 `default:`). 화면은 다음 변경이 올 때까지 옛 상태를 보여 줄 수 있다.
- WebSocket이 필요해지면 `coder/websocket`(v1.8.15)을 쓴다. `gorilla/websocket`은 마지막 릴리스가 2024-06이다.
- Cast 수신기에서 오래 열린 연결이 어떻게 되는지에 대한 공식 문서는 못 찾았다. 직접 재야 한다.
- Chrome의 Local Network Access 검사가 있다. HTTPS 공개 페이지가 LAN 주소를 직접 fetch하면 막힌다. 페이지 자체가 Jetson에서 열리면(설계 6.2 A안) 같은 로컬 출처끼리라 대상이 아니다(Chrome 문서 근거). 최상위 페이지 이동에도 적용되는지는 확인하지 못했다.

## 3. 스마트홈 대시보드 동향(GitHub)

| 프로젝트 | 별 | 만든 때 | 퍼뜨린 생각 |
|---|---|---|---|
| home-assistant/frontend | 5,848 | 2015 | sections 보기와 tile 카드(2024). 한눈 요약 배지(2024.8). Home 대시보드(요약 → 즐겨찾기 → 방)가 2026.2부터 기본 |
| piitaya/lovelace-mushroom | 5,310 | 2022 | 둥근 아이콘의 최소형 카드, chip |
| Clooos/Bubble-Card | 4,776 | 2023 | 방별 팝업, 폰 우선 |
| dwainscheeren/dwains-lovelace-dashboard | 2,091 | 2019 | 방 목록에서 화면을 자동으로 만든다 |
| matt8707/ha-fusion | 3,022 | 2023 | 사이드바(시계·날씨) + 방 격자. 원저자가 유지를 멈춰 다른 사람이 이어 간다 |
| MagicMirrorOrg/MagicMirror | 24,274 | 2014 | 늘 켜 둔 정보 화면, 구역별 모듈 |
| usetrmnl/trmnl-firmware | 1,229 | 2024 | e-ink, 서버가 그린 화면을 느리게 받는다 |
| koosoli/ESPHomeDesigner | 1,170 | 2025-11 | e-paper·LVGL 화면을 끌어다 놓기로 설계 |
| jxlarrea/kiosk-satellite | 3,204 | 2026-07 | 키오스크 + 음성 위성, 화면보호기 동안 렌더링 멈춤 |
| panel-assistant/ha-integration | 1,009 | 2026-09 | "신뢰성 우선" 벽 패널 관리 |
| ersinkoc/phonebox | 12,341 | 2026-11 | 헌 폰을 패널로. 스마트홈 전용은 아니다 |
| j-a-n/lovelace-wallpanel | 896 | 2020 | 조작이 없으면 사진 화면보호기, 움직임으로 깨움 |
| thecowan/wallpanel-android | 764 | 2018 | 안드로이드 키오스크의 원조. 2021년에 멈춤 |
| glanceapp/glance | 38,503 | 2024-04 | 단일 바이너리, 최소 JS, YAML 설정 |
| gethomepage/homepage | 33,956 | 2022 | 설정 파일 기반 위젯 |

읽은 것은 네 가지다.
- 손으로 짜는 맞춤 카드는 유지 비용이 크다. 원저자가 손을 뗀 프로젝트가 여럿이다.
- 방 목록에서 화면을 자동으로 만드는 쪽으로 가고 있다(HA Home 대시보드, Dwains, openHAB 시맨틱 모델).
- 헌 기기를 벽 패널로 쓰는 프로젝트가 2026년에 빠르게 올랐다.
- 늘 켜진 화면은 조용하게 두고, 갱신을 줄인다(e-ink, 화면보호기).

### 평면도 화면 참고(2026-12-06 추가)

별과 마지막 커밋은 저장소 페이지에서 본 값이다. 스크린샷은 보지 못했고 README와 소스, 예제 페이지를 읽었다.

| 프로젝트 | 별 | 마지막 커밋 | 가져온 생각 |
|---|---|---|---|
| ExperienceLovelace/ha-floorplan | 1.7k | 2026-07 | SVG 요소에 상태 클래스를 붙이고 CSS로만 꾸민다. 상태가 바뀔 때 천천히 바꾼다 |
| lukevink/hass-config-lajv | 1.4k | 2021-05 | 조명마다 겹친 이미지를 `mix-blend-mode: lighten`으로 섞는다. 방 탭은 켜고 끄기, 길게 누르면 상세 |
| shmuelzon/home-assistant-floor-plan | 1.1k | 2026-10 | Sweet Home 3D로 조명별 렌더를 만들어 브라우저에서 섞는다 |
| Mastershort/neonplan3d | 1.4k | 2026-12 | 램프 탭은 켜고 끄기, 방 두 번 탭은 방 전체. 실제로 데우는 라디에이터만 빛난다. 구형 태블릿용으로 변화가 없으면 다시 그리지 않는다 |
| adizanni/floor3d-card | 627 | 2023-04 | 3D. README에 휴대폰 터치가 처리되지 않는다고 적혀 있어 피할 쪽 |
| matt8707/ha-fusion | 3.0k | 유지 중단 | 탭 뒤 상태가 안 바뀌면 아이콘 자리에 스피너, 20초 뒤 접음 |
| home-assistant/frontend(온도 조절) | | | ± 는 숫자만 바로 바꾸고 마지막 누름 1초 뒤 한 번 보낸다. 실패하면 되돌린다 |
| alpacalabs-de/hauspanel | 130 | | 아이콘 탭은 켜고 끄기, 나머지 탭은 상세. 난방 표시는 실제로 데울 때만 |

- 2026-12-09 다시 본 것(웹 검색 결과와 공식 문서 요약만 읽었다. 화면을 직접 띄워 보지는 않았다)
  - Home Assistant 방 카드(area card)에는 `features: - type: area-controls`가 있다. 커뮤니티 글에 따르면 방의 불을 한 번에 켜고 끄는 버튼이고, 하나라도 켜져 있는지 보인다. 이 버튼의 동작을 바꾸는 설정은 없다는 요청 글도 있다. → 전등이 둘 이상인 방에 "모두 끄기/켜기" 버튼을 두었다.
  - NeonPlan 3D 위키: "램프를 탭하면 켜고 끄기, 밀면 밝기, 길게 누르면 색". 방 전체 두 번 탭은 위키에서 확인하지 못했다(위 표의 내용은 12-06에 읽은 것).
  - Home Assistant 포럼 "꺼진 온도 조절기의 목표 온도를 숨길 수 있나": 꺼졌는데 21°가 보여 헷갈린다는 질문에 답은 "안 된다"뿐이었다(오래된 글). → 꺼진 난방에서 − 목표 + 줄을 숨겼다.
  - 출처: https://www.home-assistant.io/dashboards/area/ , https://community.home-assistant.io/t/customizable-light-button-action-in-area-card/797900 , https://github.com/Mastershort/neonplan3d/wiki , https://community.home-assistant.io/t/can-i-hide-the-target-temperature-on-thermostat-card-when-a-climate-control-is-off/657261
- 2D 평면에서 램프마다 `radial-gradient`로 빛을 깔거나 바닥 난방을 그린 공개 예시는 못 찾았다.
- GitHub에서 "wallpad"를 별 순으로 찾으면 RS485 연동(eigger/espcomponents 등)뿐이고 화면 참고거리는 없었다.
- 화면에 반영한 것: 램프 탭과 방 탭 나누기, 실제로 데우는 방(지금 온도 < 목표)만 바닥이 따뜻해지는 표시, 명령을 기다리는 동안 그 자리에서 깜박이기. 탭하자마자 켜진 것으로 그리는 방식(ha-fusion)은 따르지 않는다. 서버가 확인하기 전에는 "켜는 중"으로 둔다(`docs/dashboard.md` 5절).

## 4. 논문

DOI는 조사 때 Crossref·OpenAlex로 확인했다. 이 가운데 4편(Dai 2026, Woźniak 2026, Menon & Zapico 2025, Dai 2023)은 Crossref에서 제목과 학회를 다시 확인했다. 내용은 대부분 초록 기준이다.

| 논문 | 발견 | 이 화면에 주는 것 |
|---|---|---|
| Geeng & Roesner, CHI 2019 [doi](https://doi.org/10.1145/3290605.3300498) | 설치한 사람이 고르고 고치는 일을 대부분 맡는다 | 설치하지 않은 가족도 쓰고 대처할 수 있게 |
| Koshy et al., CHI 2021 [doi](https://doi.org/10.1145/3411764.3445598) | 함께 사는 사람(passenger user)은 스마트홈을 생활에 녹이기 어렵다 | 이름과 배치를 가족 기준으로 |
| Dai, Aliakseyeu, Funk, CHI 2026 [doi](https://doi.org/10.1145/3772318.3791082) | 주 사용자는 기능·시스템으로, 다른 가족은 공간·맥락으로 생각한다 | 기본 화면은 방 기준 |
| Woźniak et al., IMWUT 2026 [doi](https://doi.org/10.1145/3810237) | 방 배치 보기가 기기 목록 보기보다 고장 진단이 정확했다 | 방 배치를 기본으로, 세부는 단계적으로 |
| Schulz & Schoutsen, CHI EA 2026 [doi](https://doi.org/10.1145/3772363.3798963) | 로컬 운영을 택한 사람은 유지보수 부담을 진다 | 관리를 쉽게 |
| Weiser & Brown 1996 [링크](https://calmtech.com/papers/coming-age-calm-technology) | 정보를 시선의 주변부에 두면 고요하다 | 평소엔 조용하게 |
| Mankoff et al., CHI 2003 [doi](https://doi.org/10.1145/642611.642642) | 주변 화면용 휴리스틱이 심각한 문제를 더 찾았다 | 평가 체크리스트 |
| Pousman & Stasko, AVI 2006 [pdf](https://faculty.cc.gatech.edu/~john.stasko/papers/avi06.pdf) | 주변 화면의 4개 축(정보량, 알림 강도 등) | 알림 강도를 단계로 |
| Gouveia et al., UbiComp 2016 [doi](https://doi.org/10.1145/2971648.2971754) | 사용의 대부분이 약 5초짜리 훑어보기였다 | 5초 안에 읽히게 |
| Hargreaves et al., Energy Policy 2013 [링크](https://ueaeprints.uea.ac.uk/id/eprint/41902/) | 12개월 뒤 에너지 모니터는 배경으로 물러난다 | 숫자에 비교와 맥락을 붙인다 |
| Menon & Zapico, DIS 2025 [doi](https://doi.org/10.1145/3715336.3735692) | 늘 켜진 에너지 화면 4년. 생활에 녹아야 오래 간다 | 상시 노출에 맥락 |
| Pradhan et al., TOCHI 2020 [doi](https://doi.org/10.1145/3373759) | 신뢰성 문제가 실제 사용을 줄였다 | 실패를 숨기지 않는다 |
| Chen et al., ASSETS 2023 [doi](https://doi.org/10.1145/3597638.3608378) | 화면 출력은 좋아했지만 응답은 말로 했다 | 음성으로 조작, 화면으로 확인 |
| Porcheron et al., CHI 2018 [doi](https://doi.org/10.1145/3173574.3174214) | 음성 요청은 가족 대화와 섞여 일어난다 | 결과가 화면에 바로 보여야 |
| Yang & Newman, UbiComp 2013 [doi](https://doi.org/10.1145/2493432.2493489) | 학습형 온도조절기의 작동 원리를 사용자가 이해하기 어려웠다 | 바뀐 이유를 보인다 |
| Coppers et al., IMWUT 2020 [doi](https://doi.org/10.1145/3432225) | 자동 규칙이 언제 무엇을 바꿀지 미리 보이면 확신이 커진다 | 다음 예정 동작 표시 |
| Dai et al., CHI 2023 [doi](https://doi.org/10.1145/3544548.3581263) | 설명이 통제감을 낮출 수 있다 | 설명은 짧게, 요청할 때만 |
| Oh et al., CHI 2024 [doi](https://doi.org/10.1145/3613904.3642193) | 먼저 나서는 비서는 묻는 쪽이 사용자 주도권을 지킨다 | 자동 동작 전에 묻기 |
| He et al., CHI 2025 [doi](https://doi.org/10.1145/3706598.3713218) | LLM 에이전트는 실행 단계에 사람이 개입할 때 잘 된다 | LLM은 나중에, 계획을 보여 주고 확인 |
| King et al., IMWUT 2024 [doi](https://doi.org/10.1145/3643505) | 모호한 목표("아늑하게")를 기기 동작으로 바꾸는 데 실패 유형이 있다 | LLM은 보조로 |

못 찾은 것은 세 가지다.
- 실제 가정에서 LLM으로 스마트홈을 제어한 동료심사 현장 연구
- 클라우드 제어 지연을 화면에 어떻게 보여 줄지 다룬 논문
- 한국 월패드 UI 연구(찾아보지 않았다)

## 5. 설계 원칙

1. **한눈에 먼저.** 2~3m에서 5초 안에 읽히게 한다(Gouveia 2016). Nest Hub도 멀리 있으면 큰 글씨 핵심만 보여 준다.
2. **버튼이 곧 상태.** 카드 하나에 지금 상태와 주된 동작 하나만 둔다(HA tile 카드, Mushroom).
3. **명령은 세 단계로 보인다.** 눌림(0.1초 안) → "켜는 중"(sHome 2~10초) → 서버가 확인하면 "켜짐". 실패하면 되돌리고 알린다. 확인 전에 "켜짐"으로 그리지 않는다. 지연 표시를 직접 다룬 논문은 못 찾아서 이 항목은 추론이다(NN/g 응답 시간 한계, Pradhan 2020).
4. **방 기준, 맨 위에 요약.** "조명 3 · 난방 2방 · 환기 약" 같은 요약 줄을 두고, 그 아래 방 카드를 둔다. 이름은 음성 기기 이름과 같게 한다(HA Home, Dai 2026, Woźniak 2026).
5. **평소엔 조용히, 예외만 강조.** 급식 실패, 월패드 연결 끊김 같은 예외만 색과 배지로 띄운다(Weiser & Brown, Pousman & Stasko).
6. **바뀐 이유를 한 줄로.** "음성으로", "월패드에서", "22:00 루틴"처럼 쓰고, 긴 설명은 눌렀을 때만 연다(Yang & Newman 2013, Coppers 2020, Dai 2023).
7. **밤과 유휴 상태.** 조작이 없거나 밤이면 어두운 화면에 시계와 요약만 두고 렌더링을 멈춘다(WallPanel, kiosk-satellite).
8. **에너지는 비교와 함께.** "어제보다 ↑", "이번 달 예상"처럼 쓴다(Hargreaves 2013, Menon & Zapico 2025).
9. **터치 대상은 크게.** 최소 44×44 CSS px(WCAG 2.5.5). 멀리서 보는 Hub는 더 크게 한다.
10. **음성은 조작, 화면은 확인.** 음성 명령 결과가 화면에 곧바로 반영돼야 한다(Chen 2023, Porcheron 2018).
11. **방·기기 목록 하나에서 화면을 자동으로 만든다.** 손으로 짜는 맞춤은 최소로 한다(낡은 ha-fusion, wallpanel-android, Brush 2011).
12. **LLM은 나중에, 보조로.** 실행 전에 계획을 보여 주고 확인받는다. 로컬 실행을 우선한다(He 2025, Oh 2024).

## 6. 확인한 것, 추정, 못 찾은 것

- **확인한 것**
  - 별 수와 릴리스 날짜(위 방법대로)
  - WASM과 JS 크기 실측
  - 지금 서버 코드의 SSE 인증 문제와 변경 버림
  - 브리지가 API를 쓰는 것
  - 논문 서지
- **추정**
  - Hub에서 WASM 시작 시간
  - 네이티브 GUI WASM의 한글 글꼴 부담
  - 원칙 3의 근거 일부
  - 원칙 1의 실제 글자 크기
- **못 찾은 것**
  - Cast 수신기에서 장시간 SSE가 어떻게 되는지
  - **Nest Hub에 한글 글꼴이 있는지**(hubcheck 페이지에 한글이 있었지만 화면을 본 사람이 없다)
  - Cast 수신기에서 Hub 근접 감지를 쓸 수 있는지
  - gogpu의 운영 주체와 Linux arm64 지원

## 출처

- Go GUI
  - Gio https://gioui.org/doc/install/linux
  - Fyne IME 문제 https://github.com/fyne-io/fyne/issues/618
  - Cogent Core 렌더링 https://cogentcore.org/core/render
  - gogpu https://github.com/gogpu/ui
  - Wails v3 https://github.com/wailsapp/wails/releases
  - miqt https://github.com/mappu/miqt
  - GPUI https://github.com/zed-industries/zed/tree/main/crates/gpui , https://crates.io/crates/gpui
  - Jetson 그래픽 API https://docs.nvidia.com/jetson/archives/r35.4.1/DeveloperGuide/_sources/text/SD/Graphics/GraphicsAPIs.rst.txt
- 웹 연동
  - htmx 4 https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released
  - Datastar https://data-star.dev/reference/actions
  - datastar-go https://pkg.go.dev/github.com/starfederation/datastar-go/datastar
  - Chrome Local Network Access https://developer.chrome.com/blog/local-network-access
  - SSE 스펙 https://html.spec.whatwg.org/multipage/server-sent-events.html
  - coder/websocket https://pkg.go.dev/github.com/coder/websocket
  - coder/guts 사용 예 https://github.com/coder/coder/blob/main/scripts/apitypings/main.go
  - PocketBase UI https://github.com/pocketbase/pocketbase/blob/master/ui/README.md
- 대시보드
  - HA 대시보드 https://www.home-assistant.io/blog/2024/03/04/dashboard-chapter-1/ , https://www.home-assistant.io/blog/2024/07/26/dashboard-chapter-2/ , https://www.home-assistant.io/blog/2026/02/04/release-20262/
  - 응답 시간 https://www.nngroup.com/articles/response-times-3-important-limits/
  - 터치 대상 크기 https://www.w3.org/WAI/WCAG22/Understanding/target-size-enhanced.html
  - Nest Hub 근접 감지 https://blog.google/products-and-platforms/devices/google-nest/ultrasound-sensing/
- 논문: 4절 표의 링크
