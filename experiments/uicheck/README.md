# uicheck: 대시보드 화면 확인

`cmd/smartria-demo`(가짜 기기)로 띄운 대시보드를 헤드리스 Edge에서 열고, DevTools 프로토콜로 누른 뒤 결과와 스크린샷을 남긴다. Node 24 내장 `fetch`와 `WebSocket`만 쓴다. 설치할 패키지는 없다.

| 파일 | 확인하는 것 |
|---|---|
| `ui.mjs` | 세 줄 방 배치, 조명 켜기(버튼 글자 "켜는 중" → 켜짐), 바뀌지 않는 기기(되돌림과 알림), 난방 표시, 환기 2단·끔과 타이머(같은 시간 다시 누르면 없앰, 꺼진 환기에 타이머면 2단으로 켬), 급식 한 번 누르기와 1분 잠금, 틀린 토큰, 폰(390x844)·세로 태블릿(800x1280)·PC(2560x1300), 밤, 대기화면(사진 밀기, 눌러서 돌아오기, 아래 버튼은 안 눌림) |
| `offline.mjs` | 틀린 토큰 배너, 서버를 끄면 배너와 버튼 잠금, 다시 켜면 저절로 붙는지 |

## 돌리기(집 PC, Git Bash)

```sh
OUT=/tmp/uicheck; mkdir -p $OUT
go build -o $OUT/smartria-demo.exe ./cmd/smartria-demo
$OUT/smartria-demo.exe &        # 127.0.0.1:8731, 기기 light-08은 명령이 늘 실패하게 해 둠. 그림은 -art 폴더, 대기화면 사진은 -photos 폴더
"/c/Program Files (x86)/Microsoft/Edge/Application/msedge.exe" --headless=new --disable-gpu \
  --remote-debugging-port=9333 --remote-allow-origins=* --user-data-dir="$OUT/edge" about:blank &
node experiments/uicheck/ui.mjs 9333 http://127.0.0.1:8731 $OUT
```

`offline.mjs`는 "STOP NOW"가 찍히면 데모 서버를 끄고(`taskkill //IM smartria-demo.exe //F`), "START NOW"가 찍히면 다시 켠다.

끝나면 헤드리스 Edge를 반드시 끈다. 남은 헤드리스 브라우저는 LAN의 Cast 기기에 연결을 붙잡아 Hub 연결을 막은 적이 있다(`docs/research/04-hubcheck-results.md`).

```powershell
Get-CimInstance Win32_Process -Filter "Name='msedge.exe'" | Where-Object { $_.CommandLine -like "*uicheck*" } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }
```

결과(2026-12-06 D1)는 `docs/dashboard.md` 7절.

## 새 배포 때 새로고침(손으로)

화면은 이벤트 스트림의 `hello`에 든 화면 버전이 처음과 다르면 새로고침한다. 데모를 `-ui 아무값`으로 다시 켜면 버전이 바뀐다. 페이지에서 `window.__mark = 1`을 남겨 두고 데모를 같은 버전으로 재시작하면 표시가 남고(다시 붙기만 함), `-ui`를 바꿔 재시작하면 표시가 사라진다(새로 읽음). 2026-12-09 결과는 `docs/dashboard.md` 7절.
