# smartria Matter 브리지

smartria 서버가 다루는 월패드 기기(조명, 난방, 환기)를 Matter 브리지 뒤의 기기로 내보내는 Node 사이드카다. Google Home에 등록하면 Nest Hub에서 음성으로 기기를 켜고 끌 수 있다.

- matter.js `@matter/main` 0.18.1, Node 22, TypeScript
- smartria Go 서버의 로컬 HTTP API(`/api/devices`, `/api/events`, `/api/devices/{id}/command`)만 쓴다. 월패드 클라우드에는 직접 붙지 않는다.
- Jetson에서 Docker(호스트 네트워크)로 돌린다.

## 파일

| 파일 | 내용 |
|---|---|
| `src/index.ts` | 시작점. matter.js를 불러오기 전에 환경 변수를 정리한다 |
| `src/bridge.ts` | ServerNode와 Aggregator, 기기 목록 맞추기, 페어링 정보 출력 |
| `src/devices.ts` | 기기 종류별 Matter 엔드포인트와 상태 변환 |
| `src/api.ts` | smartria API 클라이언트(SSE 재연결 포함) |
| `src/config.ts`, `src/log.ts` | 설정, 로그 |
| `mock-server.mjs` | 개발용 모의 서버. 조명 8, 난방 1, 환기 1 |
| `test/e2e-controller.mjs` | 개발용 시험. matter.js 컨트롤러로 등록하고 모의 서버에 명령이 맞게 가는지 본다 |
| `Dockerfile`, `docker-compose.yml` | 배포 |

## 기기 대응

| smartria | Matter 기기 | 클러스터와 값 | 보내는 명령 |
|---|---|---|---|
| light | OnOffLight (0x0100) | OnOff | `{"on":…}` |
| heater | Thermostat (0x0301), Heating만 | ControlSequenceOfOperation HeatingOnly, SystemMode Off/Heat, LocalTemperature = current×100, OccupiedHeatingSetpoint = target×100, 설정 범위 = min~max. ThermostatUserInterfaceConfiguration(섭씨) | SystemMode → `{"on":…}`, 설정 온도 쓰기와 SetpointRaiseLower → `{"target":정수}` |
| switch | OnOffPlugInUnit (0x010A) | OnOff | `{"on":…}`. PC 켜기는 켜기만 되고 끄기는 서버가 거절한다(화면은 서버 값으로 돌아간다) |
| fan | Fan (0x002B) | FanControl(MultiSpeed, Step), FanModeSequence OffLowMedHigh, SpeedMax 3, 퍼센트 low 33 / medium 66 / high 100 / 꺼짐 0, OnOff | 끄기 → `{"on":false}`, 단 선택 → `{"speed":…}`, OnOff 켜기 → `{"on":true}` |

모든 기기에 BridgedDeviceBasicInformation이 붙는다. nodeLabel은 기기 이름(32바이트까지), reachable은 online, uniqueId는 `smartria-<기기 id>`다.

동작 규칙

- 서버 상태(SSE)는 Matter 속성에 그대로 쓴다. 이 쓰기는 서버 명령으로 되돌아가지 않는다.
- 컨트롤러(Google Home)가 값을 바꾸면 Matter 속성을 바로 바꿔 보여 주고 명령을 보낸다. 서버가 같은 값을 확인하거나 유지 시간(조명 15초, 난방·환기 30초, 서버가 pending이면 더)이 지나면 서버 값을 따른다. 명령이 실패하면 바로 서버 값으로 되돌린다.
- 연달아 오는 쓰기는 모아서 마지막 값만 보낸다(조명 0.15초, 환기 0.7초, 난방 1초).
- 브리지가 아는 값과 같아도 보낸다. 브리지 상태는 벽 스위치 때문에 최대 폴링 간격만큼 늦을 수 있어서다. 서버는 조명과 난방 명령을 바로 보내고(값 자체라 같은 값이어도 해가 없다), 환기는 기기를 읽어 이미 그 상태면 보내지 않는다. on/off는 속성 변경 이벤트가 같은 값이면 나오지 않으므로 명령(On, Off, Toggle 등) 자체를 가로챈다. 난방 모드·설정 온도, 환기 단 같은 속성 쓰기는 값이 같으면 이벤트가 없어 브리지까지 오지 않는다.
- 환기에서 Google이 보내는 FanMode On(4)은 명세대로 High로 본다. Auto, Smart는 거절한다.
- 난방 SystemMode는 Off와 Heat만 받는다. 설정 온도는 정수로 반올림해서 보낸다.
- 엔드포인트 id가 기기 id에서 나오므로 다시 시작해도 엔드포인트 번호가 같다.
- 서버 목록에 새 기기가 생기면 바로 추가한다. 목록에서 빠진 기기는 연결 끊김으로 두고 24시간 뒤에도 없으면 지운다(지우면 Google Home의 방 배정과 루틴 연결이 사라지기 때문이다). 빈 목록이 오면 아무것도 지우지 않는다. 서버가 `complete:false`라고 답하면(막 켜져서 아직 다 읽지 못함) 추가와 갱신만 하고 빠진 기기는 따지지 않는다.
- SSE가 20초 넘게 끊기면 모든 기기를 연결 끊김으로 표시하고, 다시 붙으면 서버 값으로 돌린다. 재연결 간격은 1초에서 5초까지 늘어나고, 붙는 데 성공하면 1초로 돌아간다. 예전에는 최대 30초였고 기기 이벤트가 와야 1초로 돌아가서, 조용한 때 서버를 다시 켜면 다시 붙기 전에 연결 끊김 표시가 먼저 켜졌다(2026-12-02 수정, `test/api-backoff.test.mjs`).
- 서버 없이 시작하면 지난번 기기 목록(`<저장소>/smartria-devices.json`)으로 연결 끊김 상태로 먼저 띄운다.

## 환경 변수

| 이름 | 기본값 | 내용 |
|---|---|---|
| `SMARTRIA_URL` | `http://127.0.0.1:8730` | Go 서버 주소 |
| `SMARTRIA_TOKEN` | 없음 | `Authorization: Bearer` 토큰 |
| `SMARTRIA_READONLY` | 없음 | `1`이면 명령을 보내지 않는다(목록과 SSE만). 실제 서버로 구조만 볼 때 쓴다 |
| `MATTER_STORAGE` | `/data` | Matter 저장소와 `pairing.txt` 위치 |
| `MATTER_PASSCODE` | `20202021` | 등록 비밀번호. 명세가 금지한 값(11111111, 12345678 등)은 거절한다 |
| `MATTER_DISCRIMINATOR` | `3840` | 0~4095 |
| `MATTER_PORT` | `5540` | Matter UDP 포트 |
| `MATTER_LOG_LEVEL` | `notice` | matter.js 로그 수준(debug, info, notice, warn, error) |
| `MATTER_MDNS_NETWORKINTERFACE` | 모든 인터페이스 | mDNS를 한 인터페이스로 묶을 때(예: `eth0`). 빈 값은 넣지 않는다(어떤 인터페이스도 고르지 못할 수 있다). Jetson은 2026-12-13부터 `eth0`(와이파이 동글을 더한 뒤) |

`MATTER_`로 시작하는 다른 변수도 matter.js 설정으로 읽힌다(`MATTER_FOO_BAR` → `foo.bar`).

## 모의 서버로 돌리기

작업 PC에서(Node 22 이상. 집 Windows PC는 Node 24, Git Bash):

```sh
npm install && npm run build
MOCK_PORT=18730 MOCK_FAST=1 node mock-server.mjs &
SMARTRIA_URL=http://127.0.0.1:18730 MATTER_STORAGE=./data-dev MATTER_PORT=5541 node dist/index.js
```

Jetson에서(호스트에 Node가 없으므로 이미지 안의 Node를 쓴다). 실제 서버가 8730을 쓰므로 모의 서버는 8731에 띄운다.

```sh
cd ~/smartria-dev/matter-bridge
DOCKER_BUILDKIT=0 docker build -t smartria-matter-bridge .
docker run --rm -d --name kh-mock --network host -e MOCK_PORT=8731 -e MOCK_FAST=1 smartria-matter-bridge node mock-server.mjs
mkdir -p data-mock
docker run -d --name kh-bridge-test --network host --init \
  -e SMARTRIA_URL=http://127.0.0.1:8731 -v $PWD/data-mock:/data smartria-matter-bridge
docker logs -f kh-bridge-test
```

모의 서버 옵션: `MOCK_PORT`(기본 8730), `MOCK_TOKEN`, `MOCK_FAST=1`(적용 지연 1/4), `MOCK_LIGHTS`(조명 개수). 월패드를 직접 만진 경우는 `curl -X POST localhost:8731/mock/devices/light-01 -d '{"on":true}'`로 흉내 내고, 받은 명령은 `curl localhost:8731/mock/commands`로 본다.

끝에서 끝까지 시험(모의 서버 전용, 실제 서버에 붙은 브리지에는 돌리지 않는다):

```sh
mkdir -p ctrl-data
docker run --rm --network host -e MATTER_STORAGE_PATH=/ctrl -e MATTER_LOG_LEVEL=warn \
  -e MOCK_URL=http://127.0.0.1:8731 -v $PWD/ctrl-data:/ctrl \
  -v $PWD/test/e2e-controller.mjs:/app/e2e.mjs:ro smartria-matter-bridge node e2e.mjs
```

## 실제 서버로 돌리기

Jetson의 Docker(26, Ubuntu 패키지)에는 compose 플러그인이 없다. sudo 없이 사용자 폴더에 넣을 수 있다. 지금 Jetson에는 플러그인 대신 단독 실행 파일 `~/smartria/bin/docker-compose`(v5.8.1)가 있다. 아래 `docker compose`는 그것으로 바꿔 쓴다(`~/smartria/bin/docker-compose --env-file ~/.config/smartria/smartria.env up -d --no-build`).

```sh
mkdir -p ~/.docker/cli-plugins
curl -fsSL -o ~/.docker/cli-plugins/docker-compose \
  https://github.com/docker/compose/releases/download/v5.8.1/docker-compose-linux-aarch64
chmod +x ~/.docker/cli-plugins/docker-compose
```

buildx가 없으므로 이미지는 따로 만들고 compose는 띄우기만 한다. 토큰은 `--env-file`로 읽는다. compose 파일이 쓰는 변수(`SMARTRIA_TOKEN`, `SMARTRIA_URL`)만 컨테이너에 들어가고 같은 파일의 sHome 계정은 들어가지 않는다.

```sh
cd <이 폴더>
DOCKER_BUILDKIT=0 docker build -t smartria-matter-bridge .
mkdir -p data          # 먼저 만든다. 없으면 Docker가 root 소유로 만들어 컨테이너(uid 1000)가 쓰지 못한다
docker compose --env-file ~/.config/smartria/smartria.env up -d
docker logs -f smartria-matter-bridge
cat data/pairing.txt
```

compose 없이 띄우려면:

```sh
docker run -d --name smartria-matter-bridge --network host --init --restart unless-stopped \
  -e SMARTRIA_TOKEN="$(grep '^SMARTRIA_TOKEN=' ~/.config/smartria/smartria.env | cut -d= -f2-)" \
  -e TZ=Asia/Seoul -v $PWD/data:/data smartria-matter-bridge
```

모의 서버로 등록한 저장소(`data-mock`)를 실제 운영에 쓰지 않는다. 운영은 새 `data` 폴더로 시작해서 Google Home에 등록한다.

## Google Home에 등록하기

1. Jetson과 휴대폰, Nest Hub가 같은 집 LAN에 있어야 한다. Matter는 mDNS와 IPv6 링크 로컬 주소를 쓰므로 공유기가 둘을 막지 않아야 한다.
2. 브리지 로그나 `data/pairing.txt`에서 수동 페어링 코드(예: `3497-011-2332`)와 QR 내용(`MT:...`)을 확인한다. QR 그림은 `pairing.txt`의 URL을 열면 나온다. matter.js도 처음 시작할 때 로그에 QR을 그린다.
3. Google Home 앱 → 추가(+) → 기기 설정 → 새 기기 → 집 선택 → Matter 기기. QR을 찍거나 "QR 코드 없이 설정"에서 11자리 코드를 넣는다.
4. "인증되지 않은 기기" 경고가 나오면 계속한다. 브리지 하나와 그 아래 기기들(조명, 난방, 환기)이 생긴다. 방을 배정한다.
5. 이미 등록된 브리지를 다른 앱과 함께 쓰려면 Google Home의 기기 설정에서 "연결된 Matter 앱 및 서비스"로 새 코드를 받는다. 처음 코드는 등록 창이 닫힌 뒤에는 쓸 수 없다.

다시 처음부터 등록하려면 컨테이너를 멈추고 `data/smartria-bridge` 폴더를 지운 뒤 다시 띄운다(Google Home에서도 브리지를 지운다). 기기를 일부러 뺐는데 24시간을 기다리기 싫으면 컨테이너를 멈추고 `data/smartria-devices.json`을 지운 뒤 다시 띄운다.

### 테스트 VID(0xFFF1)에 대해

- 이 브리지는 인증받지 않은 테스트용 VID 0xFFF1, PID 0x8000을 쓴다. 개발자 본인 집에서만 쓴다.
- matter.js 문서(ECOSYSTEMS.md)는 Google Home에 등록할 때 인증되지 않은 기기 경고가 나오며, Google Home Developer Console에 같은 VID/PID로 Matter 통합을 만드는 일은 선택이라고 한다(경고를 없애는 용도).
- 집에서 등록이 마지막 단계에서 실패하면 Google Home Developer Console(같은 Google 계정)에서 프로젝트를 만들고 Matter 통합을 VID 0xFFF1, PID 0x8000으로 추가한 뒤 다시 시도한다. 필요한지는 아직 모른다. 집에서 확인한다.
- Google Home 앱 2.62 이상과 허브(Nest Hub)가 필요하다고 matter.js 문서에 적혀 있다.

## 확인한 것과 모르는 것

확인한 것(2026-12-02)

- Jetson(arm64)에서 이미지 빌드, 모의 서버와 함께 실행, 페어링 코드 출력과 `pairing.txt` 쓰기.
- Mac에서 `dns-sd -B _matterc._udp`로 Jetson의 광고를 봤다(DN=smartria bridge, D=3840, VP=65521+32768).
- matter.js 컨트롤러(`test/e2e-controller.mjs`)로 등록한 뒤 조명 켜기, 난방 켜기와 설정 온도(쓰기, SetpointRaiseLower 연타, 22.5도 반올림), 환기 단 바꾸기(FanMode, Google식 On+퍼센트, Step, OnOff)를 했고 모의 서버가 받은 명령이 기대와 같았다. SSE 변화(조명, 현재 온도, online)가 컨트롤러에 보였고 되돌아가는 명령은 없었다.
- 컨테이너 재시작 뒤 등록 유지와 엔드포인트 번호 유지, 서버 끊김 시 연결 끊김 표시, 기기 목록 변화 처리.
- 실제 Go 서버에 읽기 전용(`SMARTRIA_READONLY=1`)으로 붙여 13개 기기(조명 8, 난방 4, 환기 1)의 엔드포인트가 만들어지는 것을 봤다. 명령은 보내지 않았다.

모르는 것(집에서 확인)

- Google Home에 실제로 등록되는지, Developer Console 통합이 필요한지.
- Google Home이 난방 전용 온도 조절기를 어떻게 보여 주는지(모드 Off/Heat, 5~40도 범위를 그대로 쓰는지).
- 환기를 퍼센트 슬라이더로 보여 주는지 3단(SpeedMax 3)으로 보여 주는지, OnOff와 FanMode 중 무엇을 쓰는지. 어느 쪽이 와도 처리하게 만들어 두었다.
- 한국어 음성 명령으로 난방 온도와 환기 단을 바꿀 수 있는지.
