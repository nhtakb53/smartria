# 집에서 설정하기: Nest Hub 음성 제어

Jetson을 집으로 옮긴 뒤 한 번 하면 된다. "OK Google, 거실 불 켜 줘"가 되게 하는 순서다.

## 지금 상태 (2026-12-02)

- Jetson은 집 LAN에 와이파이로 붙어 있다(172.30.1.48, 2026-12-13부터. 전에는 ipTIME 아래 유선 172.30.1.33). 세 가지가 부팅할 때 자동으로 켜진다.
  - `smartria` 서버(systemd): sHome과 연결해 조명 8, 난방 4, 환기 1을 관리한다.
  - `smartria-matter-bridge` 컨테이너(Docker, `restart: unless-stopped`): 이 기기들을 Matter로 노출한다.
  - `smartria-neighbor`(systemd): KT 공유기가 IPv6 멀티캐스트를 막아서 Nest Hub와의 IPv6를 대신 이어 준다. 아래 "smartria-neighbor".
- 2026-12-02 19:01 Google Home에 등록했다. 앱과 음성으로 조명 제어를 확인했다.
- 재부팅하면 약 2분 안에 Nest Hub가 다시 붙는다(실측 22:27 재부팅 → 22:29 구독).

## 페어링 정보

집 PC의 `~/.config/smartria/matter-pairing.txt`, Jetson의 `~/smartria/matter-bridge/data/pairing.txt`에 있다.
- 수동 페어링 코드(11자리)와 QR 그림 주소가 들어 있다.
- 코드는 무작위로 바꿨다. 기본값 `20202021`은 널리 알려진 테스트 값이라 쓰지 않는다.

## 순서

1. **(선택, 미리) Google Home Developer Console**
   - `console.home.google.com`에서 Google Home 앱과 같은 계정으로 프로젝트를 만든다.
   - Matter 통합을 추가한다. VID `0xFFF1`, PID `0x8000`, 기기 종류 Bridge.
   - 4번에서 "인증되지 않은 기기"로 막히면 이 단계가 필요하다.
2. **Jetson 옮기기**
   - 뒷면 **ETH1** 포트에 랜, PWR에 전원을 꽂는다. 1~2분 뒤 두 서비스가 자동으로 켜진다.
   - 공유기 관리 화면에서 Jetson에 고정 IP를 준다. 2026-12-02 KT 공유기의 수동 IP 할당으로 172.30.1.33을 예약했다. 2026-12-13 17:29 와이파이로 옮긴 뒤의 주소(172.30.1.48)도 와이파이 MAC으로 예약했다(유선 예약은 남겨 둠).
3. **Hub와 폰을 같은 와이파이에 둔다.** 게스트 네트워크가 아니어야 한다.
4. **Google Home 앱으로 브리지 등록**
   - 기기 추가 → Matter 기기 → QR 스캔. 또는 "QR 코드 없이 설정"을 고르고 수동 코드를 입력한다.
   - QR은 `matter-pairing.txt`의 QR 그림 주소를 브라우저로 열면 나온다.
   - 기기 13개(조명1~8, 거실·침실1·침실2·침실3 난방, 주방 환기)가 한꺼번에 들어온다.
5. **이름과 방 정리**
   - Google Home 앱에서 조명1~8을 하나씩 켜 보며 어느 방인지 확인하고 이름과 방을 바꾼다. 예: "거실 불", "안방 불".
   - 나중에 smartria에도 같은 이름을 넣는다(Jetson `~/.config/smartria/names.json`, 예: `{"light-01":"거실 불"}`).
6. **음성 시험(Nest Hub)**
   - "OK Google, 거실 불 켜 줘" / "꺼 줘"
   - "OK Google, 거실 난방 켜 줘", "거실 난방 22도로 맞춰 줘"
   - "OK Google, 환기 켜 줘", "환기 세게 해 줘"
   - 반응 시간: 조명 약 2~8초, 난방·환기 약 10초(월패드 쪽이 느리다).
7. **예약과 묶음 명령(Google Home 루틴)**
   - 예: 매일 07:00 거실 난방 켜기, 23:00 모든 조명 끄기
   - 예: "OK Google, 잘 자" → 조명 끄기, 침실 난방 22도

## 문제가 생기면

| 증상 | 확인 |
|---|---|
| Google Home이 기기를 못 찾음 | 폰과 Jetson이 같은 네트워크인지, Jetson에서 `docker logs smartria-matter-bridge` |
| "인증되지 않은 기기"로 등록 거부 | 1번 Developer Console 등록 |
| 등록은 됐는데 기기가 모두 오프라인 | IPv6가 Nest Hub까지 안 가는 경우가 많다. Jetson에서 `ip -6 neigh show dev eth0`에 Nest Hub가 `FAILED`면 공유기가 IPv6 멀티캐스트를 막는 것이다. `systemctl status smartria-neighbor`, `journalctl -u smartria-neighbor -n 20`으로 Nest Hub를 찾았는지 본다. 자세한 원인은 `docs/research/08-home-network.md` |
| 등록은 됐는데 제어가 안 됨 | Jetson에서 `systemctl status smartria`, `journalctl -u smartria -n 50` |
| "sHome이 로그인을 거절했다" 로그, 기기가 모두 연결 끊김 | sHome이 로그인을 한 번이라도 거절하면 서버는 잠금이 늘지 않게 sHome 연결을 스스로 멈춘다(다시 시도하지 않음). sHome 앱에서 계정과 비밀번호를 확인하고 `~/.config/smartria/smartria.env`를 고친 뒤 `sudo systemctl restart smartria`. 네트워크 오류는 알아서 다시 시도한다 |
| 처음부터 다시 등록 | Google Home에서 브리지 삭제 → Jetson에서 `cd ~/smartria/matter-bridge && ~/smartria/bin/docker-compose down && rm -rf data/smartria-bridge && ~/smartria/bin/docker-compose --env-file ~/.config/smartria/smartria.env up -d --no-build` |

## 집 PC 켜기(Wake-on-LAN)

Google Home에 "컴퓨터"(콘센트) 기기가 생긴다. 밖에서도 앱으로 켜거나 "OK Google, 컴퓨터 켜 줘"라고 한다. 끄기는 안 된다. 동작은 `docs/design.md` 6.6의 "PC 켜기".

2026-12-02 확인: 꺼진 PC를 Google Home으로 켰다. 매직 패킷부터 원격 데스크톱 포트가 응답하기까지 34초.

- Jetson `~/.config/smartria/smartria.env`에 `PC_WOL_MAC=…`(PC 유선 랜카드 MAC), `PC_PROBE=<PC IP>:<포트>`(PC가 켜져 있으면 접속되는 포트, 이 집은 원격 데스크톱 포트)을 넣고 `sudo systemctl restart smartria`.
- PC 쪽 준비(2026-12-02 이 PC에 적용함): Windows 빠른 시작 끄기, 랜카드의 "매직 패킷 웨이크 온"과 "웨이크 온 랜 종료"는 켜고 "절전형 이더넷"과 "Power Saving Mode"는 끈다. 바꾸기 전 값은 집 PC의 `~/.config/smartria/wol-settings-before-20261202.json`.
- BIOS(Gigabyte B660M): `Settings → Platform Power`에서 ErP는 Disabled, Wake on LAN은 Enabled. 이것은 OS에서 확인할 수 없어 직접 본다.
- 안 켜지면 먼저 집 와이파이에서 시험한다. PC를 끄고 Google Home에서 켜 본다. 집 안에서도 안 되면 PC·BIOS 설정 문제다.

## 자동급식기 음성 급식

스마트라이프 자동급식기(Tuya)를 Google Home 스위치 "<이름> 5번"으로 보여 준다. 켜면 5회분이 나오고 끝나면 스스로 꺼진다. 동작은 `docs/design.md` 6.6의 "자동급식기".

1. 로컬 키 받기(한 번): iot.tuya.com 클라우드 프로젝트를 만들고 데이터센터를 켠 뒤 IoT Core(무료 체험)를 구독한다. Devices → Link App Account에서 **급식기를 등록한 계정**의 스마트라이프 앱으로 QR을 찍는다(공유받은 계정으로는 안 보인다). 이 집은 Western America였다. `~/.config/smartria/tuya.env`에 Access ID/Secret을 넣고 `experiments/tuyacheck`를 돌리면 키가 `~/.config/smartria/tuya-devices.json`에 저장된다. 키를 받은 뒤에는 앱 계정 연결을 끊어도 된다.
2. Jetson `smartria.env`에 `FEEDER_KEY`, `FEEDER_ID`, `FEEDER_ADDR`, `FEEDER_NAME`, `FEEDER_BUTTONS`를 넣고 `sudo systemctl restart smartria`.
3. Google Home에 "<이름> 5번"(콘센트)이 생긴다. 바로 "OK Google, <이름> 5번 켜 줘"가 된다. 다른 말로 부르려면 루틴의 맞춤 문구(예: "… 밥 줘")에 "그 기기 켜기"를 연결한다.
   - 2026-12-03 확인: 기기 직접 명령과 루틴 둘 다 실제 급식까지 됐다. 명령부터 급식 끝까지 약 7초.
   - 루틴이 "모르겠다"고 하면 말하는 동안 Hub 화면 아래에 찍히는 글자를 본다. 이 집 Hub는 문구 끝의 짧은 "줘"를 잘라 듣고 "… 밥"까지만 받아 적었다. 시작 조건에 들리는 그대로의 문구도 넣는다.
   - 루틴이 돌았는지는 Jetson에서 `journalctl -u smartria | grep 급식`으로 본다. "명령 받음"이 없으면 Google 쪽에서 멈춘 것이다.

## smartria-neighbor

이 집의 KT 공유기는 IPv6 유니캐스트는 넘기지만 멀티캐스트는 넘기지 않는다. 그래서 Jetson과 Nest Hub가 서로의 MAC을 찾지 못하고, Google Home에서 기기가 오프라인으로 보인다. `smartria-neighbor`는 IPv4 mDNS로 Nest Hub(같은 Matter 패브릭의 다른 노드)를 찾아 이웃 표에 넣고 15초마다 ping해 유지한다. Jetson에 `avahi-daemon`과 `avahi-utils`가 있어야 한다.

설치(Jetson의 저장소 폴더에서):

```sh
sudo install -m 755 deploy/smartria-neighbor.sh /usr/local/sbin/smartria-neighbor
sudo install -m 644 deploy/smartria-neighbor.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now smartria-neighbor
journalctl -u smartria-neighbor -f   # "컨트롤러: fe80::… xx:xx:…" 가 나오면 됐다
```

해제: `sudo systemctl disable --now smartria-neighbor && sudo rm /etc/systemd/system/smartria-neighbor.service /usr/local/sbin/smartria-neighbor`. 공유기를 IPv6 멀티캐스트를 넘기는 것으로 바꾸면 필요 없다.

플랜 B: 등록이나 호환 문제가 풀리지 않으면 Home Assistant + `ripe-avocado/shome_ha` + `RiDDiX/home-assistant-matter-hub` 조합으로 바꾼다.
