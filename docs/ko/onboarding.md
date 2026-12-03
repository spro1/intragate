# PC 온보딩

[← README](../../README.ko.md) · [설치](setup.md) · [앱 올리기](apps.md) · [PC 온보딩](onboarding.md) · [English](../onboarding.md)

서버를 띄운 뒤에는 PC에서 명령 한 줄로 끝난다. 같은 명령이 콘솔의 "처음 쓰는 PC 설정하기"에도 나온다.

| OS | 실행 |
|---|---|
| macOS | `curl -fsS http://<엣지 IP>/onboard/macos \| sudo bash` |
| Linux (systemd-resolved) | `curl -fsS http://<엣지 IP>/onboard/linux \| sudo bash` |
| Windows | 관리자 PowerShell에서 `irm http://<엣지 IP>/onboard/windows \| iex` |

되돌릴 때는 같은 명령 끝에 `-s uninstall`을 붙인다(Windows는 앞에 `$Uninstall = $true;`). 파일로 받았으면 `bash install-macos.sh uninstall`이다. DNS 설정과 루트 인증서를 지운다.

이 경로는 암호화되지 않은 HTTP로 루트 CA를 받는다. 내부망을 믿을 수 없으면 아래처럼 `out/onboarding/`의 파일을 사내 git이나 메신저처럼 이미 신뢰하는 경로로 전달한다.

스크립트는 도메인별 리졸버 등록(내장 DNS일 때), 루트 CA 설치와 Firefox 정책 설정(사설 CA일 때)을 하고 `https://whoami.<도메인>` 접속으로 확인한다. 외부 DNS에 공인 인증서를 쓰면 온보딩이 필요 없어 폴더가 생기지 않는다.

| OS | 실행 |
|---|---|
| macOS | `bash install-macos.sh` |
| Linux (systemd-resolved) | `bash install-linux.sh` |
| Windows | 관리자 PowerShell에서 `powershell -ExecutionPolicy Bypass -File install-windows.ps1` |
