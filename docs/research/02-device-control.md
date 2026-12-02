# 기기 제어 조사

조사일: 2026-12-02. 대상은 집에 있는 Google Home 연동 기기, SmartThings 기기, LG ThinQ 기기다. 기준은 Go 서버에서 개인 용도로 제어하는 것이다. thinq.developer.lge.com은 조사 환경에서 열리지 않아 직접 읽지 못했다.

## 결론

| 플랫폼 | 서버에서 제어 | 비용 | 판단 |
|---|---|---|---|
| LG ThinQ | ThinQ Connect REST + MQTT 푸시, 개인 PAT | 무료 | **Go에서 직접 연동.** 한국에서 PAT 발급과 호출이 되는지 먼저 시험 |
| SmartThings | REST. 장기 연동은 OAuth 앱 | **2026-11-04부터 Developer Plan 월 $4.99** | 유료 결정이 먼저. 안 내면 Matter 공유나 SmartThings 루틴으로 우회 |
| Google Home 연동 기기 | 서버용 공식 API 없음 | | Matter 기기는 멀티 어드민으로 공유받아 직접 제어. 나머지는 모델별 검토 |

## 플랫폼별

| 플랫폼 | 방법 | 인증·만료 | 상태 받기 | 위치 | Go | 제약 |
|---|---|---|---|---|---|---|
| SmartThings | REST `api.smartthings.com` | 신규 PAT 24시간 만료(2024-12-30~). OAuth 토큰 약 24시간, refresh | 웹훅(공개 URL 필요), SSE(유료 플랜) | 클라우드 | 비공식 `tj-smith47/smartthings-go`(검증 안 함) | 앱 60회/분, 기기별 12회/분. 구독 생성 40건/15분 |
| LG ThinQ Connect | REST `https://api-{region}.lgthinq.com/` | PAT(connect-pat.lgthinq.com). 만료 정책 못 찾음 | MQTT(AWS IoT Core) 푸시 | 클라우드 | 없음. 공식 Python `thinqconnect`, HA `lg_thinq` 참고 | Wi-Fi 모델만. 요청 한도 수치 못 찾음 |
| Google Home (Home MCP) | 원격 MCP, 사용자 OAuth | Google Cloud 프로젝트 | 상태·이벤트 조회 | 클라우드 | 없음 | 미국 Premium Advanced, 영어 한정. 한국에서 못 씀 |
| Google Assistant SDK 텍스트 명령 | HA `send_text_command` 방식 | 미게시 앱은 7일마다 만료 | 못 받음 | 클라우드 | | 2026 동작 미확인. 샘플 저장소 2023-10 아카이브. 의존하지 않는다 |
| Matter 멀티 어드민 | 두 번째 컨트롤러로 직접 제어 | Matter fabric | Matter 구독 | **로컬** | 순수 Go 구현은 성숙도 불명(`tom-code/gomat` 등) | Thread 기기는 Thread 자격 증명 필요 |

## SmartThings 유료화

- 2026-11-04 Developer Plan 시작. 월 $4.99(미국 기준), 월 10만 회 호출, 앱 설치 10개. 한국이 판매 국가에 포함. 원화 가격은 못 찾음.
- 플랜이 없으면 앱을 새로 만들거나 고칠 수 없다. 2026-12-15 이후 플랜 없는 OAuth 앱은 API 접근이 제한되거나 중지될 수 있다.
- SmartThings 앱, 앱 안의 루틴, 허브의 Edge 드라이버는 계속 무료다.
- PAT는 삼성이 "임시 테스트용"으로 규정했다. 24시간 PAT를 스크립트로 갱신하는 방식은 쓰지 않는다.
- 출처: [블로그](https://blog.smartthings.com/smartthings-updates/smartthings-api-additional-details-for-developers-and-business-partners/), [PAT 공지](https://community.smartthings.com/t/changes-to-personal-access-tokens-pat/292019/1), [요율](https://developer.smartthings.com/docs/getting-started/rate-limits)

## LG ThinQ

- 2024-12-17 공개. 개인용 ThinQ API와 기업용 ThinQ Business API로 나뉜다.
- 필요한 구현은 `devices`, `state`, `control` 세 엔드포인트와 MQTT 구독이다. MQTT 인증서는 `POST client/certificate`로 받는 것으로 보인다(추정).
- 지원 기기는 에어컨, 세탁기, 건조기, 냉장고, 김치냉장고, 로봇청소기, 식기세척기 등 약 30종이다. NFC 전용 구형 모델은 안 된다.
- `pythinqconnect`에 KR 국가 코드가 있다. 한국에서 실제로 되는지는 확인하지 못했다.
- 공식 사이트에 "제휴 계약 필요"라는 문구가 있다는 2차 보고가 있다. 개인 PAT 사용과 어떻게 다른지 약관을 확인한다.
- 출처: [pythinqconnect](https://github.com/thinq-connect/pythinqconnect), [HA lg_thinq](https://www.home-assistant.io/integrations/lg_thinq), [LG 보도자료](https://www.lg.com/global/newsroom/news/home-appliance-solution/lg-opens-thinq-api-to-foster-smart-home-innovation/)

## Google Home 연동 기기

- 서버에서 부를 수 있는 공식 경로는 Home MCP뿐이고 한국에서 못 쓴다. Home Developer MCP는 문서 검색 도구라 기기 제어가 없다.
- Matter 기기: Google Home 앱의 "연결된 Matter 앱 및 서비스"에서 페어링 코드를 만들어 우리 컨트롤러와 공유한다. 공유받은 컨트롤러는 LAN에서 기기와 직접 통신한다. 한국 앱에 같은 메뉴가 있는지는 확인하지 못했다.
- Thread 기기: Hub 2세대가 보더 라우터라 경로는 있다. 하지만 Thread 자격 증명 공유가 Android Play 서비스 API에 묶여 있고, Hub 2세대에서 자격 증명을 가져오지 못한 사례가 있다. Jetson 단독으로 가져오는 방법은 못 찾았다.
- Go Matter 컨트롤러는 아직 믿기 어렵다. chip-tool이나 matter.js를 사이드카로 두고 Go에서 호출하는 쪽이 안전하다(추정).
- Matter가 아닌 기기는 기기 모델을 알아야 판단할 수 있다(제조사 API, SmartThings 이전 등).

## Home Assistant를 중간에 두는 안

- 장점: SmartThings, ThinQ, Matter, Thread 통합을 남이 유지보수한다.
- 단점: SmartThings는 HA를 써도 같은 유료 플랜이 필요하다(HA 2026.12부터 새 방식, 구방식 12-15 중단). 구형 Jetson(Ubuntu 18.04, 커널 4.9)에서 현행 HA가 도는지 확인하지 못했다. 공식 컨테이너는 Docker 19.03.9 이상과 libseccomp 2.4.2 이상을 요구한다.
- 판단: 기본은 Go 직접 연동. 기기 종류가 늘어 직접 구현 부담이 커지면 새 하드웨어에 HA를 두고 Go가 HA의 WebSocket/REST만 부르는 구성으로 바꾼다.

## 확인하지 못한 것

- SmartThings: PAT로 REST를 부를 때 12-15 이후에도 플랜이 필요한지, 원화 가격, 가상 스위치를 Google Home에 노출하는 방법
- LG ThinQ: PAT 만료, 요청 한도, 한국 동작, "제휴 계약" 문구의 의미
- Google: Home MCP 한국 제공 시점, Assistant SDK의 2026 동작
- Matter: Nest Hub 보더 라우터 뒤 Thread 기기를 Jetson 컨트롤러가 제어한 사례, 한국 Google Home의 Matter 공유 메뉴
- 집에 있는 기기의 모델명과 Matter 지원 여부, SmartThings 허브 유무
