# 음성 조사

조사일: 2026-12-02. 목표는 "OK Google"처럼 음성으로 명령해 내 루틴을 실행하는 것이고, 가능하면 호출어와 음성 처리까지 직접 만드는 것이다. 호출어는 집 강아지 이름과 다른 별도 이름으로 한다(2026-12-02 결정). "확인"은 공식 문서·저장소를 직접 본 것, "추정"은 간접 근거, "못 찾음"은 찾지 못한 것이다.

## 결론

- Hub 마이크는 Cast Web Receiver에서 열리지 않았다(2026-12-03 실측, `04-hubcheck-results.md` 3회차). HTTPS 페이지에서 권한이 처음부터 `denied`이고 `getUserMedia`는 `NotFoundError`였다. 화면 터치 뒤와 등록한 우리 앱에서는 아직 시험하지 않았지만 가능성은 낮게 본다.
- 길은 둘이다.
  1. **Hub 기본 어시스턴트를 방아쇠로 쓴다.** "OK Google, ○○" 루틴이 Matter 가상 기기를 켜고, 우리 서버가 그걸 받아 실행한다. 마이크와 인식은 Google 것을 쓴다. 호출어는 못 바꾸고 문구 단위 고정 명령만 된다.
  2. **Jetson에 마이크를 달고 직접 처리한다.** 호출어, 인식, 의도, 응답 음성을 전부 만든다. 전용 호출어는 이 길로만 된다.
- 가장 큰 불확실성은 Gemini for Home이다. 한국어와 한국이 "12월 출시 예정"으로 적혀 있다. 전환되면 루틴의 음성 시작 조건이 어떻게 되는지 못 찾았다. 1번 길이 여기에 걸려 있다.

## 1. Hub 기본 어시스턴트 + Matter 가상 기기

**음성 시작 조건**
- 스크립트 편집기(Public Preview)의 시작 조건은 `assistant.command.OkGoogle`이고, `eventData.query`에 문구를 적는다. [도움말](https://support.google.com/googlehome/answer/13460475)
- 한국어 루틴 도움말에 "맞춤 음성 명령을 말할 때 루틴을 시작합니다"가 있다. [루틴(ko)](https://support.google.com/googlehome/answer/7029585?hl=ko). 스크립트 편집기의 한국어 지원은 못 찾음.
- Gemini for Home: [한국어 지원 페이지](https://support.google.com/googlenest/answer/16618650?hl=ko)에 한국어와 대한민국이 "12월 출시 예정"이다. Nest Hub 2세대는 전체 기능 대상이다. 맞춤 루틴이 바뀐다는 공식 자료는 못 찾음.
  - 2026-12-02 다시 확인: 공식 페이지는 그대로 "12월 출시 예정"(사전 체험판 목록, 날짜 없음, 페이지 수정일 표시 없음). 10~11월 제3자 글들은 한국 일정을 못 찾았다고 적었다. 공식 페이지를 따른다.
  - 같은 날 Nest Hub 펌웨어: `32.20260727.103.13702902`, stable 채널, `has_update:false`(로컬 `eureka_info`). Google 펌웨어 표의 Nest Hub 2세대 최신 버전과 같다.

**Matter 가상 기기**
- Google Home은 Matter 브리지를 지원한다. 가상 기기는 **On/Off Plug-in Unit이나 On/Off Light**로 노출한다. On/Off Light Switch 타입은 등록은 되지만 제어가 안 된다. [지원 기기](https://developers.home.google.com/matter/supported-devices)
- 테스트 VID(0xFFF1~4)는 소비자 기기에 쓸 수 없고, 개발자나 Field Trial 사용자만 커미셔닝할 수 있다. 개인용 상시 사용은 "개발자 본인의 개발 기기"라는 해석에 기댄다. [Pair](https://developers.home.google.com/matter/integration/pair)
- Developer Console integration이 꼭 필요한지는 문서끼리 충돌한다(Google 문서는 필요, matter.js 문서는 선택). 직접 시험한다.
- 실제 사용 사례와 지연 실측은 못 찾음. 추정은 Google 인식과 루틴 1~3초에 Matter 전달 0.3~1초다.

**브리지 구현**
- Go로 된 Matter 기기 구현(`slepogin/gomatter`, `SukramJ/go-fabric`)은 성숙도 불명이다.
- matter.js나 matterbridge(Node 22.13 이상, IPv6 필요)를 사이드카로 둔다. matterbridge는 외부 트리거로 Webhooks 플러그인을 쓴다.
- Node 22는 glibc 2.28 이상을 요구한다. Jetson Nano의 Ubuntu 18.04는 glibc 2.27이라(추정) 직접 설치가 안 되고 Docker(Ubuntu 22.04 이미지)가 필요할 가능성이 크다. Xavier NX(JetPack 5, Ubuntu 20.04)는 직접 설치된다.

## 2. Jetson 마이크 + 자체 파이프라인

**호출어**

| 엔진 | 한국어 | 비용 | Jetson | Go | 판단 |
|---|---|---|---|---|---|
| Picovoice Porcupine | 커스텀 학습 가능 | 무료 티어 2026-06-30 종료 보고 | Linux x86_64만 | 없음 | 부적합 |
| sherpa-onnx KWS | 사전학습 모델은 중국어·영어뿐 | Apache-2.0 | 됨 | 공식 Go API | 한국어는 직접 학습 필요 |
| openWakeWord | 한국어 공식 지원 없음. 한국어 "하나" 학습 논문 있음 | 모델 라이선스 미확인 | Python | 없음 | 합성 음성으로 학습하는 대안 |
| microWakeWord | 근거 못 찾음 | | ESP32·Android 위주 | 없음 | 제외 |

- 현실적인 방법(추정): sherpa-onnx **한국어 스트리밍 음성 인식**을 상시 돌려 전용 호출어 글자를 찾는다. 오탐이 크면 openWakeWord를 한국어 합성 음성으로 학습한다.
- 호출어가 짧으면 오탐이 많다. 3~4음절 이상, 일상어가 아닌 말을 고른다.

**한국어 음성 인식(STT)**

| 구분 | 후보 | 메모 |
|---|---|---|
| 로컬 | sherpa-onnx 한국어 zipformer | 스트리밍·비스트리밍 모델, Apache-2.0. **공식 Go API**(`k2-fsa/sherpa-onnx-go/v2`, v2.0.3 2026-11-22)와 마이크 실시간 인식 예제가 있다. 정확도 수치는 못 찾음 |
| 로컬 | SenseVoice, Whisper | sherpa-onnx로 실행 가능 |
| 로컬 | Nano에서 GPU 가속 | 근거 못 찾음. sherpa-onnx GPU 문서는 JetPack 6(Orin) 기준이다. faster-whisper는 CUDA 12 전용이다. Nano·TX2는 CPU로 시작하는 게 현실적이다 |
| 클라우드 | 네이버 클로바 스피치 | 실시간 스트리밍 있음. 시간당 약 1,200원(제3자 자료) |
| 클라우드 | 리턴제로 RTZR | 실시간 스트리밍 있음, 기본 무료 600분. 시간당 약 1,000원(제3자 자료) |
| 클라우드 | OpenAI gpt-4o-transcribe | 분당 약 $0.006, mini 약 $0.003(제3자 환산) |
| 클라우드 | Google Chirp 3 | 스트리밍 있음. ko-KR 포함 여부와 요금 못 찾음 |

**의도 파악**
- 정해진 문장 매칭이 먼저다. 10ms 미만이고 결과가 항상 같다.
- 맞는 문장이 없을 때만 LLM에 넘긴다. 자유롭게 말해도 되지만 1~3초가 더 걸리고 비용이 든다(추정). Home Assistant도 같은 순서를 쓴다.

**한국어 음성 합성(TTS)**

| 구분 | 후보 | 메모 |
|---|---|---|
| 클라우드 | Typecast API | 무료 플랜은 비상업·출처 표기. 지연 수치는 제3자 자료 |
| 클라우드 | Google, 클로바 보이스 | 이번에 확인 못 함 |
| 로컬 | Supertonic 3 | 한국어 포함 31개 언어, 코드 MIT, 모델 OpenRAIL-M. sherpa-onnx에 모델과 Go 예제가 있다. 원 저장소는 보관 상태 |
| 로컬 | MeloTTS Korean | MIT, CPU 실시간이라고 함. Nano 속도 못 찾음 |
| 로컬 | Piper 한국어 | 목록에는 있으나 HA 표는 미지원으로 적음. 들어 봐야 함. KSS 기반 모델은 비상업 |

**원거리 마이크**
- ReSpeaker XMOS XVF3800: Seeed가 Jetson에서 USB로 쓰도록 안내한다. 해외 가격 $73~119. 한국 구매처 못 찾음. [Seeed wiki](https://wiki.seeedstudio.com/respeaker_xvf3800_introduction/)

## 3. 응답을 Hub로 내보내기

- 커스텀 수신기 화면에서 HTML 오디오로 소리를 낼 수 있다는 실사례가 하나 있다(Nest Hub **Max**, 2026-10-28). 등록된 커스텀 앱은 터치 없이 소리를 낸다. DashCast 같은 공개 수신기는 터치 전까지 소리가 막힌다. [글](https://fullyautomatedthings.com/guides/nest-hub-custom-dashboard/)
- 같은 글에서 알 수 있는 운영 제약은 이렇다.
  - 터치는 미디어 세션이 열려 있을 때만 앱에 전달된다.
  - 재생이 없으면 약 10분 뒤 닫혀서 1픽셀 이미지를 9분마다 다시 로드한다.
  - "OK Google" 호출, 음악 재생, 업데이트가 앱을 닫을 수 있다.
- 그래서 우리 앱은 등록이 필요하고($5), "OK Google" 뒤에 화면을 다시 띄우는 로직이 필수다.

## 4. Hub 마이크

- `Derkitoo/nest-hub-mic-probe`는 시험 코드만 있고 결과가 없다. 검사 항목은 Permissions-Policy, `permissions.query`, `enumerateDevices`, `getUserMedia`다.
- 2026-12-03 우리 hubcheck로 같은 항목을 HTTPS에서 쟀다. 마이크 장치는 목록에 보이지만 권한은 `denied`, 실제로 열면 `NotFoundError`다. 터치 없이는 쓸 수 없다.
- 포럼과 이슈 트래커에서 실측 보고는 못 찾았다. 같은 문제를 겪은 다른 프로젝트는 "폰 푸시투톡, Hub는 출력 전용"으로 설계했다.

## 5. 참고: Home Assistant 음성 구조

- 파이프라인은 호출어, STT, 의도, TTS 순서다. 서비스끼리 Wyoming 프로토콜(TCP 위 JSONL 헤더 + PCM)로 잇는다. 인증이 없어 신뢰된 네트워크 전용이다. [wyoming](https://github.com/OHF-Voice/wyoming)
- TTS를 청크 단위로 스트리밍해 응답 시작을 약 0.5초로 줄였다.
- 한국어는 STT와 TTS 모두 클라우드만 지원한다. [languages.yaml](https://raw.githubusercontent.com/OHF-Voice/intents/main/languages.yaml)

## 확인하지 못한 것

- Gemini for Home 한국어가 실제로 나왔는지, 맞춤 루틴과 음성 시작 조건이 바뀌는지
- 스크립트 편집기의 한국어 지원
- 루틴에서 Matter 가상 기기까지의 지연과 안정성
- 테스트 VID 개인용 상시 사용의 허용 여부와 한도, Console integration 필요 여부
- Hub 마이크가 화면 터치 뒤나 등록한 우리 Cast 앱에서는 열리는지(터치 없는 DashCast HTTPS 페이지에서는 막힘)
- Hub 2세대에서 수신기 HTML 오디오 재생과 "OK Google" 뒤 동작
- go-chromecast의 커스텀 앱 ID 실행 지원
- 구형 Jetson에서 sherpa-onnx, Supertonic, MeloTTS의 속도와 Docker 사용 가능 여부
- 클로바, RTZR, Typecast 공식 요금과 Google Chirp 3 한국어 여부
- 전용 호출어 오탐률, XVF3800 국내 구매처
