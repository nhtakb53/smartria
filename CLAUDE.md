# smartria

smartria(스마트리아)는 아파트 월패드 기기를 Google Nest Hub 음성과 전용 화면으로 쓰게 하는 스마트홈 프로젝트다. 가장 큰 목적은 쓰기 불편한 아파트 월패드 앱(sHome)을 대신하는 것이다.

## 지금 상태 (2026-12-02)

- **음성 1단계 동작 중.** 2026-12-02 Google Home에 브리지를 등록했고, 앱과 음성으로 조명 제어를 확인했다. Jetson(집 LAN 172.30.1.48, 2026-12-13부터 와이파이)에서 smartria Go 서버(systemd `smartria`), Matter 브리지(Docker `smartria-matter-bridge`, `~/smartria/matter-bridge`), `smartria-neighbor`(systemd)가 부팅 때 자동으로 켜진다. 남은 일(기기 이름과 방 정리, 음성 시험)은 `docs/home-setup.md`.
- **대시보드 화면(2026-12-06).** Jetson 서버가 `http://172.30.1.48:8730/ui/`로 화면을 내주고(집 LAN, API는 토큰), Nest Hub에는 `hubcheck cast -keep`(Jetson nohup, 재부팅하면 꺼짐)으로 띄워 둔다. 2026-12-09부터 화면은 사용자의 Codex 시안을 바탕으로 한 "보는 화면"이다: 방마다 온도와 난방 표시, 주방 환기 버튼과 타이머(타이머는 `~/.config/smartria/timers.json`에 저장), 가족 그림과 밥 주기 버튼. 조명 버튼은 없다(12-09 사용자 결정, 불은 음성으로). 밝기는 Hub 자동 밝기에 맡긴다. 1분 손대지 않으면 사진과 시계의 대기화면이 된다. 방 배치와 연결 전 기기는 Jetson `~/.config/smartria/home.json`, 화면 그림은 `~/.config/smartria/screen/`(토큰으로 `/api/art`), 대기화면 사진은 그 아래 `photos/`(`/api/photos`), 화면 토큰은 env의 `SCREEN_TOKENS`. 조명 방: 거실 1~4, 침실 5·6, 옷방 7, 컴터방 8(`docs/dashboard.md` 4절). 설계와 남은 일은 `docs/dashboard.md`.
- **온수매트(2026-12-09).** 나비엔 온수매트(블루투스 모델)를 Jetson의 USB 블루투스 동글(CSR8510, 연장선)로 켜고 끈다. Google Home에 "매트" 스위치로 보여 음성으로 쓴다. 매트 주소와 ID는 Jetson `~/.config/smartria/mate.env`. 조사와 주의점은 `docs/research/10-navien-mat.md`.
- 집 KT 공유기가 IPv6 멀티캐스트를 막아서 `smartria-neighbor`로 Nest Hub와의 IPv6를 이어 준다(`docs/research/08-home-network.md`).
- 설계: `docs/design.md`(음성 1단계는 6.6절). 조사와 실측: `docs/research/01~07`.
- sHome 읽기·제어 실측 완료(`docs/research/06-shome.md`). 조명 번호와 방 짝 맞추기, 에너지 종류 확인은 나중에.

## 정해진 것

- 서버는 Go. Python은 쓰지 않는다. Matter만 Node 사이드카(Docker).
- Hub 화면은 Cast Web Receiver(가벼운 HTML/CSS/JS). 화면은 1024x600 기준.
- 기기 연동 우선순위: sHome 월패드(클라우드 API, 조명·난방·환기·에너지만) → LG ThinQ → Google Home의 Matter 기기 → SmartThings(2026-12-09 사용자 결정: 유료 플랜(월 $4.99)까지 내며 하지 않는다. 집 세탁기·건조기는 삼성 SmartThings에 있다).
- 음성: 1단계는 sHome 기기를 Matter 브리지로 Google Home에 노출("OK Google, 거실 불 켜 줘"), 2단계는 Jetson 마이크와 전용 호출어.
- 호출어에 집 강아지 이름을 쓰지 않는다. 집에서 강아지를 자주 부른다.
- 응답 목소리는 AI 생성 목소리. 실제 사람 목소리는 복제하지 않는다.

## 장비

| 장비 | 접속 | 메모 |
|---|---|---|
| Nest Hub 2세대 "네스트허브" | 집 LAN(DHCP, 2026-12-02부터 172.30.1.89, 전에는 .23). mDNS 이름은 `private/devices.md` | Cast 8009. KT 2.4GHz에 붙어 있다. 펌웨어 32.20260727.103.13702902(stable, 2026-12-02 최신) |
| Jetson Xavier NX 8GB | 집 LAN 와이파이(172.30.1.48, 2026-12-13 매트 가까이로 옮김, KT DHCP 예약). 전에는 유선 172.30.1.33(KT 예약). 집 PC에서 `ssh nhtakb53@172.30.1.48` | JetPack 5.1.8, Ubuntu 20.04, 계정 `nhtakb53`. 비밀번호는 집 PC의 `~/.config/smartria/jetson.txt`. SSH 키는 없고 sudo는 비밀번호가 필요하다. USB 허브에 블루투스(CSR8510)와 와이파이(RTL8188FU, DKMS 드라이버) 동글. `docs/research/08-home-network.md` |
| 집 Windows 11 PC | 원격 데스크톱 | 작업 PC(2026-12-02부터). Go(winget), Node 24. Docker 없음 |


## 폴더

| 폴더 | 내용 |
|---|---|
| `cmd/smartria/`, `internal/` | smartria Go 서버. `internal/shome`(sHome 클라이언트와 어댑터), `internal/device`(기기 상태와 구독), `internal/web`(내부 API), `internal/wol`(집 PC 켜기, Wake-on-LAN), `internal/tuya`(Tuya 로컬 프로토콜 3.4), `internal/feeder`(자동급식기), `internal/mate`(나비엔 온수매트 블루투스 전원), `internal/ui`(대시보드 화면, embed) |
| `deploy/smartria.service` | Jetson systemd 유닛. 바이너리 `~/smartria/bin/smartria`, 설정 `~/.config/smartria/smartria.env`(Jetson) |
| `deploy/smartria-neighbor.*` | Nest Hub와 IPv6 이웃을 이어 주는 서비스(root, `/usr/local/sbin/smartria-neighbor`) |
| `sidecar/matter-bridge/` | Matter 브리지(Node, matter.js, Docker) |
| `docs/home-setup.md` | 집에서 Google Home에 브리지를 등록하고 음성을 시험하는 순서 |
| `private/` | 공개하지 않는 메모와 기기 식별자(`devices.md`). git에서 제외한다 |
| `docs/design.md` | 설계 초안 |
| `docs/dashboard.md` | 대시보드(Hub·태블릿·폰 화면) 설계. 근거 조사는 `docs/research/09-dashboard.md` |
| `docs/research/` | 조사와 실측 결과 |
| `cmd/matecheck/` | Jetson에서 온수매트 상태를 읽고 `-power on|off`로 켜고 끄는 확인 도구. 매트 주소와 ID는 Jetson `~/.config/smartria/mate.env` |
| `cmd/smartria-demo/` | 가짜 기기로 대시보드를 띄우는 서버(집 PC localhost:8731). `go run ./cmd/smartria-demo` 뒤 `http://127.0.0.1:8731/ui/#t=demo` |
| `experiments/uicheck/` | 대시보드 화면을 헤드리스 Edge로 눌러 보는 확인 스크립트(Node, 패키지 없음) |
| `experiments/hubcheck/` | Nest Hub 확인 도구(Go 별도 모듈). 사용법은 그 폴더 README |
| `experiments/shomecheck/` | sHome 월패드 API 읽기 전용 확인 도구(Go 별도 모듈). 계정은 집 PC의 `~/.config/smartria/shome.env` |
| `experiments/tuyacheck/` | Tuya 클라우드에서 스마트라이프 기기(급식기 등)의 로컬 키와 기능 목록을 받는 읽기 전용 도구(Go 별도 모듈). 설정 `~/.config/smartria/tuya.env`, 결과 `~/.config/smartria/tuya-devices.json` |

## 작업 장소와 저장소

2026-12-02부터 집 Windows PC에서만 작업한다. Mac 세션은 쓰지 않는다. 저장소는 `git@github.com:nhtakb53/smartria.git`(공개).

- 시작할 때 `git pull`, 작업을 마칠 때마다 작게 커밋하고 `main`에 `git push`한다. 푸시가 거부되면 `git pull --rebase` 뒤 다시 푸시한다.
- 무엇을 했는지는 `docs/progress.md` 맨 아래에 한 줄씩 남긴다. 형식은 `- 날짜 시각 [Windows] 한 일. 결과`.
- 공개 저장소다. 계정, 비밀번호, 토큰, 페어링 코드, 회사 정보, 와이파이 이름, 기기 MAC 주소와 MAC 같은 기기 식별자는 넣지 않는다. 다른 회사 앱의 내부(코드, 클래스 이름), 강아지 이름, 가족 구성·생김새, 에너지 사용량, 카메라 주소·펌웨어, 단지를 짐작할 수 있는 정보도 넣지 않는다. 그런 것은 집 PC의 `~/.config/smartria/`와 `private/`(git 제외)에 둔다. Mac에서 만든 `private/`와 sHome 원본 응답은 Mac에만 있다.

## 일하는 원칙

- 분석과 설계를 먼저 하고, 확인 실험으로 검증한 뒤 구현한다.
- 장비를 지우거나 덮어쓰는 일은 백업과 검증을 먼저 하고, 실행 직전에 사용자에게 확인받는다.
- 비공식 API(sHome 등)는 서버에 부담을 주지 않게 쓴다. 폴링 간격을 넉넉히 두고, 로그인 실패 시 자동 재시도를 멈춘다.
- 계정, 비밀번호, 토큰은 저장소와 채팅에 넣지 않는다. 집 PC는 `~/.config/smartria/`, Jetson은 `~/.config/smartria/smartria.env`에 둔다.
- 문서는 한국어로 담백하게 쓴다. 확인한 사실과 추정을 나누고, 못 찾은 것은 못 찾았다고 쓴다.
