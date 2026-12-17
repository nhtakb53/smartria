# smartria

우리 집 아파트 월패드를 Google Nest Hub의 음성과 전용 화면으로 쓰려고 만든 개인 스마트홈 서버다. 가장 큰 목적은 쓰기 불편한 월패드 앱 **sHome**을 대신하는 것이다.

## 먼저 알아 둘 것

- **우리 집 한 곳을 위해 만들었다.** 방 배치, 기기 수, 공유기, 하드웨어가 우리 집에 맞춰져 있다. 다른 집에서 그대로 쓸 수 있게 일반화하지 않았다. 공개해 둔 것은 기록을 남기고 나누기 위해서다.
- **비공식 API를 쓴다.** sHome 연동은 앱이 쓰는 클라우드 API를 직접 부른다. 공식 API가 아니라서 바뀌면 깨질 수 있다. 서버에 부담을 주지 않게 폴링 간격을 넉넉히 두고(기본 1분), 로그인이 한 번이라도 거절되면 다시 시도하지 않고 멈춘다.
- **제조사와 관계없는 개인 프로젝트다.** 직방(sHome), Google, 나비엔, Tuya와 아무 관계가 없다.
- 계정, 비밀번호, 토큰, 페어링 코드는 저장소에 없다. 모두 집 기기의 설정 파일에 둔다.

## 되는 것

2026년 12월 기준, 집에서 매일 쓰고 있는 기능이다.

| 기능 | 내용 |
|---|---|
| 음성 제어 | smartria가 다루는 기기를 Matter 브리지로 Google Home에 내보낸다. "OK Google, 거실 불 켜 줘"처럼 쓴다 |
| 월패드 기기 | sHome 클라우드로 조명 8개, 방 난방 4개, 주방 환기 1개를 읽고 제어한다 |
| 온수매트 | 나비엔 온수매트(블루투스 모델)를 USB 블루투스 동글로 켜고 끈다 |
| PC 켜기 | 집 PC를 Wake-on-LAN으로 켠다. 끄기는 안 된다 |
| 자동급식기 | Tuya 기반 급식기를 로컬 프로토콜(3.4)로 눌러 밥을 준다 |
| 대시보드 | Nest Hub(1024x600)에 띄워 두는 "보는 화면". 방마다 온도와 난방 상태, 환기 버튼과 끄기 타이머, 급식 버튼. 1분 손대지 않으면 사진과 시계 대기화면이 된다. 조명은 음성으로 쓰기로 해서 화면에 버튼이 없다 |

하지 않기로 한 것

- 인터넷에 서버를 열지 않는다. 집 LAN 안에서만 동작한다.
- Nest Hub를 루팅하지 않는다. Hub 기본 기능은 그대로 쓴다.
- SmartThings(집 세탁기·건조기)는 API가 유료가 되어 연동하지 않는다.

## 구조

```text
[Nest Hub 2세대]
  "OK Google, …"  ── Google Home ── Matter ──┐
  대시보드 화면(Cast 수신기)  ◀── HTTP, SSE ──┤
                                             │
[Jetson Xavier NX, 집 LAN]                    │
  smartria (Go, systemd) ◀───────────────────┘
    ├ internal/shome   sHome 클라우드 ── 월패드 ── 조명, 난방, 환기
    ├ internal/mate    블루투스 ── 온수매트
    ├ internal/tuya    LAN ── 자동급식기
    ├ internal/wol     LAN ── 집 PC
    ├ internal/web     내부 API(토큰), SSE
    └ internal/ui      대시보드 화면(바이너리에 포함)
  smartria-matter-bridge (Node, Docker)  smartria API를 Matter 기기로 노출
  smartria-neighbor (systemd)            공유기가 막는 IPv6 이웃 찾기를 대신 이어 줌
```

- 서버는 Go로 만들었다. Matter만 Node 사이드카(matter.js)에 맡긴다.
- 화면은 빌드 단계 없는 HTML, CSS, JS이고 `go:embed`로 서버 바이너리에 들어간다.

## 장비

| 장비 | 쓰임 |
|---|---|
| Jetson Xavier NX 8GB (JetPack 5.1, Ubuntu 20.04) | smartria 서버, Matter 브리지. 늘 켜 둔다 |
| Google Nest Hub 2세대 | 음성과 대시보드 화면 |
| USB 블루투스 동글(CSR8510) | 온수매트 연결 |
| Windows PC | 개발과 빌드 |

## 폴더

| 폴더 | 내용 |
|---|---|
| `cmd/smartria/` | 서버 시작점 |
| `cmd/smartria-demo/` | 가짜 기기로 대시보드를 띄우는 개발용 서버 |
| `cmd/matecheck/` | 온수매트 상태 읽기와 켜고 끄기 확인 도구 |
| `internal/` | 서버 코드. `shome`, `device`, `web`, `ui`, `mate`, `tuya`, `feeder`, `wol` |
| `sidecar/matter-bridge/` | Matter 브리지(Node, Docker). [README](sidecar/matter-bridge/README.md) |
| `deploy/` | Jetson systemd 유닛 |
| `experiments/` | Nest Hub, sHome, Tuya, 화면 확인 도구 |
| `docs/` | 설계, 설정 순서, 조사와 실측 기록 |

## 빌드와 실행

Go 1.26 이상이 필요하다.

```sh
# 테스트
go test ./...

# 화면만 보기: 가짜 기기로 대시보드를 띄운다(localhost:8731)
go run ./cmd/smartria-demo
# 브라우저로 http://127.0.0.1:8731/ui/#t=demo

# Jetson용 빌드
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o smartria ./cmd/smartria
```

서버는 `~/.config/smartria/smartria.env`(`-env`로 바꿀 수 있음)를 읽는다. 값은 저장소에 없다.

| 이름 | 내용 |
|---|---|
| `SHOME_ID`, `SHOME_PW`, `SHOME_DEVICE_ID` | sHome 계정(필수) |
| `SMARTRIA_TOKEN` | 내부 API 토큰(필수). Matter 브리지도 이 값을 쓴다 |
| `SMARTRIA_ADDR` | 듣는 주소. 기본 `127.0.0.1:8730` |
| `POLL_SECONDS` | sHome 폴링 간격(15초 이상). 기본 60초 |
| `SCREEN_TOKENS` | 대시보드 화면용 토큰 |
| `PC_*`, `FEEDER_*` | PC 켜기와 급식기(없으면 끈다) |

나머지 설정은 `-env`와 상관없이 `~/.config/smartria/`에 둔다. 온수매트 주소와 ID는 `mate.env`(없으면 매트를 끈다), 방 배치는 `home.json`, 기기 이름은 `names.json`, 화면 그림과 대기화면 사진은 `screen/`이다. Matter 브리지 실행은 [sidecar/matter-bridge/README.md](sidecar/matter-bridge/README.md)를 본다.

## 문서

| 문서 | 내용 |
|---|---|
| [docs/design.md](docs/design.md) | 설계 |
| [docs/dashboard.md](docs/dashboard.md) | 대시보드 설계 |
| [docs/home-setup.md](docs/home-setup.md) | Google Home에 브리지를 등록하고 음성을 시험하는 순서, 문제 해결 |
| [docs/research/06-shome.md](docs/research/06-shome.md) | sHome API 조사와 실측 |
| [docs/research/08-home-network.md](docs/research/08-home-network.md) | 집 네트워크(IPv6 멀티캐스트, Jetson 와이파이) |
| [docs/research/10-navien-mat.md](docs/research/10-navien-mat.md) | 나비엔 온수매트 블루투스 |
| [docs/progress.md](docs/progress.md) | 작업 기록 |

## 참고와 출처

- sHome API 구조는 [`ripe-avocado/shome_ha`](https://github.com/ripe-avocado/shome_ha)(MIT, Home Assistant 통합)를 참고해 Go로 다시 만들었다.
- Matter 브리지는 [matter.js](https://github.com/project-chip/matter.js)를 쓴다.

라이선스는 아직 정하지 않았다.
