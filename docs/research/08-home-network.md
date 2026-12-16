# 집 네트워크와 Matter(IPv6) 조사

조사일: 2026-12-02. Google Home에 브리지를 등록한 뒤 기기가 모두 오프라인으로 보여서 원인을 찾았다.

## 구성

| 장비 | 역할 | 메모 |
|---|---|---|
| KT GiGA WiFi home | 인터넷, DHCP(172.30.1.0/24), 게이트웨이 172.30.1.254, 와이파이 2.4GHz·5GHz | 메시 기능 꺼짐. LAN에 IPv6를 주지 않는다 |
| ipTIME A1004 | KT LAN 1번 포트에 연결된 허브/AP 모드(172.30.1.127), 와이파이 2.4GHz·5GHz | EasyMesh 꺼짐. 단종 모델 |

- 두 공유기가 **같은 이름의 SSID**를 각자 내보낸다. 메시가 아니라 독립 AP 두 대다. 기기는 처음 붙은 AP에 계속 붙어 있고, 폰은 두 AP를 오간다(같은 폰이 시간에 따라 양쪽 목록에 보였다).
- 2.4GHz 채널이 겹쳤다. KT는 자동(그때 4번, 20MHz), ipTIME은 1번 40MHz. 2026-12-02 23:35 ipTIME 2.4GHz를 11번 고정, 20MHz로 바꿨다. 폭을 바꾸면 ipTIME이 자동 채널을 스스로 켜서, 고정으로 한 번 더 적용했다.
- 고정 주소: Jetson은 KT 공유기의 수동 IP 할당(DHCP 예약)으로 172.30.1.33(2026-12-02). 집 PC는 Windows에서 172.30.1.110을 직접 고정해 두었다. KT의 DHCP 범위(1~100, 128~148) 밖이라 겹치지 않는다. KT의 예약은 DHCP 범위 안의 주소만 받는다. 2026-12-13 Jetson을 와이파이로 옮긴 뒤로는 172.30.1.48이고, 같은 날 17:29 와이파이 MAC으로 KT에 예약했다(유선 .33 예약도 남김).
- Matter 관련 기기 위치(2026-12-02 22시 기준)
  - Jetson(브리지): ipTIME LAN(유선)
  - SmartThings Station(Thread 보더 라우터): ipTIME 쪽
  - Nest Hub 2세대(Google Home 허브, Thread 보더 라우터): KT 2.4GHz

## 확인한 사실

| 시험 | 결과 |
|---|---|
| IPv4 | 어디서나 통한다. IPv4 mDNS(224.0.0.251)도 KT를 건너 오간다 |
| ipTIME 아래 기기끼리 IPv6(Jetson, PC, SmartThings Station, 폰) | 통한다. SmartThings Station이 알리는 ULA(`fdf1:…/64`)를 다들 받는다 |
| Jetson(ipTIME 아래) → Nest Hub IPv6 이웃 탐색 | 실패(`FAILED`). PC에서도 실패 |
| Jetson을 KT LAN 포트에 직접 꽂음 → 누구와도 IPv6 | 실패. 라우터 광고(RA)도 하나도 못 받고, ipTIME 아래 PC와도 IPv6가 안 통한다 |
| Nest Hub의 IPv6 주소 | 다른 기기와 다른 ULA(`fd33:…/64`)와 링크 로컬을 쓴다 |
| Nest Hub의 MAC을 이웃 표에 직접 넣고 IPv6 ping | 통한다. KT LAN 포트에서도, ipTIME 아래에서도 |
| 위 상태에서 Matter | Nest Hub가 브리지와 세션을 잇고 구독을 맺었다. 앱과 음성으로 조명 제어 확인 |
| KT 2.4GHz "MULTI-UNI 변환"(멀티캐스트→유니캐스트) | 5GHz는 켜짐, 2.4GHz는 꺼짐이었다. 2.4GHz를 켰지만(20:54) 이웃 탐색은 그대로 실패. 5GHz와 같게 켜 둔다 |
| KT 관리 화면의 IPv6 설정 | 없다. 상태, IP 할당, 인터넷·LAN 연결, 포트, 보안, 패킷 필터, 무선 화면을 봤다 |

**결론(사실):** KT 공유기는 IPv6 **유니캐스트는 넘기고 멀티캐스트는 넘기지 않는다**. 포트 사이, 유선과 와이파이 사이 모두 그렇다. 이웃 탐색(NDP)은 멀티캐스트라서, 상대 MAC을 미리 알지 않으면 KT를 건너는 IPv6 통신이 시작되지 않는다. Google Home은 Matter를 IPv6로만 제어하므로 기기가 오프라인으로 보였다.

## 추정

- `fd33:…`은 Nest Hub가 스스로 알리는 Thread 보더 라우터 접두사로 보인다. SmartThings Station의 RA가 KT를 못 건너서 Nest Hub 쪽에서는 따로 접두사를 만든 것 같다.
- KT 공유기가 포트마다 소프트웨어 브리지와 필터를 쓰면서 IPv6 멀티캐스트를 버리는 것으로 보인다. 펌웨어로 바뀔지는 모른다.
- ipTIME 공식 FAQ는 "ipTIME 공유기는 IPv6를 지원하지 않는다"고 한다. 그래도 허브 모드의 A1004 안에서는 IPv6가 오갔다. FAQ는 IPv6 인터넷 연결(라우팅)을 말하는 것으로 보인다.

## 우회: smartria-neighbor

`deploy/smartria-neighbor.sh`(systemd `smartria-neighbor`, root)
1. IPv4 mDNS로 브리지와 같은 Matter 패브릭의 다른 노드(Nest Hub)를 찾는다. `avahi-browse`, `avahi-resolve -6`을 쓴다.
2. 그 노드의 MAC(IPv4 ARP)과 링크 로컬 주소를 이웃 표에 넣는다.
3. 15초마다 ping해 양쪽 이웃 표를 유지한다. 상대는 우리 쪽의 유니캐스트 이웃 확인을 받으며 우리 MAC을 배운다.

재부팅 실측(2026-12-02 22:27, 고치기 전 버전): 서버 22:27:22, 브리지 22:27:40, Nest Hub 찾음 22:28:24, Nest Hub 구독 22:29:26. 처음 검색이 브리지보다 먼저 돌아 실패했고 1분 뒤에 다시 찾았다. 그 뒤 못 찾으면 15초마다 다시 찾게 바꿨다.

## 못 찾은 것, 남은 것

- KT 공유기에서 IPv6 멀티캐스트를 켜는 방법은 못 찾았다.
- Nest Hub가 ipTIME 와이파이로 옮겨 붙으면 Jetson과 같은 쪽이 되어 우회 없이 통한다. 다만 SSID가 같아서 어느 AP에 붙을지 고를 수 없다.
- 공유기를 바꾼다면: KT 와이파이를 끄고, 메시를 AP 모드로 KT에 붙여 와이파이를 모두 맡기고, Jetson과 SmartThings Station을 메시 본체에 유선으로 꽂는 구성을 생각하고 있다. AP 모드에서 IPv6 멀티캐스트를 넘긴다고 공식 문서로 밝힌 국내 판매 메시는 찾지 못했다. 후보(ASUS AiMesh, TP-Link Deco 등)는 사기 전에 이 문서의 시험을 해 봐야 한다.

## Jetson 와이파이 (2026-12-13)

매트 가까이로 Jetson을 옮기려고 USB 허브(VIA Labs)에 블루투스 동글(CSR8510)과 와이파이 동글을 함께 꽂았다. Jetson USB 포트가 하나뿐이다.

- 와이파이 동글은 Realtek RTL8188FU(0bda:f179, 2.4GHz 전용)다. JetPack 5(커널 5.10)에는 드라이버가 없다(리눅스 본선은 6.2부터 rtl8xxxu로 지원).
- `kelebek333/rtl8188fu`(커밋 cefa918)를 Jetson `~/smartria/src/rtl8188fu`에 받아 DKMS로 설치했다(`dkms status`: rtl8188fu 1.0 installed). 펌웨어는 `/lib/firmware/rtlwifi/rtl8188fufw.bin`. 장치 ID로 부팅 때 자동으로 올라온다(modules.alias 확인, 재부팅 시험은 아직).
- 연결은 NetworkManager `home-wifi`(`/etc/NetworkManager/system-connections/`, root 0600, 자동 연결). 와이파이 이름과 비밀번호는 저장소에 두지 않는다. 같은 대역에서 DHCP로 172.30.1.48을 받았다. 유선이 꽂혀 있는 동안은 유선이 기본 경로다(metric 100 대 600).
- 절전을 켜 두면 집 PC에서 와이파이 주소로 핑이 평균 86ms였다. `/etc/modprobe.d/rtl8188fu.conf`에 `rtw_power_mgnt=0 rtw_enusbss=0`, 연결에 `wifi.powersave 2`를 넣자 1.7ms가 됐다.
- 와이파이를 켠 채로 매트 읽기 4번이 모두 됐다(5.0~9.3초). 두 동글이 같은 2.4GHz를 쓰지만 아직 문제는 보이지 않았다.
- 와이파이를 켜자 Matter 브리지가 wlan0 쪽 IPv6 주소도 mDNS로 알렸다. Hub가 그 주소를 고르면 `smartria-neighbor`(eth0만 맡음)의 도움을 못 받아 연결이 안 될 수 있어서(추정), Jetson `~/smartria/matter-bridge/docker-compose.yml`에서 `MATTER_MDNS_NETWORKINTERFACE: "eth0"`의 주석을 풀었다(16:29, 백업 `~/smartria/backup/20261213-before-mdns-eth0`). 다시 띄운 1초 뒤 Hub 구독이 그대로 이어졌고 6분 동안 끊기지 않았다. 저장소 기본값은 모든 인터페이스 그대로다.
- 16:42 옮기려고 끄기 전에 와이파이용으로 바꿨다: 브리지 `MATTER_MDNS_NETWORKINTERFACE`를 `wlan0`으로(eth0 판 백업 `~/smartria/backup/20261213-before-mdns-eth0/docker-compose.eth0.yml`), `smartria-neighbor`는 덧붙임 설정 `/etc/systemd/system/smartria-neighbor.service.d/iface.conf`(`IFACE=wlan0`, 유선으로 돌아가면 지운다). 그다음 `systemctl poweroff`. Hub 화면은 옮긴 뒤 와이파이 주소로 다시 띄운다.
- 17:03 옮긴 자리에서 켰다(유선 없음). 와이파이가 스스로 붙어 172.30.1.48을 다시 받았다(신호 84, 채널 4, 절전 꺼짐 유지). Matter 브리지는 켜진 13초 뒤 Hub 구독을 받았고, `smartria-neighbor`는 wlan0에서 Hub를 찾았다. 기기 16개 모두 연결. 매트 신호는 -65dBm(전 자리 -87~-90)이고 읽기 3.0~7.1초. 17:07 사용자가 Google로 매트를 켜고(10초) 껐다(6초). Hub 화면은 `http://172.30.1.48:8730/ui/`로 다시 띄웠다. 집 PC의 SSH 호스트 키 목록에 새 주소를 넣었다(옛 주소의 키와 같음을 확인).
- 17:29 KT 공유기 수동 IP 할당에 와이파이 MAC → 172.30.1.48을 더했다(헤드리스 크롬으로 관리 화면의 스크립트를 그대로 써서, 시험 실행으로 LAN 설정이 그대로임을 확인한 뒤). 적용하는 동안 Jetson·인터넷·Hub 구독이 끊기지 않았다.
- 12-16 확인: 와이파이로 옮긴 뒤 바깥 HTTPS가 가끔 멈춘다. sHome 상태 읽기 실패가 12-06~12-12에는 0건, 12-13부터 하루 약 500건이고 모두 `TLS handshake timeout`(Go 기본 10초)이다. 그래서 브리지가 조명을 한 시간에 1~2번, 1~3분씩 오프라인으로 알린다. sHome 탓이 아니다: Jetson에서 google.com HTTPS 25번 중 4번, naver.com 25번 중 1번이 12초 안에 끝나지 않았다. 한 번은 TLS가 0.16초에 끝난 뒤 본문을 받다가 15초 멈췄다. 공유기까지 핑은 56바이트·1400바이트·8개씩 몰아 보내기 모두 0% 손실이고 신호는 -39dBm이다. TCP 재전송 타임아웃(TCPTimeouts) 3339번에 순서 어긋남(OFOQueue)은 88번뿐이라, 패킷 몇 개가 아니라 한동안 통째로 멈추는 것으로 보인다(추정). wlan0 RX dropped가 받은 패킷의 약 13%다. 블루투스 검색은 꺼져 있고(Discovering no), 실패는 하루 내내 고르게 퍼져 매트 읽기(10분 간격)와 맞지 않는다. 동글 드라이버(본선 밖 Realtek 드라이버)를 의심한다. 매트·급식기·PC 켜기는 집 안 통신이라 영향이 없다.
- 12-16 두 동글을 한 허브에 꽂은 탓인지 봤다. 허브(VIA Labs 2109:2813)는 USB 2.0(480M)으로만 붙어 있어(10000M 버스에는 아무것도 없음) USB 3.0 잡음은 해당하지 않고, 부팅 뒤 USB 오류는 없다. 블루투스를 `bluetoothctl power off/on`으로 번갈아 끄고 google.com HTTPS를 30번씩 받았다: 켬 150번 중 7번, 끔 150번 중 3번 실패. 끈 채로도 실패가 나고 차이는 우연과 가리기 어렵다. 받은 패킷 중 버려지는 비율(9~19%)도 켬·끔이 비슷했다. 작은 응답(`generate_204`)은 켬·끔 160번 모두 됐다. 시험 중 매트 읽기가 2번 실패했고(어댑터 꺼짐), 다음 읽기에서 돌아왔다.
- Jetson 커널에는 본선 USB 와이파이 드라이버가 모듈로 들어 있다: `mt76x2u`(MT7612U, 2.4/5GHz), `mt76x0u`(MT7610U), `mt7663u`, `mt7601u`, `rt2800usb`, `ath9k_htc`, `rtl8xxxu`. 이 칩의 동글은 따로 드라이버를 빌드하지 않아도 된다(꽂아 보지는 않았다).
- 12-16 20:35 드라이버 옵션 시험. 설정 파일은 그대로 두고 `modprobe` 명령줄로 바꿔 가며 다시 올리고, google.com HTTPS를 60번씩 받았다(스크립트는 SSH와 떨어져 `systemd-run`으로, 연결이 90초 안에 안 돌아오면 기본값으로 되돌리고 그래도 안 되면 재부팅하게). 한 번씩만 잰 값이다.

  | 옵션 | 실패 | 버려진 패킷(RX dropped) |
  |---|---|---|
  | 기본(`rtw_usb_rxagg_mode=2`) | 1 | 12.8% |
  | `rtw_usb_rxagg_mode=0` | 0 | 1.7% |
  | `rtw_usb_rxagg_mode=0 rtw_ampdu_enable=0` | 5 | 20.8% |
  | `rtw_ht_enable=0`(11g, 최대 54Mbps) | 0 | 1.1% |

  다시 올릴 때마다 와이파이가 15~30초 끊겼고, Google 구독은 1~2초 만에 다시 이어졌다. 다만 장치가 새로 생기면 브리지 mDNS가 옛 wlan0을 잡고 있어(`send ENODEV 224.0.0.251`, `No address to send from on interface wlan0`) 브리지를 다시 띄워야 한다.
- 12-16 20:42 `rtw_usb_rxagg_mode=0`을 `/etc/modprobe.d/rtl8188fu.conf`에 넣고 다시 올렸다(백업 `~/smartria/backup/20261216-before-rxagg/`: 옛 설정 파일과 옛 서버 바이너리). 33초 뒤 연결, 서버(재시도 넣은 판)와 브리지를 다시 띄웠다. 2초 뒤 Hub 구독, 기기 16개 모두 연결. 효과는 몇 시간의 sHome 읽기 실패 수로 본다(전에는 한 시간에 약 20번).
- 12-16 20:42~21:43 한 시간: sHome 읽기 실패 0번(로그의 2건은 20:42:37 옛 서버를 끌 때의 `context canceled`), 재시도 0번, 끊김 표시 0번, 브리지 offline 0번. 재시도가 필요한 일 없이 드라이버 설정만으로 멈춤이 사라졌다. 21:45 google.com 30번도 실패 0, 그동안 받은 패킷 2432개 중 버림 11개(0.5%). 한 시간 동안 누적 버림은 13816개 중 1945개(14%)인데, 쉬는 동안 들어오는 방송 프레임 등이 섞인 값으로 보인다(추정). 트래픽이 있을 때의 비율로 비교한다.
- 남은 것: PC 켜기(Wake-on-LAN)가 와이파이에서 되는지 시험. 하루 이상 sHome 실패 수를 더 지켜보기(다시 늘면 MT7612U 같은 본선 드라이버 동글이나 유선).
- 유선을 빼고 옮길 때 바꿀 것(위에서 함): 위 `MATTER_MDNS_NETWORKINTERFACE`를 `wlan0`으로(브리지 다시 띄움), `smartria-neighbor`의 `IFACE=eth0`을 `wlan0`으로, Hub 화면(`hubcheck cast`)의 주소를 와이파이 주소로. 공유기에서 와이파이 주소를 고정해 두면 좋다.

## 출처

- [ipTIME FAQ: IPv6 지원](https://iptime.com/support/faq/27999)
- [Google: Prepare your smart home for Matter](https://support.google.com/googlehome/answer/12391458?hl=en)
