# hubcheck

Nest Hub 2세대에서 Cast 수신기가 실제로 어떻게 동작하는지 재는 실험 도구다. 설계 문서 `docs/design.md` 12절의 S1을 확인한다.

Hub와 **같은 와이파이에 있는 컴퓨터**에서 실행한다. 이 컴퓨터가 테스트 페이지 서버가 되고, 공개 수신기 DashCast로 Hub에 그 페이지를 띄운다. 페이지가 보내는 보고와 Hub 상태 변화를 시간순으로 기록한다.

## 확인하는 것

| 항목 | 방법 | 사람이 Hub 앞에 있어야 하나 |
|---|---|---|
| Hub 모델, 이름, Cast 정보 | `find`, `info` | 아니오 |
| 페이지가 몇 분 유지되고 무엇으로 바뀌는지 | `run`이 5초마다 Hub 상태 기록 | 아니오 |
| Hub 브라우저: Chrome 버전, 해상도, WebGL, WebGPU, WASM, 음성 API, 음성 목록 | 페이지가 보고 | 아니오 |
| 터치 없이 소리 재생 허용 여부 | 페이지가 `play()` 결과를 보고 | 아니오 (들리는지는 사람이 확인) |
| 마이크 권한 | 페이지가 `getUserMedia` 결과를 보고. HTTPS로 띄울 때만 의미 있음 | 아니오 |
| 터치 전달 | 화면 버튼을 누르면 횟수가 보고됨 | **예** |
| "OK Google" 뒤 페이지가 닫히는지 | `run` 중에 "OK Google, 몇 시야?"라고 말해 봄 | **예** |
| 페이지가 내려가면 다시 띄우기 | `run -recast` | 아니오 |

## 준비

1. `dist/`에서 집 컴퓨터에 맞는 파일 하나를 옮긴다. Windows는 `hubcheck-windows.zip` 하나만 옮기면 된다. 실행 파일, 더블클릭용 `run-quick.bat`(1분), `run-basic.bat`(최대 12분), `run-quiet.bat`(소리 없이), 설명서 `README-ko.txt`가 들어 있다. 배치 파일은 모두 `-mode both`로 돈다.

   | 파일 | 대상 |
   |---|---|
   | `hubcheck-macos-arm64` | Apple 실리콘 Mac |
   | `hubcheck-macos-amd64` | Intel Mac |
   | `hubcheck-windows-amd64.exe` | Windows |
   | `hubcheck-linux-amd64` | Linux PC |
   | `hubcheck-linux-arm64` | Jetson, 라즈베리파이 |

2. OS별로 처음 한 번 할 일이 있다.
   - macOS: 터미널에서 `xattr -d com.apple.quarantine hubcheck-macos-arm64 && chmod +x hubcheck-macos-arm64`. 처음 실행할 때 "로컬 네트워크 접근" 허용을 묻으면 허용한다.
   - Windows: 처음 `run`을 실행할 때 방화벽 창이 뜨면 "개인 네트워크"를 허용한다. 허용하지 않으면 Hub가 테스트 페이지를 못 연다.
   - Linux: `chmod +x hubcheck-linux-*`. 방화벽이 있으면 8765 포트를 연다.

3. 집 컴퓨터가 Hub와 같은 와이파이(게스트 네트워크가 아닌 곳)에 있어야 한다.

## 순서

아래 예시의 `hubcheck`는 옮긴 파일 이름으로 바꿔 쓴다.

```sh
hubcheck find                 # 1. Hub 이름과 IP 확인
hubcheck status               # 2. 지금 Hub에 떠 있는 것
hubcheck info                 # 3. 펌웨어 정보(비공식, 실패해도 괜찮음)
hubcheck run                  # 4. 기본 시험(mode funke). 최대 12분, 페이지가 내려가면 바로 끝남
```

- 빠르게 브라우저 정보, 소리, 마이크 반응만 보려면 `hubcheck run -minutes 1`. 결과는 띄우고 10초 안에 나온다.
- 4번이 끝나면 요약이 화면에 나오고 `hubcheck-results/<시각>/`에 저장된다.
- 4번에서 페이지가 일찍 내려가면 `hubcheck run -mode both`으로 한 번 더 돌린다.
- 시간이 되면 `hubcheck run -recast -minutes 30`으로 지킴이도 시험한다.
- Cast 기기가 여러 대면 `-hub "거실"`처럼 이름 일부나 IP를 준다.
- 끝나면 Hub를 원래 화면으로 돌려놓는다. 중간에 끝내려면 Ctrl+C를 누른다. 그래도 페이지가 남아 있으면 `hubcheck stop`.

**소리:** 자동 시험이 짧은 삐 소리와 "스마트리아 점검"이라는 음성을 작게 낸다. 집에 사람이 있어 놀랄 것 같으면 `-sound=false`를 붙인다. 그러면 자동 소리 시험은 건너뛴다.

## 대시보드 띄우기(cast)

smartria 대시보드를 Hub에 띄운다. 주소 끝 `#t=…`에 화면 토큰이 들어가므로 `-url -`로 표준 입력에서 읽게 하면 명령 줄(다른 프로세스가 볼 수 있음)에 토큰이 남지 않는다.

```sh
# Jetson에서. 첫 번째 화면 토큰으로 띄우고, Hub가 기본 화면으로 돌아가면 다시 띄운다
T=$(grep ^SCREEN_TOKENS= ~/.config/smartria/smartria.env | cut -d= -f2 | cut -d, -f1)
echo "http://172.30.1.33:8730/ui/#t=$T" | setsid nohup ~/smartria/bin/hubcheck cast -hub 172.30.1.89 -url - -keep >> ~/smartria/cast.log 2>&1 &
```

- `-keep`은 30초마다 Hub 상태를 본다. 기본 화면(Backdrop)일 때만 다시 띄우고, 음악이나 타이머 같은 다른 앱은 건드리지 않는다.
- 끄기: `pkill -x hubcheck`, 그다음 `hubcheck stop -hub 172.30.1.89`. `pkill -f "hubcheck cast"`는 그 명령을 담은 ssh 셸까지 잡으니 쓰지 않는다.

## 모드

| 모드 | 페이지 설정 | 근거 |
|---|---|---|
| `none` | Cast SDK를 쓰지 않음. DashCast 기본 동작 그대로 | 비교 기준 |
| `funke` (기본) | `touchScreenOptimizedApp`, `disableIdleTimeout`, `skipPlayersLoad`, 터치 오버레이 숨김 | `matthias-wortmann/nest-hub-claude-code-usage` |
| `cattfix` | 숨긴 `cast-media-player`, `disableIdleTimeout`, 9분마다 1픽셀 이미지 재생 | `swiergot/ha-catt-fix`, Home Assistant Cast |
| `both` | `funke`와 `cattfix`를 함께 | |

## 마이크 시험(HTTPS, 선택)

Hub는 `http://` 페이지에서 마이크 API 자체를 열지 않는다. 마이크를 제대로 시험하려면 페이지를 HTTPS로 띄워야 한다. 집 컴퓨터에 `cloudflared`가 있으면 임시 HTTPS 주소를 만들 수 있다.

```sh
cloudflared tunnel --url http://localhost:8765     # 출력된 https://...trycloudflare.com 주소를 복사
hubcheck run -public-url https://xxxx.trycloudflare.com -minutes 2
```

이렇게 하면 테스트 서버가 시험하는 동안 인터넷에 열린다. 주소는 무작위이고 테스트 페이지와 보고 기능만 있다. 끝나면 `cloudflared`를 바로 끈다.

## 결과 전달

`hubcheck-results/<시각>/`의 `summary.txt`와 `events.jsonl` 두 파일을 보내면 된다.

## 빌드

```sh
go build -o hubcheck .
# 배포용
GOOS=darwin GOARCH=arm64 go build -o dist/hubcheck-macos-arm64 .
GOOS=windows GOARCH=amd64 go build -o dist/hubcheck-windows-amd64.exe .
```

`hubcheck serve`는 테스트 페이지 서버만 띄운다. 일반 브라우저로 `http://localhost:8765/?mode=none`을 열어 페이지를 미리 볼 수 있다.
