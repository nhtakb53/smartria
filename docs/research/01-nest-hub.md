# Nest Hub 2세대 조사

조사일: 2026-12-02. "확인"은 공식 문서나 저장소를 직접 본 것, "추정"은 근거가 간접적인 것이다.

## 결론

- Nest Hub에 앱을 설치하는 공식 방법은 없다. 화면을 바꾸는 공식 경로는 **Cast Web Receiver**(Hub의 브라우저에서 도는 HTML/JS 앱) 하나다.
- Hub 화면에서 내 Cast 앱을 여는 진입점이 없다. 같은 LAN의 송신기(우리 서버)가 띄워야 한다.
- 음성 앱을 붙이는 공식 경로(Conversational Actions, Interactive Canvas)는 2023-06-13에 종료됐다. Web Receiver에서 Hub 마이크를 쓸 수 있다는 공식 문서도 없다.
- 루팅(부트로더 취약점으로 Ubuntu 설치)은 2022년 펌웨어 기준이고 Hub 기본 기능을 잃는다. 쓰지 않는다.

## 공식 도구

| 도구 | 하는 일 | 상태 | 비용·등록 | 메모 |
|---|---|---|---|---|
| Cast Web Receiver (CAF) | HTML5/JS 앱을 Cast 기기에서 실행 | 사용 가능. 3.0.0157 (2026-10-27) | 개발자 등록 $5(1회, 환불 불가) | [등록](https://developers.google.com/cast/docs/registration) |
| 터치 최적화 | `uiConfig.touchScreenOptimizedApp`, `cast.framework.ui.Controls` | 사용 가능 | 없음 | `cast-media-player`를 안 쓰면 직접 켜야 함. [문서](https://developers.google.com/cast/docs/web_receiver/optimize-smart-displays) |
| 원격 디버깅 | `chrome://inspect` 또는 `<Hub IP>:9222` | 사용 가능 | Hub를 개발 기기로 등록 | 같은 개발자 계정, 같은 네트워크. [문서](https://developers.google.com/cast/docs/debugging/remote_debugger) |
| Cast Debug Logger | 수신기 로그 오버레이 | 사용 가능 | 등록 기기 | 펌웨어 1.44 이상 |
| CaC Tool | 웹 기반 테스트 송신기 | 사용 가능 | 없음 | casttool.appspot.com/cactool/ |
| Google Home APIs | 기기, 구조, 커미셔닝, 자동화 | 사용 중 | 개발 프로젝트 | Android/iOS 앱 전용. 서버용 REST 없음 |
| Matter / Thread | Hub 2세대는 Matter 허브이자 Thread 보더 라우터 | 사용 중 | 테스트 VID 0xFFF1~4 | 개발용 기기는 개발 계정 멤버만 커미셔닝 |
| Local Home SDK, Cloud-to-cloud | 우리 기기를 Google Home에 노출 | 사용 중 | 콘솔 프로젝트 | 방향이 반대(우리가 Google 기기를 제어하는 용도 아님) |
| Conversational Actions, Interactive Canvas | 음성 대화 앱 | **2023-06-13 종료** | | [공지](https://developers.google.com/assistant/ca-sunset) |
| Assistant SDK | 기기에 Assistant 내장 | v1alpha2 문서만 남음 | | Hub에 앱을 올리는 수단 아님 |
| Gemini for Home | Hub 2세대 대상 | | | 개발자 확장 수단 못 찾음 |
| Home MCP | 개인 에이전트가 집 기기를 조회·제어 | 2026-09-16 출시 | | 미국, Premium Advanced 구독, 영어 한정 얼리 액세스 |
| 스크립트 편집기 | 자동화 YAML | 프리뷰 문구 확인 | 없음 | home.google.com/automations |
| OS (Fuchsia) | | 2023-05 전환 | | 개발자에게 열려 있다는 근거 없음 |

## Web Receiver 동작에서 실기기로 확인할 것

| 항목 | 문서 내용 | 걱정되는 점 |
|---|---|---|
| 대기 시간 | `disableIdleTimeout: true`면 idle이어도 닫지 않음(미디어 아닌 앱 전용) | Fuchsia 전환 뒤 캐스트한 페이지가 약 30초 만에 기본 화면으로 돌아간다는 보고, `disableIdleTimeout`이 효과 없었다는 이슈 글(본문 미확인) |
| 송신기 연결 | `maxInactivity` 기본 10초(하트비트) | 디버거를 붙일 때는 길게(예: 3600) |
| 터치 | 스마트 디스플레이에서 터치 지원 | 일반 웹 UI의 터치 이벤트 전달은 문서에 없음. Cast 미디어 오버레이가 터치를 가로챈다는 사례(Funke)가 있어 숨겨야 함 |
| 마이크 | 언급 없음 | 2026-12-03 우리 실측: HTTPS 페이지에서 권한 `denied`, `getUserMedia`는 `NotFoundError`(`04-hubcheck-results.md` 3회차) |
| 그래픽 | WebGL, WebGPU, WASM 언급 없음 | 가벼운 HTML/CSS로 만든다 |
| 해상도 | 이미지 720p까지. 실제 패널은 문서에 없음 | 공개 프로젝트들은 1024x600 기준으로 그림 |

## Cast 앱 등록 절차

1. Cast Developer Console에 개발자 등록($5).
2. Custom Receiver 앱을 만들고 수신기 URL(HTTPS)을 넣어 앱 ID를 받는다.
3. Add New Device에 Hub 시리얼을 넣는다. 약 15분 뒤 "Ready for Testing"이 되면 Hub 전원을 껐다 켠다.
4. 게시 전에는 등록한 기기에서만 동작한다. 개인용이면 게시하지 않아도 된다(추정).

## GitHub 참고 프로젝트

지표: 2026-12-02, 최근 90일 기준. 스타 증가량은 GitHub API가 막혀 측정하지 못했다.

| 저장소 | ★ | 90일 커밋 | 쓸 곳 |
|---|---|---|---|
| `vishen/go-chromecast` | 984 | 7 | Go Cast 클라이언트. 라이브러리로 쓰거나 구조 참고 |
| `home-assistant-libs/pychromecast` | 2,712 | 29 | Cast 프로토콜 동작의 기준 구현(참고만) |
| `okchum/mantel-cast` | 0 | 11 | Go 표준 라이브러리로 Cast v2와 mDNS를 직접 구현. 대기 화면 감지, 재투사, 밤에 끄기 |
| `matthias-wortmann/nest-hub-claude-code-usage` | 1 | 4 | 터치 앱 등록, 미디어 오버레이 숨김, idle 해제 방식 |
| `swiergot/ha-catt-fix` | 31 | 2 | 숨긴 미디어 재생으로 10분 종료를 피하는 방식 |
| `stestagg/dashcast` | 152 | 0 | 공개 URL 수신기. 2022년 이후 멈춤. 의존하지 않는다 |
| `frederic/chipicopwn` | 227 | 0 | 루팅. 쓰지 않는다 |

## 확인하지 못한 것

- 실제 패널 해상도(페이지 창은 1024x600, `screen`은 1280x720으로 보고됨). Chrome 152와 마이크(막힘)는 `04-hubcheck-results.md`에서 확인함
- Hub 2세대에서 `disableIdleTimeout`이 기본 화면 복귀를 막는지
- Home APIs의 "Home runtime" 공식 정의
- SDM API의 "Display"가 Nest Hub를 뜻하는지
- 스크립트 편집기가 정식인지
- 비공식 로컬 API(`rithvikvibhu/GHLocalApi`, 2020 이후 갱신 없음)의 현재 펌웨어 동작
