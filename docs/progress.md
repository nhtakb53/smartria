# 진행 기록

한 일을 시간순으로 맨 아래에 한 줄씩 남긴다. 형식: `- 날짜 시각 [Windows] 한 일. 결과`. 2026-12-02 오후까지는 Mac 세션도 함께 썼다(`[Mac]`).

- 2026-12-02 [Mac] Nest Hub 2세대 확인 도구(hubcheck)로 실측. Cast로 화면 띄우기와 12분 유지 확인, 자동 소리 재생은 막힘
- 2026-12-02 [Mac] Jetson Xavier NX를 JetPack 5.1.8(Ubuntu 20.04)로 재설치하고 초기 설정
- 2026-12-02 [Mac] sHome API 읽기와 제어 실측. 조명, 난방, 환기 모두 동작(조명 약 2초, 난방·환기 응답 8~9초)
- 2026-12-02 [Mac] Go 서버와 Matter 브리지를 Jetson에 배포. Matter 명령으로 실제 조명 켜기·끄기 확인(7.7초, 9.1초)
- 2026-12-02 [Mac] 이름을 smartria로 바꾸고 GitHub(공개)에 첫 커밋. Jetson 서비스와 장비 이름도 smartria로 전환
- 2026-12-02 16:10 [Mac] 두 세션 협업 규칙을 CLAUDE.md에 추가. 다음: 집에서 Google Home에 브리지 등록(`docs/home-setup.md`)
- 2026-12-02 17:00 [Windows] 집 PC에 Go(winget) 설치, 서버·브리지를 PC에서 임시로 돌려 조명 제어 시험. sHome 로그인 잠금 방지(거절되면 다시 시도하지 않고 멈춤), 조명·난방은 바로 보내고 환기만 미리 읽기, 폴링 1분, 첫 폴링을 한꺼번에 내보내기(서버 재시작 때 브리지가 기기를 빠진 것으로 보던 문제)
- 2026-12-02 18:55 [Windows] Jetson을 집 LAN(172.30.1.33)에 연결하고 위 코드 배포(이전 파일은 `~/smartria/backup/20261202-before-344558b`), `POLL_SECONDS` 30→60. 집 PC의 서버·브리지는 끔
- 2026-12-02 19:01 [Windows] Google Home에 브리지 등록. 기기가 모두 오프라인으로 보임
- 2026-12-02 21:40 [Windows] 원인: KT 공유기가 IPv6 멀티캐스트를 막음(유니캐스트는 통과). Nest Hub를 이웃 표에 직접 넣자 연결되고 조명 앱·음성 제어 확인(`docs/research/08-home-network.md`). KT 2.4GHz MULTI-UNI 변환을 켬(효과 없음, 5GHz와 같게 둠)
- 2026-12-02 22:30 [Windows] 상태 오락가락 수정(기기별 명령 대기열) 배포, `smartria-neighbor` 서비스 설치, Jetson을 ipTIME LAN으로 옮김. 재부팅 뒤 약 2분에 Nest Hub 재연결 확인. 다음: Google Home에서 기기 이름·방 정리, 음성 시험
- 2026-12-02 23:05 [Windows] 작업을 집 PC로 일원화(Mac 세션 안 씀). 집 PC WOL이 안 되던 원인: ipTIME이 KT 아래 허브 모드라 밖에서 ipTIME 원격 PC 켜기에 닿지 않음. PC 쪽 빠른 시작·절전형 이더넷·Power Saving Mode 끔. Google Home "컴퓨터" 스위치(Jetson이 매직 패킷 발송) 배포, Jetson에서 보낸 매직 패킷이 PC 랜카드에 도착하는 것까지 확인. 다음: PC를 끄고 실제로 켜지는지 시험(BIOS ErP 확인)
- 2026-12-02 23:11 [Windows] 집 PC를 끄고 Google Home "컴퓨터"로 켜기 성공. 서버 기록: 23:10:45 꺼짐 감지, 23:11:08 매직 패킷, 23:11:42 켜짐(패킷부터 34초). BIOS는 따로 바꾸지 않음
- 2026-12-02 23:50 [Windows] KT 공유기에 Jetson DHCP 예약(172.30.1.33). 집 PC는 원래 Windows 수동 고정(.110, DHCP 범위 밖). ipTIME 2.4GHz를 1번·40MHz에서 11번 고정·20MHz로(KT 2.4GHz 4번과 안 겹침). 이때 ipTIME 2.4GHz 기기 8대 중 3대는 KT로 옮겨 붙고 1대(172.30.1.7)는 17분 뒤에도 안 붙음. 브리지 재연결 간격 수정, sHome 읽기 실패 3분 넘으면 연결 끊김, 서버 시작 직후 일부 목록 문제(complete 플래그) 수정·배포. 서버를 다시 켜도 1초 만에 다시 붙고 연결 끊김 표시 없음 확인
- 2026-12-03 01:00 [Windows] 자동급식기(페블펫 IPF-W100, Tuya 3.4) 연동. Tuya 개발자 프로젝트(Western America, 급식기 주인 계정 연결)로 로컬 키 확보, Go로 로컬 프로토콜 구현, 집 PC에서 상태 읽기와 1회분 실제 급식 확인(명령 0.07초, 2초 뒤 완료). Jetson에 "… 밥 5번" 스위치 배포. 다음: Google Home에서 5번 켜기와 루틴 문구 시험
- 2026-12-03 [Windows] 나비엔 온수매트(블루투스만 됨) 연동은 보류. Jetson에 블루투스가 없고, 매트가 Jetson과 멀어 USB 동글로는 안 닿을 것으로 판단. 다시 하면 매트 근처 ESP32 중계기와 폰 HCI 기록으로 통신 분석부터. Nest Hub가 받은 음성을 Jetson으로 통째로 넘기는 공식 방법은 없음을 확인(대화형 작업 2023 종료, Home MCP는 반대 방향)
- 2026-12-03 02:00 [Windows] 온수매트: 전원을 다시 넣어도 켜지지 않아 스마트 플러그로는 안 됨. 매트 옆 ESP32-C3(와이파이+블루투스) 중계기로 "연결 → 켜기/끄기 → 연결 해제" 방식으로 하기로 함. 다음: 폰 HCI 기록(켜기·끄기)과 보드 구매. 172.30.1.7은 다시 연결됨(같은 제조사 모듈 3대, 무슨 기기인지는 모름). 엘리베이터 호출·공동현관은 sHome API에 없음(`docs/research/06-shome.md`), GAYO(공동현관 출입 앱)는 연결하지 않음
- 2026-12-03 10:44 [Windows] Nest Hub 마이크 시험(HTTPS, hubcheck 3회차). Jetson에서 임시 cloudflared 주소로 DashCast에 띄움. 마이크 API는 있으나 권한 `denied`, `getUserMedia`는 `NotFoundError`라 터치 없이는 못 씀(`docs/research/04-hubcheck-results.md`). 집 PC에서는 Hub Cast 포트 TLS가 끊김(원인 모름, Jetson은 정상). 마이크는 집에 있는 USB 마이크로 시작, 부족하면 ReSpeaker Lite. Jetson은 와이파이 카드(Waveshare AC8265)를 달아 Nest Hub 자리로 옮길 계획. 급식기 루틴은 음성 명령이 Jetson까지 오지 않음(원인 확인 중)
- 2026-12-03 11:05 [Windows] 집 PC에서 Cast 연결이 안 되던 원인은 다른 프로젝트가 남긴 헤드리스 Chrome 52개(메모리 약 26GB)였다. 이 Chrome들이 Hub 8009에 연결 32개를 붙잡고 있었다. 모두 끄고 임시 프로필(5GB)을 지운 뒤 집 PC에서도 Cast가 붙는 것을 확인. 같은 마이크 시험을 PC에서 다시 돌렸고 결과는 3회차와 같았다(`04-hubcheck-results.md`). "달콩이 밥" 루틴을 음성으로 말했을 때 Jetson에는 명령이 오지 않았다. Google 쪽 문제로 보고 Hub 응답을 확인 중. 계획: Jetson에 무선 카드(Waveshare AC8265, M.2 Key E 슬롯이 비어 있고 Intel 8265 드라이버 있음)를 달아 와이파이로 Nest Hub 옆에 두고, 값싼 USB 마이크로 "헤이 구글, 스마트리아" 루틴 → Jetson이 마이크를 열어 다음 말을 처리하는 두 단계 방식을 검토
- 2026-12-03 13:05 [Windows] 급식기 음성: 루틴은 Hub가 문구 끝 "줘"를 잘라 들어 안 맞았고, 들린 문구로 시작 조건을 바꿔도 실행 안 됨(Jetson에 명령 안 옴, 원인 확인 중). 급식기 스위치 직접 명령("… 5회 켜 줘")은 됨. 이때 실제로 5회분이 나왔는데(급식기 DP14=5) 서버는 "급식 명령 실패"로 기록함. 급식기가 쓰기에 확인 응답만 하고 DP3을 돌려주지 않아서였다. `tuya.Set`이 확인 응답 뒤 3초 안에 DP가 안 오면 성공으로 보게 고침. 같은 때 sHome 토큰 만료 뒤 재로그인이 401로 계속 실패하는 것을 발견(13:00부터 2분에 9번). 로그인 요청에 만료된 토큰을 붙여 보내서였다. 로그인에는 토큰을 안 붙이게 고침. 둘 다 Jetson에 배포(커밋 4cada51, 바이너리 sha256 fe83bf82…), 이전 바이너리는 `~/smartria/backup/20261203-before-feedack/`
- 2026-12-03 13:25 [Windows] 급식기 음성 급식 확인. 사용자가 루틴과 기기 직접 명령 둘 다 된다고 확인. Jetson 기록: 13:17~13:25 급식 4번(각 5회분, 총 20회분), 매번 명령 받음 → 3초 → 급식 명령 보냄 → 4초 → 급식 끝(DP 14=5). 4cada51의 확인 응답 처리가 실제 기기에서 맞게 동작함. sHome 재로그인 수정은 다음 토큰 만료(약 12시간 뒤) 때 확인. 문서: home-setup(루틴 문제 확인 방법), design 6.6, 06-shome(토큰 수명)
- 2026-12-06 [Windows] 대시보드 설계. Go GUI(GPUI 계열), Go와 화면 연동, 스마트홈 대시보드 동향과 논문을 조사(`docs/research/09-dashboard.md`)하고 설계 초안(`docs/dashboard.md`)을 씀. 결론: 네이티브 Go GUI는 쓰지 않고(Hub에 WebGPU 없음, Gio·Fyne WASM gzip 2.7~11.8MB) 빌드 없는 웹 화면을 smartria에 embed, SSE 유지, coder/guts로 타입 생성. 지금 코드에서 SSE 인증(EventSource는 헤더 불가)과 느린 구독자 변경 버림 문제를 찾음. 다음: D1 가짜 데이터 화면
- 2026-12-06 04:05 [Windows] 대시보드 D1. 빌드 없는 화면(`internal/ui`, embed)과 가짜 기기 서버(`cmd/smartria-demo`, 실제 `internal/web` API 사용) 작성. 1024x600·폰·밤·유휴 화면 확인, 헤드리스 Edge(DevTools)로 켜는 중→켜짐, 실패 되돌림·알림, 난방 두 번 누름→명령 한 번, 급식 길게 누르기, 틀린 토큰·서버 끊김·재연결을 확인(페이지 오류 0, `experiments/uicheck`). Google Home의 이름·방은 브리지에 기록되지 않음(저장소에 국가 코드만). 다음: 조명과 방 짝 맞추기(Jetson 명령 기록으로), D2 서버 연결
