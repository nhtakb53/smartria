# uicheck: 대시보드 화면 확인

`cmd/smartria-demo`(가짜 기기)로 띄운 대시보드를 헤드리스 Edge에서 열고, DevTools 프로토콜로 누른 뒤 결과와 스크린샷을 남긴다. Node 24 내장 `fetch`와 `WebSocket`만 쓴다. 설치할 패키지는 없다.

| 파일 | 확인하는 것 |
|---|---|
| `ui.mjs` | 평면과 방 고르기, 조명 켜기(켜는 중 → 켜짐), 바뀌지 않는 기기(되돌림과 알림), 난방 + 두 번(명령 한 번), 급식 짧게·길게 누르기, 폰(390x844), 유휴, 밤 |
| `offline.mjs` | 틀린 토큰 배너, 서버를 끄면 배너와 버튼 잠금, 다시 켜면 저절로 붙는지 |

## 돌리기(집 PC, Git Bash)

```sh
OUT=/tmp/uicheck; mkdir -p $OUT
go build -o $OUT/smartria-demo.exe ./cmd/smartria-demo
$OUT/smartria-demo.exe &        # 127.0.0.1:8731, 기기 light-08은 명령이 늘 실패하게 해 둠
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
