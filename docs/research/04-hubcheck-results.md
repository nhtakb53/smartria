# hubcheck 실측 결과

`experiments/hubcheck`로 집 Nest Hub 2세대를 직접 잰 결과다. 실행은 집의 Windows 11 PC에서 원격으로 했다.

## 1회차: 빠른 점검 (2026-12-02 13:41, mode funke, 1분)

원본: 실행 PC의 `hubcheck-results/20261202-134123/`

### 연결

| 항목 | 결과 |
|---|---|
| Hub 찾기(mDNS) | 됨. 이름 "네스트허브", 모델 Google Nest Hub, 172.30.1.23:8009 |
| 띄우기 전 화면 | Backdrop(대기 화면) |
| DashCast 실행과 URL 로드 | 됨. 띄운 뒤 1.4초 만에 페이지 로드 |
| go-chromecast 저수준 연결(`cast.Connection`) | LAUNCH, GET_STATUS, STOP, 앱 채널 CONNECT, 커스텀 네임스페이스 전송 모두 됨 |
| 페이지 유지 | 관찰한 1분 동안 유지. 보고된 "30초 만에 대기 화면 복귀"는 없었음 |
| 종료 | STOP으로 DashCast를 끄면 Hub가 원래 화면으로 돌아감 |

### Hub 브라우저

| 항목 | 결과 | 설계 영향 |
|---|---|---|
| UA | Fuchsia, Chrome 152, CrKey 1.56.5 | |
| Cast SDK(CAF) | 3.0.0162, READY와 SENDER_CONNECTED 정상 | |
| 화면 | 페이지 영역 1024x600, dpr 1 (screen 값은 1280x720로 보고됨) | 1024x600 기준으로 그린다 |
| CPU | 4코어 | |
| WebGL2 | 됨. Mali-G31, ANGLE on Vulkan 1.3, 최대 텍스처 16384 | 가벼운 캔버스 애니메이션은 가능 |
| WebGPU | **없음**(`navigator.gpu` 없음) | GPUI 웹(WebGPU) 같은 방식은 Hub에서 못 쓴다 |
| WASM | 됨. SharedArrayBuffer 없음(스레드 불가) | |
| 터치 입력 | `maxTouchPoints` 2, pointer coarse, SDK `touch_input_supported: true` | 이번엔 아무도 터치하지 않아 전달 여부는 미확인 |
| 음성 인식 API | 객체는 있음(`webkitSpeechRecognition`) | 마이크가 막혀 있어 실제 동작은 의심스럽다 |
| 음성 합성 API | 객체는 있으나 **음성 0개** | Hub 안에서 TTS 불가. 응답 음성은 서버가 만든다 |
| 로컬 저장소, WebSocket | 됨 | |

### 소리 (터치 없이, DashCast로 띄운 HTTP 페이지)

| 방법 | 결과 |
|---|---|
| Web Audio | AudioContext가 `suspended`로 남음 |
| `<audio>` 재생 | `NotAllowedError: play() failed because the user didn't interact with the document first` |
| 음성 합성 | `not-allowed` |

DashCast로 띄운 페이지는 일반 브라우저처럼 **자동 재생이 막힌다**. "등록한 Cast 앱은 터치 없이 소리가 난다"는 블로그 보고와 맞는다. 그런데 그 예외가 등록한 수신기 URL의 출처(origin)에만 주어진다면, 설계 6.2의 A 방식(시작 페이지에서 Jetson의 `http://` 페이지로 이동)도 막힐 수 있다. 확인할 것이 두 가지다.
- Cast 미디어 플레이어(`cast-media-player`, PlayerManager)로 재생하면 막히지 않는지. 2회차에서 시험한다.
- 등록한 우리 앱의 출처에서 직접 재생되는지. Cast 앱 등록 뒤 시험한다.

### 마이크

| 항목 | 결과 |
|---|---|
| 보안 컨텍스트 | 아님(HTTP) |
| `navigator.mediaDevices` | 없음 |
| `permissions.query({name:'microphone'})` | `denied` |
| Permissions-Policy | microphone 허용(true) |

HTTP 페이지라서 판정할 수 없다. HTTPS로 다시 시험해야 한다.

## 2회차: 화면 유지 (2026-12-02 13:49, mode funke, 12분)

원본: 실행 PC의 `hubcheck-results/20261202-134937/`

| 항목 | 결과 |
|---|---|
| 페이지 유지 | **12분 내내 유지.** 10분 세션 종료와 30초 복귀 모두 없었음 |
| 페이지 생존 신호 | 30초마다 `alive` 보고가 끝까지 옴(`visibility: visible`) |
| 송신기 연결 | hubcheck가 12분 동안 연결을 유지(5초마다 PING, GET_STATUS) |
| 소리, 마이크 | 1회차와 같음(자동 재생 막힘, HTTP라 마이크 API 없음) |
| Cast 플레이어 소리 시험 | 이번 실행은 mode funke라 시험하지 않음 |

설정은 `touchScreenOptimizedApp`, `disableIdleTimeout`, `skipPlayersLoad`, 터치 오버레이 숨김이다. 이 설정에 송신기 연결을 유지하면 더미 미디어 없이도 12분 넘게 화면이 유지된다. smartria의 화면 지킴이도 송신기 연결을 계속 유지하므로 같은 조건이다. 송신기가 끊긴 상태에서 얼마나 버티는지는 아직 재지 않았다.

## 3회차: HTTPS 마이크 (2026-12-03 10:40, mode funke, 3분, 소리 시험 끔)

Jetson에서 실행했다. 임시 HTTPS 주소(cloudflared 빠른 터널)로 같은 테스트 페이지를 DashCast로 띄웠다. 집에 사람이 없어 터치 시험은 못 했다.

| 항목 | 결과 |
|---|---|
| 보안 컨텍스트 | 예(HTTPS) |
| `navigator.mediaDevices.getUserMedia` | 있음 |
| `permissions.query({name:'microphone'})` | **`denied`** |
| Permissions-Policy | microphone 허용(true) |
| `enumerateDevices` | `audioinput` 1개, `audiooutput` 1개(이름은 숨김) |
| 터치 없이 `getUserMedia({audio:true})` | **`NotFoundError: Requested device not found`** |
| 페이지 유지 | 3분 내내 유지 |

- 확인한 사실: 공개 수신기(DashCast)로 띄운 HTTPS 페이지에서 마이크 API는 있지만, 권한이 처음부터 `denied`이고 실제로 열면 장치를 찾지 못한다.
- 추정: Cast 런타임이 웹 페이지에 Hub 마이크를 내주지 않는 것으로 보인다. `denied`는 사용자에게 묻지 않고 거절하는 상태라, 터치해도 바뀔 가능성은 낮다.
- 남은 불확실성: 화면을 터치한 뒤에 다시 여는 경우, 등록한 우리 Cast 앱의 출처에서 여는 경우. 둘 다 아직 시험하지 않았다.
- 덧붙임: 집 PC에서는 Hub의 Cast 포트(8009) TLS 연결이 handshake 중에 끊겼다(Go와 openssl 모두). 같은 시각 Jetson에서는 정상이었다.
  - 원인(11:00 확인): 다른 프로젝트가 띄우고 정리하지 못한 헤드리스 Chrome 52개가 집 PC에 남아 있었다.
  - Chrome은 켜지면 LAN의 Cast 기기를 찾아 연결해 둔다. 그래서 집 PC에서 Hub 8009로 연결 32개가 열려 있었다.
  - Hub는 연결이 이만큼 쌓이면 새 연결을 TLS 응답 없이 끊는 것으로 보인다(추정. 32가 한도인지는 모른다).
  - 그 Chrome들을 끄자 연결이 0개가 됐고 집 PC에서도 바로 붙었다.
  - 이 증상이 보이면 `Get-NetTCPConnection -RemoteAddress <Hub IP> -RemotePort 8009`로 쌓인 연결부터 본다.
- 11:00에 집 PC에서 같은 조건으로 다시 돌렸다. 결과는 위 표와 같다(`denied`, `NotFoundError`, 3분 유지). 이번 결과에서 브라우저는 Chrome 152, CrKey 1.56.5, Fuchsia였고, 음성 인식 API(`SpeechRecognition`)는 있다고 보고됐다. 다만 마이크가 막혀 있으니 쓸모는 없을 것으로 본다(추정).

## 다음 시험

| 순서 | 시험 | 필요한 것 |
|---|---|---|
| 2 | `run-basic.bat`(mode both, 최대 12분): 10분 세션 종료가 있는지, Cast 플레이어로 소리가 나는지 | 없음 |
| 3 | 집에 사람이 있을 때: 화면 터치 전달, 터치 뒤 소리, 터치 뒤 마이크, "OK Google" 뒤 동작 | 집에 있는 사람, HTTPS 주소 |
| 4 | ~~HTTPS 마이크 시험~~ 3회차에서 함. 터치 없이는 막힘 | |
| 5 | 등록한 우리 Cast 앱으로 자동 재생과 마이크 | Cast 개발자 등록($5), Hub 시리얼, HTTPS 호스팅 |
