# smartria 설계 초안

상태: 분석·설계와 확인 실험 단계. 본 서버 구현 전이다. (2026-12-02 갱신)

근거 조사는 `docs/research/`에 있다.

| 파일 | 내용 |
|---|---|
| `01-nest-hub.md` | Nest Hub 공식 도구, Cast 수신기 제약, GitHub 참고 프로젝트 |
| `02-device-control.md` | LG ThinQ, SmartThings, Google Home 기기 제어 |
| `03-voice.md` | 음성 방아쇠, 호출어, 한국어 STT·TTS, 마이크 |
| `04-hubcheck-results.md` | Nest Hub 실측: 화면 유지, 브라우저, 소리, 마이크 |
| `06-shome.md` | 아파트 월패드(sHome) 클라우드 API 연동 |
| `09-dashboard.md` | 대시보드: Go GUI, Go와 화면 연동, 스마트홈 대시보드 동향과 논문. 설계는 `docs/dashboard.md` |

## 1. 목표

- Nest Hub 2세대를 **전용 화면**으로 쓴다. Google 기본 화면으로 돌아가면 다시 띄운다.
- 화면 터치와 **음성**으로 집 기기를 제어한다. 대상은 **아파트 월패드 기기(sHome: 조명, 난방, 냉방, 환기, 커튼, 가스, 홈모드)**, Google Home 연동 기기, SmartThings 기기, LG ThinQ 기기다. sHome 앱이 불편해서 이를 대신하는 것이 가장 큰 목적이다.
- 나에게 맞는 **루틴**을 만든다. 시작 조건은 음성, 시간, 기기 상태, 화면 버튼이다.
- 가능하면 호출어와 음성 처리까지 직접 만든다. 호출어는 집 강아지 이름과 겹치지 않는 별도 이름으로 한다(집에서 강아지를 자주 부르기 때문).
- 응답 목소리는 AI로 생성한 목소리를 쓴다.

## 2. 하지 않을 것

- Nest Hub 루팅이나 OS 교체. Hub 기본 기능(Google 어시스턴트, Cast, Matter 허브)은 그대로 쓴다.
- Python. 서버는 Go로 만든다. Matter는 Node 사이드카에 맡긴다.
- 인터넷에 서버 노출. 처음에는 집 LAN 안에서만 동작한다.
- Home Assistant 도입. 기기 종류가 늘어 직접 연동 부담이 커지면 다시 검토한다.

## 3. 정한 것

| 항목 | 결정 | 이유 |
|---|---|---|
| 서버 언어 | Go | Cast 라이브러리가 Rust보다 활발하다. 다른 개인 프로젝트에서도 Go를 쓰고 있다 |
| 서버 위치 | Jetson Xavier NX 8GB, JetPack 5.1.8 / Ubuntu 20.04로 재설치함. 집에 둔다 | 같은 LAN에서 늘 켜져 있어야 Cast로 화면을 띄울 수 있다. 옮기기 전 실험은 집의 Windows 11 PC에서 원격으로 한다 |
| 화면 | 직접 만든 Cast Web Receiver(가벼운 HTML/CSS/JS) | Hub에 화면을 띄우는 공식 경로가 이것뿐이다. GPU 캔버스 UI(GPUI, Gio)는 Hub에서 검증되지 않았고 무겁다 |
| Cast 앱 | Cast Developer Console에 등록($5, 1회) | 공개 수신기(DashCast)는 2022년 이후 멈췄다. 등록 앱은 터치 없이 소리를 낼 수 있다 |
| 아파트 월패드 | sHome 클라우드 API를 Go로 직접 연동(첫 번째 어댑터) | 배선 없이 계정만으로 된다. 참고 구현 `ripe-avocado/shome_ha`(MIT) |
| LG ThinQ | Go에서 ThinQ Connect API 직접 연동 | 무료이고 엔드포인트가 단순하다 |
| Google Home 기기 | Matter 기기만 멀티 어드민으로 공유받아 직접 제어 | 서버용 공식 API가 없다. Home MCP는 미국·영어 한정이다 |
| 음성 | 두 단계. 1단계는 Google 루틴 방아쇠, 2단계는 Jetson 마이크 | Hub 마이크를 쓸 공식 경로가 없다 |
| 호출어 | 강아지 이름은 쓰지 않는다. 별도 이름(미정) | 집에서 강아지를 자주 불러서 오작동한다 |
| 응답 목소리 | AI 생성 목소리 | 사용자 결정. 실제 사람 목소리 복제는 하지 않는다 |

## 4. 조사에서 나온 제약

- Hub 화면에서 우리 앱을 여는 버튼이 없다. 서버가 Hub를 계속 지켜보다 띄운다.
- 우리 앱은 여러 이유로 닫힌다. "OK Google" 호출, 음악 재생, 펌웨어 업데이트, 재생 없는 세션의 약 10분 종료, 일부 보고된 약 30초 복귀가 있다. **다시 띄우는 로직이 핵심 기능**이다.
- 터치는 미디어 세션이 열려 있을 때만 앱에 전달된다는 보고가 있다. Cast 미디어 오버레이가 터치를 가로챈다는 사례도 있다.
- Hub 마이크는 수신기에서 열리지 않았다(2026-12-03, 터치 없는 HTTPS 페이지, 권한 `denied`). 터치 뒤와 등록한 앱은 아직 시험하지 않았다.
- SmartThings API는 2026-11-04부터 유료(Developer Plan 월 $4.99)다. 2026-12-15 이후 플랜 없는 연동은 막힐 수 있다.
- 2026-12-09 사용자는 SmartThings를 쓰지 않기로 했다: "그정도로돈내면서 할거까진 아닌데". 집 세탁기·건조기(삼성)가 SmartThings에 있어서, 화면에 남은 시간을 넣는 일도 하지 않는다. Google Home에도 보이지만 Google Home 상태를 서버가 읽을 API는 한국에 없다(`research/02-device-control.md`).
- Gemini for Home 한국어가 2026년 12월 출시 예정이다. 루틴의 음성 시작 조건이 바뀔 수 있다.
- Node 22(Matter 사이드카)는 glibc 2.28 이상이 필요하다. Jetson Nano(Ubuntu 18.04)라면 Docker가 필요하다.

## 5. 전체 구조

```text
[Nest Hub 2세대]
  전용 화면 (우리 수신기 웹페이지)
     ▲ Cast로 띄우기, 다시 띄우기
     ▲ SSE로 상태 받기, POST로 명령 보내기
  "OK Google, 잘 자"
     └ Google 루틴 → Matter 가상 기기 켜기

[Jetson]
  smartria (Go 바이너리)
     cast      Hub 찾기, 우리 앱 띄우기, 닫히면 다시 띄우기
     web       화면 파일, API, SSE, TTS 음성 파일
     routine   루틴 실행
     device    ThinQ / SmartThings / Matter 어댑터, 상태 저장
  smartria-voice (Go, 2단계)
     USB 마이크 → 호출어 → STT → 의도 → smartria에 명령
  matter 사이드카 (Node, Docker)
     브리지      가상 기기를 Google Home에 노출, 켜지면 smartria에 알림
     컨트롤러    Google Home에서 공유받은 Matter 기기 제어

[클라우드]
  LG ThinQ API, SmartThings API(유료 결정 시), STT·TTS·LLM(2단계)
```

## 6. 구성 요소

### 6.1 cast: 화면 지킴이

Hub 상태를 주기적으로 확인하고 상황에 따라 움직인다.

| Hub 상태 | 동작 |
|---|---|
| 우리 앱 실행 중 | 유지. 필요하면 9분마다 더미 미디어를 다시 로드해 세션을 살린다 |
| 기본 화면(앰비언트, 사진 액자) | 우리 앱을 띄운다 |
| 다른 앱이 재생 중(YouTube, 음악) | 건드리지 않는다. 끝나고 기본 화면으로 돌아가면 띄운다 |
| 어시스턴트 응답 직후 | 잠깐 기다렸다 띄운다. 음성 루틴이 들어오면 바로 띄워 응답을 보여 준다 |
| Hub 연결 끊김(재부팅, 공유기 재시작) | 다시 찾고 연결되면 띄운다 |

- Hub는 mDNS(`_googlecast._tcp`)로 찾는다. 찾기에 실패할 때를 대비해 고정 IP도 설정할 수 있게 한다. 공유기에서 Hub와 Jetson에 DHCP 고정 주소를 준다.
- Cast 클라이언트는 둘 중 하나다. `vishen/go-chromecast`를 라이브러리로 쓰거나, `okchum/mantel-cast`처럼 Cast v2(TLS 8009 + protobuf)를 직접 구현한다. go-chromecast가 커스텀 앱 ID 실행과 커스텀 메시지를 지원하는지 0단계에서 확인하고 정한다. 어느 쪽이든 `Caster` 인터페이스 뒤에 둔다.

### 6.2 수신기 화면

- 크기는 1024x600을 기준으로 그린다(실측 확인). 무거운 프레임워크 없이 HTML/CSS와 작은 JS로 만든다. Hub 브라우저는 Chrome 152(Fuchsia)이고 WebGL2는 되지만 WebGPU는 없다.
- Hub 안에는 음성 합성 음성이 없다(실측 0개). 응답 음성은 서버가 만들어 보낸다.
- 시작할 때 Cast SDK(CAF) 설정을 이렇게 한다.
  - `touchScreenOptimizedApp: true`로 터치 앱으로 등록한다.
  - `disableIdleTimeout: true`로 대기 시간 제한을 끈다.
  - 미디어 오버레이를 숨긴다.
- 서버와 SSE로 연결해 기기 상태를 받고, 터치는 POST 명령으로 보낸다. 끊기면 다시 연결한다. 화면 배치, 상태 표시, 서버 쪽 변경은 `docs/dashboard.md`(2026-12-06)를 따른다.
- 화면 구성(초안)
  - 캐릭터: 시간, 날씨, 집 상태, 루틴 실행에 따라 장면이 바뀐다. 잠, 외출, 기다림 같은 장면이다.
  - 기기 버튼: 자주 쓰는 기기와 루틴 몇 개.
  - 시계와 날씨.
- 응답 음성은 서버가 만든 음성 파일 URL을 받아 `<audio>`로 재생한다.
- 화면용 캐릭터 그림은 따로 만들어야 한다.

**수신기 주소 문제**

Cast 콘솔에는 수신기 URL을 HTTPS로 등록하는 것으로 알고 있다(0단계에서 확인). 그런데 HTTPS 페이지는 LAN의 `http://` 서버를 부를 수 없다(혼합 콘텐츠 차단). 방법은 둘이다.

| 방법 | 내용 | 장단점 |
|---|---|---|
| A. 시작 페이지에서 이동 | 정적 호스팅(GitHub Pages 등)에 HTTPS 시작 페이지를 둔다. 그 페이지가 Jetson의 `http://` 수신기로 이동한다 | 도메인과 인증서가 필요 없다. DashCast와 Funke가 쓰는 방식이라 Hub에서 동작이 검증됐다. 대신 이동한 페이지가 Cast SDK를 다시 시작해야 한다 |
| B. Jetson에서 HTTPS | 내 도메인의 하위 이름을 Jetson LAN IP로 가리키고, DNS-01로 인증서를 받는다 | 구조가 깔끔하다. 대신 도메인과 인증서 갱신이 필요하다 |

A로 시작하고, 문제가 생기면 B로 옮긴다.

실측(`docs/research/04-hubcheck-results.md`): DashCast로 이동한 HTTP 페이지는 터치 전까지 자동 재생이 막혔다. 등록 앱의 자동 재생 예외가 등록 URL의 출처에만 적용된다면 A 방식에서도 소리가 막힌다. 그 경우 Cast 미디어 플레이어로 재생하거나 B 방식으로 간다. 확인 전까지 이 결정은 보류한다.

### 6.3 web: 서버 API

| 경로 | 하는 일 |
|---|---|
| `GET /ui/` | 화면 파일(바이너리에 포함). Hub, 태블릿, 폰이 같이 쓴다 |
| `GET /api/events` | SSE: 상태 변경 전달(`docs/dashboard.md` 4절) |
| `GET /api/devices` | 기기 목록과 상태 |
| `POST /api/devices/{id}/command` | 기기 명령 |
| `POST /api/routines/{id}/run` | 루틴 실행 |
| `POST /api/voice/intent` | 2단계 음성 프로세스가 인식 결과를 넘기는 곳 |
| `POST /hooks/matter` | Matter 사이드카가 가상 기기 변화를 알리는 곳 |
| `GET /tts/{id}.mp3` | 응답 음성 파일 |
| `GET /healthz` | 상태 확인 |

명령 요청은 토큰을 요구한다. 수신기는 URL로 토큰을 받는다.

### 6.4 device: 기기 계층

- 모든 기기를 하나의 모양으로 다룬다. 필드는 ID, 이름, 방, 출처(shome, thinq, smartthings, matter), 기능 목록, 현재 상태다.
- 기능은 실제 기기를 보고 필요한 것만 만든다. 후보는 켜기·끄기, 밝기, 모드, 온도다.
- 어댑터마다 할 일은 넷이다: 목록, 상태 조회, 명령, 상태 변화 구독.

| 어댑터 | 연결 | 상태 변화 받기 |
|---|---|---|
| shome | sHome 클라우드 REST, 계정 로그인(고정 기기 ID) | 1분 폴링(표시용) + 명령 전 그 기기 읽기, 제어 직후 빠른 재조회. 명령 확인과 재전송 |
| thinq | ThinQ Connect REST, 개인 토큰(PAT) | MQTT 푸시 |
| smartthings | REST, OAuth(유료 플랜) | 폴링 또는 SSE |
| matter | 사이드카의 컨트롤러 API(로컬) | Matter 구독 |

- 상태는 메모리에 두고 파일로 스냅샷을 남긴다. 상태가 바뀌면 화면과 루틴 엔진에 알린다.

### 6.5 routine: 루틴 엔진

루틴은 설정 파일 하나에 적는다. 바뀌면 다시 읽는다.

```yaml
- id: good-night
  name: 잘 자
  triggers:
    - google: 잘자              # 1단계: Google 루틴이 켜는 가상 기기
    - voice: [잘 자, 자러 갈게]   # 2단계: 직접 인식한 문장
    - button: good-night          # 화면 버튼
    - time: "23:30"
  actions:
    - device: 거실 조명
      command: off
    - device: 안방 에어컨
      command: mode
      value: sleep
    - screen: sleep               # 자는 장면
    - say: 잘 자요                # Hub 스피커로 응답
```

- 시작 조건: Google 가상 기기, 음성 문장, 화면 버튼, 시간, 기기 상태 변화.
- 동작: 기기 명령, 화면 장면 바꾸기, 말하기, 기다리기, 조건 분기.
- 실행 기록을 남겨 화면과 로그에서 볼 수 있게 한다.

### 6.6 음성 1단계: sHome 기기를 Matter로 Google Home에 노출 (2026-12-02 변경)

처음 계획은 "OK Google" 맞춤 문구 루틴이 가상 스위치를 켜게 하는 방식이었다. sHome 제어가 실측으로 확인된 뒤, **기기 자체를 Matter 기기로 노출하는 방식**으로 바꿨다. Google Home은 Matter의 On/Off Light, Thermostat, Fan과 브리지를 공식 지원한다.

```text
"OK Google, 거실 불 켜 줘" / "거실 난방 22도로 맞춰 줘" / "환기 켜 줘"
  → Nest Hub (Google Assistant)
  → Matter 브리지 (sidecar/matter-bridge, matter.js, Docker, Jetson)
       조명 8개 = On/Off Light, 난방 4개 = Thermostat(난방만), 환기 = Fan
  → smartria 내부 API (127.0.0.1:8730, 토큰)
  → sHome 클라우드 → 월패드 → 기기
```

- 맞춤 문구를 하나씩 만들 필요가 없다. Google이 조명, 난방, 환기로 알아듣는다. Nest Hub 화면과 Google Home 앱에서도 제어된다.
- "잘 자" 같은 묶음 명령은 Google Home 루틴으로 만든다.
- 브리지 구성은 `RiDDiX/home-assistant-matter-hub`(matter.js 기반, Google에서 널리 쓰임)를 참고했다. 온도조절기에 온도 표시 설정 클러스터를 넣고, 팬은 MultiSpeed와 OnOff를 함께 둔다.
- 등록은 집에서 한다(Jetson, 폰, Hub가 같은 네트워크). 테스트 VID(0xFFF1)라 Google Home Developer Console에 같은 VID/PID의 Matter 통합이 필요할 수 있다.
- 플랜 B: 등록이나 호환에 막히면 Home Assistant + `ripe-avocado/shome_ha` + home-assistant-matter-hub 조합으로 바꾼다.
- 진행(2026-12-02): smartria 서버와 브리지 모두 Jetson에 배포. 시험용 컨트롤러로 Matter 켜기·끄기 → 실제 조명 제어 확인(7.7초, 9.1초). 페어링 코드는 무작위로 바꿨다. 남은 일은 집에서 Google Home 등록(`docs/home-setup.md`).

**smartria 내부 API (브리지, 나중에 Hub 화면이 쓴다)**

| 요청 | 내용 |
|---|---|
| `GET /api/devices` | `{"devices":[…], "complete":bool}`. `complete`는 모든 소스(sHome, PC 스위치)가 처음 상태를 다 내보냈는지다. sHome은 한 번의 폴링에서 모든 종류를 읽어야 준비된다. 서버를 막 켰을 때는 PC 스위치가 sHome보다 몇 초 먼저 보여서, `false`인 동안 목록에 없는 기기는 늦는 것일 뿐이다(2026-12-02 추가) |
| `POST /api/devices/{id}/command` | `{"on":bool}`, 난방 `{"target":°C}`, 환기 `{"speed":"low|medium|high"}`. 바로 202로 답하고 백그라운드에서 적용 |
| `GET /api/events` | SSE. 접속하면 전체 상태, 이후 바뀔 때마다 한 건 |

- 기기 id: `light-01`~`light-08`, `heater-01`, `heater-03`~`05`, `fan-01`
- 명령을 받으면 바로 바뀐 상태를 `pending:true`로 보여 주고, sHome에서 실제 상태를 확인하면 `pending:false`로 바꾼다. 8초 안에 반영이 안 보이면 한 번 다시 보낸다.
- 한 기기의 명령은 들어온 순서대로 하나씩 보낸다(기기별 대기열). 반영 확인에 약 8초 걸려서 그 사이에 다음 명령이 자주 들어온다.
  - 뒤에 명령이 남아 있으면 앞 명령이 끝나도 마지막으로 요청한 상태를 계속 `pending:true`로 보여 준다. 예전에는 앞 명령의 결과로 잠깐 되돌아가서 Google Home에서 상태가 오락가락했다(2026-12-02 수정).
  - 아직 시작하지 않은 명령은 새 명령과 합친다(값마다 마지막 것). 앞 명령이 방금 확인한 상태로 이미 그런 값은 보내지 않는다. 켜기·끄기·켜기를 연달아 누르면 켜기 한 번만 나간다.
  - 폴링 응답이 명령이 끝나기 전에 요청한 것이면 그 기기 값은 버린다. 늦게 온 옛 상태가 방금 확인한 상태를 덮지 않게 한다.
- 한 종류(조명, 난방, 환기)의 상태 읽기가 3분(`OfflineAfter`) 넘게 계속 실패하면 그 종류의 기기를 연결 끊김(`online:false`)으로 내보내고, 다시 읽히면 바로 되돌린다. 예전에는 sHome이나 네트워크가 멈춰도 마지막 상태가 온라인으로 남았다(2026-12-02 수정).
- 조명과 난방 명령은 바로 보낸다. 켜기/끄기, 설정 온도처럼 값 자체라 이미 그 상태여도 해가 없고, 미리 읽으면 약 2.2초 늦어진다(실측). 난방 켜기/끄기 명령에는 온수 여부도 들어가는데, 이 집은 지역난방이라 온수 필드가 모두 비어 있어 항상 0을 보낸다.
- 환기 명령만 보내기 전에 그 기기 상태를 sHome에서 읽는다. 벽 스위치나 월패드로 꺼진 것을 서버가 아직 모를 수 있고, 꺼져 있으면 단을 바꾸기 전에 켜야 해서다. 읽어 보니 이미 그 상태인 단계는 보내지 않는다(2026-12-02 변경).
- 브리지도 같은 값 요청을 걸러 내지 않고 서버로 넘긴다. matter.js는 값이 실제로 바뀔 때만 속성 이벤트를 내므로, on/off는 명령(On, Off, Toggle 등) 자체를 가로챈다. 난방 모드·설정 온도와 환기 단은 속성 쓰기라 같은 값이면 브리지까지 오지 않는다. 이 경우는 다음 폴링까지 늦을 수 있다.
- 폴링은 화면 표시와 실내 온도용으로 1분(`POLL_SECONDS`, 최소 15초), 명령을 보낸 직후 15초 동안은 3초. 벽 스위치로 바꾼 상태가 Google Home에 보이기까지 최대 약 1분.
- 한 번의 폴링은 모든 종류를 다 읽은 뒤 한꺼번에 내보낸다. 읽는 데 몇 초 걸려서(난방만 약 5초), 서버를 막 켰을 때 브리지가 일부만 있는 목록을 받으면 나머지를 빠진 기기로 봤다(2026-12-02 수정).

#### PC 켜기(Wake-on-LAN, 2026-12-02 추가)

- 집 PC를 밖에서 켜려고 만들었다. ipTIME의 원격 PC 켜기는 ipTIME이 KT 공유기 아래 허브 모드가 된 뒤로 밖에서 닿지 않는다.
- 서버의 `internal/wol`이 PC를 `switch` 기기(`id: pc`) 하나로 보여 준다. 브리지는 이것을 Matter 콘센트(OnOffPlugInUnit, 0x010A)로 노출한다.
- 켜기 명령이 오면 Jetson이 매직 패킷(0xFF 6바이트 + MAC 16번)을 `255.255.255.255:9`로 세 번 보낸다. Jetson은 PC와 같은 LAN에 늘 켜져 있으니 인터넷 쪽 포트를 열 필요가 없다. Google Home 앱이나 "OK Google, 컴퓨터 켜 줘"로 밖에서도 켠다.
- 켜짐 여부는 PC의 TCP 포트(`PC_PROBE`, 이 집은 원격 데스크톱 포트)에 접속되는지로 본다. 접속 거절(RST)도 PC가 답한 것이라 켜짐으로 본다. 방화벽이 버리는 포트는 꺼진 것과 구별이 안 돼서 쓰지 않는다. 평소 1분, 깨우는 중에는 3초마다 본다.
- 깨운 뒤 최대 3분 동안은 켜는 중(`pending:true`, 켜짐)으로 보여 주고, 그때까지 답이 없으면 꺼짐으로 돌아간다.
- 끄기는 못 한다. 끄기 명령은 오류로 돌려주고, 브리지는 화면을 서버 값(켜짐)으로 되돌린다.
- 설정: Jetson의 `smartria.env`에 `PC_WOL_MAC`, `PC_PROBE`(`<PC IP>:<포트>`), `PC_NAME`(기본 "컴퓨터"), `PC_WOL_BROADCAST`(선택, 쉼표로 여러 개). `PC_WOL_MAC`이 없으면 이 기능은 꺼진다.

#### 자동급식기(Tuya, 2026-12-03 추가)

- 기기: 페블펫 자동급식기 PFD-001 Pro(IPF-W100). 스마트라이프 앱으로 쓰는 Tuya 와이파이 기기(분류 `cwwsq`, 로컬 프로토콜 3.4). Google Home에는 급식기 종류가 없어서 스마트라이프 연동으로는 음성 급식이 안 된다.
- 서버의 `internal/tuya`가 집 안에서 급식기(TCP 6668)에 직접 붙는다. 클라우드를 거치지 않는다. 필요한 로컬 키는 Tuya 개발자 프로젝트에서 한 번 받는다(`experiments/tuyacheck`). 급식기를 앱에서 다시 등록하면 키가 바뀐다.
- `internal/feeder`가 급식 횟수마다 `switch` 하나(`feeder-<n>`, 이름 "<이름> <n>번")를 만든다. 켜면 수동 급식(DP 3)에 n을 쓰고, 급식 상태(DP 4)가 `done`이 될 때까지 켜는 중으로 보였다가 스스로 꺼진다. 끄기는 아무것도 하지 않는다.
- 급식기는 쓰기에 확인 응답만 하고 쓴 DP 3을 돌려주지 않는다(2026-12-03 실측). 그래서 `tuya.Set`은 확인 응답이 오면 3초 기다렸다가 성공으로 보고, 끝은 DP 4로 확인한다. 실측: 명령 받음 → 3초 → 급식 명령 보냄 → 4초 → 급식 끝(DP 14=5).
- 1분 안에 다시 온 급식 명령은 무시한다(두 번 말하거나 루틴과 직접 명령이 겹칠 때). 하루 횟수 제한은 두지 않았다(사용자 결정).
- 공장 초기화(DP 24)는 쓰지 않는다. 고장·사료 부족(DP 13)은 바뀔 때 로그에 남긴다(화면 표시는 나중).
- 급식기 IP가 DHCP로 바뀌면(실측 .81 → .10) UDP 6666/6667 알림에서 기기 ID로 새 주소를 찾는다.
- 설정(Jetson `smartria.env`): `FEEDER_KEY`, `FEEDER_ID`, `FEEDER_ADDR`(선택, host:6668), `FEEDER_NAME`, `FEEDER_BUTTONS`(예: `5`, `1,3,5`).

### 6.7 음성 2단계: Jetson 마이크

```text
USB 마이크(처음에는 집에 있는 것, 부족하면 ReSpeaker Lite)
  → 시작 신호: 처음에는 화면의 캐릭터를 터치, 나중에는 전용 호출어(강아지 이름과 다른 이름, 미정)
  → 한국어 스트리밍 STT
  → 의도 파악: 루틴의 voice 문장 매칭 → 안 맞으면 LLM(기기·루틴 목록을 도구로 줌)
  → smartria에 명령(POST /api/voice/intent)
  → 응답 문장 → TTS → Hub 화면에서 재생
```

- 별도 프로세스 `smartria-voice`로 만든다. sherpa-onnx Go API가 cgo를 써서, 본 서버를 cgo 없이 작업 PC에서 바로 크로스 빌드할 수 있게 분리한다.
- 시작 신호는 단계를 밟는다.
  1. 화면 터치: 캐릭터를 누르면 듣는다. 오탐이 없다.
  2. 호출어: sherpa-onnx 한국어 스트리밍 인식으로 전용 호출어를 찾는다. 강아지 이름이 들어간 말에는 반응하지 않게 한다. 오탐이 크면 openWakeWord를 한국어 합성 음성으로 학습한다.
- STT는 클라우드 스트리밍으로 시작한다(리턴제로 RTZR 무료 600분, 클로바 스피치 중 선택). Jetson이 버티면 sherpa-onnx 한국어 모델로 로컬 인식을 시험한다.
- TTS는 클라우드로 시작하고, 지연이나 비용이 문제되면 로컬(Supertonic 3, MeloTTS)을 시험한다.
- 0단계에서 Hub 마이크가 수신기에서 열리면 설계가 바뀐다. 그러면 화면 터치 후 Hub 마이크로 녹음해 서버로 보낼 수 있다. 이때 Jetson 마이크는 호출어용으로만 쓰거나 없앤다.

## 7. 흐름 예시

**화면 터치로 에어컨 끄기**
1. 화면의 에어컨 버튼 터치 → `POST /api/devices/{id}/command`.
2. smartria가 thinq 어댑터로 명령을 보낸다.
3. ThinQ MQTT로 상태 변화가 오면 화면에 반영하고, 화면이 반응한다.

**Hub가 기본 화면으로 돌아감**
1. cast 지킴이가 상태 확인에서 우리 앱이 없음을 안다.
2. 다른 앱이 재생 중이 아니면 우리 앱을 띄운다.
3. 수신기가 SSE로 다시 연결해 현재 상태를 받는다.

## 8. 배포

- smartria는 작업 PC(집 Windows)에서 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`로 빌드해 Jetson에 복사한다. systemd 서비스로 돌린다. 브리지 이미지는 Jetson에서 `DOCKER_BUILDKIT=0 docker build`로 만든다(작업 PC에 Docker가 없다).
- smartria-voice(2단계)는 cgo가 필요해서 Jetson에서 빌드하거나 arm64 빌드 컨테이너를 쓴다.
- matter 사이드카는 Docker로 돌린다. mDNS와 IPv6 때문에 호스트 네트워크를 쓴다.
- 설정 `config.yaml`과 비밀 값(ThinQ 토큰 등) `secrets.env`는 Jetson에만 둔다. 저장소에 넣지 않는다.
- Go 버전은 1.26.3이다.

## 9. 보안과 개인정보

- 서버는 LAN 안에서만 열고 공유기 포트포워딩을 하지 않는다.
- 명령 API는 토큰을 요구한다. 수신기, 2단계 음성 프로세스, Matter 사이드카가 각각 토큰을 갖는다.
- 사이드카와 음성 프로세스 사이의 내부 통신은 localhost에만 연다.
- 2단계 클라우드 STT는 시작 신호 뒤의 음성만 보낸다. 상시 녹음을 클라우드로 보내지 않는다.

## 10. 폴더 구조(안)

```text
smartria/
  cmd/
    smartria/          본 서버
    smartria-voice/    2단계 음성 프로세스
  internal/
    cast/               Hub 찾기, Cast 클라이언트, 화면 지킴이
    web/                HTTP, SSE, 토큰
    ui/                 화면 파일(embed). docs/dashboard.md 6절
    device/             공통 모양, 상태 저장
      shome/
      thinq/
      smartthings/
      matter/           사이드카 API 클라이언트
    routine/            설정 읽기, 실행 엔진
    voice/              2단계: 마이크, 호출어, STT, 의도, TTS
    config/
  sidecar/matter/       Matter 브리지·컨트롤러(Node), Dockerfile
  deploy/               systemd 유닛, docker compose
  docs/
```

## 11. 단계 계획

| 단계 | 내용 | 끝났다는 기준 |
|---|---|---|
| 0 | 확인 실험(아래 12절) | 각 실험의 결과를 `docs/research/`에 적고 막히는 항목이 없음 |
| 1 | 전용 화면 상시 표시, 화면에서 sHome(조명, 난방, 환기)과 ThinQ·Matter 기기 제어 | Hub가 하루 동안 전용 화면을 유지하고, 버튼으로 기기가 움직임 |
| 2 | 루틴 엔진(시간, 상태, 버튼) + 음성 1단계 | "OK Google, 잘 자"로 루틴이 돌고 화면과 음성으로 응답함 |
| 3 | 음성 2단계: 화면 터치로 말하기, 그다음 전용 호출어 | 터치 후 한국어 명령으로 루틴 실행, 이어서 호출어로 실행 |
| 4 | SmartThings(유료 결정 시), 다른 서비스 연동 | 필요할 때 정함 |

## 12. 먼저 확인할 것(0단계)

**S1. Cast 수신기** (Cast 앱 등록 필요)
- 수신기 URL에 HTTPS가 필수인지, 6.2의 A 방식(시작 페이지에서 이동)이 우리 앱에서도 되는지
- `disableIdleTimeout`과 9분 더미 미디어로 화면이 얼마나 유지되는지, 기본 화면 복귀 시간
- 터치 전달, 미디어 오버레이 숨기기
- 터치 없이 `<audio>` 재생이 되는지
- "OK Google" 호출 뒤 우리 앱이 닫히는지, 다시 띄우는 데 걸리는 시간
- 수신기에서 `getUserMedia`로 Hub 마이크가 열리는지(`Derkitoo/nest-hub-mic-probe` 방식)
- `chrome://inspect` 원격 디버깅
- go-chromecast로 커스텀 앱 ID 실행과 커스텀 메시지가 되는지

**S1 진행 상황:** 화면 띄우기, 12분 유지, 브라우저 정보는 확인했다. 소리 자동 재생은 막혀 있고, 터치와 "OK Google" 뒤 동작은 아직이다(`04-hubcheck-results.md`).

**S0. sHome 월패드** (가장 먼저)
- 우리 집이 신형(MHPS) 세대인지, 로그인과 기기 목록, 상태 조회(읽기만)
- 범위는 조명, 난방, 환기, 에너지(2026-12-02 결정). 도구: `experiments/shomecheck`(읽기 전용)
- 조명 하나 켜고 끄기, 난방과 환기 제어, 지연 시간
- sHome 앱과 같은 계정을 동시에 써도 앱이 로그아웃되지 않는지

**S2. LG ThinQ**
- 한국 계정으로 PAT 발급, 기기 목록, 명령 하나, MQTT 상태 푸시

**S3. Matter와 음성 1단계**
- Jetson에서 Node 사이드카를 Docker로 띄우고(Nano라면 glibc 문제 확인), 가상 On/Off Plug를 Google Home에 등록
- Developer Console integration 없이 등록되는지
- 한국어 맞춤 문구 루틴으로 가상 기기를 켜고 지연을 10번 잰다
- 우리 Hub가 Gemini for Home으로 바뀌었는지, 바뀐 뒤에도 맞춤 문구 루틴이 되는지
- Google Home의 Matter 기기를 사이드카 컨트롤러와 공유할 수 있는지(Matter 기기가 있을 때)

**S4. 음성 2단계** (3단계 시작 전)
- RTZR 또는 클로바 스트리밍 STT로 한국어 명령 인식률과 지연
- Jetson CPU에서 sherpa-onnx 한국어 인식 속도

## 13. 정해야 할 것

| 항목 | 선택지 | 기본안 |
|---|---|---|
| Jetson | 정함: Xavier NX 8GB를 JetPack 5.1.8(Ubuntu 20.04)로 재설치하고 초기 설정 완료 | 남은 일은 집으로 옮긴 뒤 고정 IP와 원격 접속 방법 |
| 집 기기 목록 | 브랜드, 종류, Matter 지원 여부 | 확인 대기. 어댑터 범위가 정해진다 |
| SmartThings | 월 $4.99 유료 플랜 / 내지 않음 | 확인 대기. 내지 않으면 Matter 공유나 SmartThings 루틴으로 우회 |
| Cast 개발자 등록 | $5 1회 | 등록. 우리 앱이 있어야 소리와 터치가 안정적이다 |
| 수신기 주소 | A 시작 페이지 이동 / B Jetson HTTPS | A로 시작 |
| 밤 동작 | 화면을 어둡게 / Google 시계로 돌려주기 | 화면을 어둡게 |
| 호출어 이름 | 3~4음절, 일상 대화와 TV에 잘 안 나오는 말, 강아지 이름이 들어가지 않는 말 | 3단계 전에 정함 |
| 2단계 클라우드 사용 | 음성을 클라우드 STT로 보내도 되는지 | 3단계 전에 정함 |
| 원거리 마이크 구입 | 집에 있는 USB 마이크로 시작하고, 부족하면 ReSpeaker Lite(USB). XVF3800은 비싸서 보류(2026-12-03) | 3단계 전에 정함 |

## 14. 위험

| 위험 | 영향 | 대응 |
|---|---|---|
| Gemini for Home 한국어 전환(2026-12 예정)으로 맞춤 문구 루틴이 바뀜 | 음성 1단계가 깨질 수 있음 | S3에서 확인. 음성 2단계를 대안으로 둔다 |
| Hub가 우리 앱을 자주 닫음 | 화면이 깜빡이고 전용 화면 경험이 나빠짐 | 화면 지킴이, 9분 더미 미디어. S1에서 실측 |
| 테스트 VID 개인 사용 제한 | 가상 기기 등록이 막힐 수 있음 | S3에서 확인. 막히면 SmartThings 가상 스위치 연동을 검토 |
| SmartThings 유료화와 2026-12-15 제한 | SmartThings 기기 제어 불가 | 유료 결정, 또는 Matter·루틴 우회 |
| ThinQ의 한국 동작 미확인 | LG 기기 제어 불가 | S2에서 먼저 확인 |
| 구형 Jetson(오래된 Ubuntu, CUDA 10.2) | Node 22와 로컬 음성 모델 실행이 어려움 | Docker 사용, 클라우드 STT·TTS로 시작 |
| Cast 수신기에서 비공식 동작에 의존 | 펌웨어 업데이트로 바뀔 수 있음 | 공식 API를 우선 쓰고, 동작 확인 실험을 다시 돌릴 수 있게 남긴다 |
