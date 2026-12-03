<div align="center">

# intragate

**사내망·폐쇄망용 셀프 호스팅 앱 게이트웨이.**<br>
서버 한 대로 내부 DNS, 사설 CA, 앱별 자동 HTTPS를 제공한다.

[![CI](https://github.com/spro1/intragate/actions/workflows/ci.yml/badge.svg)](https://github.com/spro1/intragate/actions/workflows/ci.yml)
![License: MIT](https://img.shields.io/badge/license-MIT-blue)
![Runs on Docker Compose](https://img.shields.io/badge/runs%20on-Docker%20Compose-2496ED)
![Console: English and Korean](https://img.shields.io/badge/console-English%20%7C%20한국어-6f42c1)

[English](README.md) · 한국어 · [웹사이트](https://spro1.github.io/intragate/)

[빠른 시작](#빠른-시작) · [동작 방식](#동작-방식) · [문서](#문서) · [로드맵](#로드맵)

</div>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/architecture-dark.png">
  <img src="docs/architecture.png" alt="아키텍처: 사용자 PC가 CoreDNS에 이름을 묻고 Traefik에 HTTPS로 접속한다. Traefik은 step-ca에서 앱별 인증서를 받아 호스트 이름에 따라 컨테이너 앱으로 넘기고, 컨테이너 앱은 다른 VM의 서비스로 IP:포트 연결을 넘길 수 있다. 개발자는 웹 콘솔로 배포하고 관리한다. 쿠버네티스는 예정이다." width="100%">
</picture>

## 왜 만들었나

사내망이나 폐쇄망에는 공인 도메인이 없고 Let's Encrypt도 쓸 수 없다. 그래서 앱 주소는 `http://10.0.0.21:8080`이 되고, 자체 서명 인증서마다 브라우저가 경고를 띄운다.

intragate는 직접 운영하는 DNS 존과 인증 기관으로 앱마다 `https://wiki.apps.example.internal` 같은 주소와 브라우저가 믿는 인증서를 붙여 준다. 설치한 뒤에는 인터넷이 필요 없다.

## 기능

**개발자**

- 웹 콘솔이나 명령 한 줄로 배포한다. 컨테이너 이미지, Git 저장소, 소스 압축파일, 이미 떠 있는 서비스의 `IP:포트` 중 하나를 넣는다
- 배포가 끝나면 주소와 인증서가 바로 준비된다
- 수정과 재배포, 재시작, 로그 보기, IP 대역으로 접속 제한

**사용자**

- PC마다 명령 한 줄을 한 번 실행하면 DNS와 인증서 신뢰가 설정된다(macOS, Linux, Windows)
- 로그인 없이 보는 페이지에 모든 앱과 주소가 나온다

**운영자**

- 스크립트 하나로 CA, 배포 파일, PC 설정 스크립트를 만든다
- 앱별 모니터링: 요청 수, 오류율, 응답 시간, CPU, 메모리, 재시작 횟수, 인증서 만료, 접속자 IP가 있는 최근 접속 기록
- 바꿔 끼울 수 있는 구성: 이미 있는 DNS, 기존 ACME 서버, 직접 가진 와일드카드 인증서를 대신 쓸 수 있다
- 관리자와 개발자 권한이 나뉜 계정, 한국어와 영어 콘솔

<p align="center">
  <img src="docs/console-home.png" alt="콘솔의 공개 앱 목록(영어): 앱마다 주소와 실행 중·응답 없음 상태, 새 PC 설정 안내" width="100%">
  <img src="docs/console.png" alt="콘솔의 앱 상세 화면(영어): 분당 요청, 오류율, 응답 시간, CPU, 메모리, 인증서 만료와 최근 1시간 추이 그래프" width="100%">
</p>

## 빠른 시작

```sh
./setup.sh                                    # 1. 도메인과 IP를 넣고 out/ 생성 (운영자 PC)
scp -r out/deploy <서버>:/opt/deploy           # 2. 서버에 복사
ssh <서버> 'cd /opt/deploy && sudo chown -R 1000:1000 step && sudo docker compose up -d --build'
curl -fsS http://<서버 IP>/onboard/macos | sudo bash   # 3. 각 PC에서 한 번
```

그다음 `https://console.<도메인>`을 열어 앱을 올린다.

**필요한 것:** 운영자 PC의 `openssl`, 서버의 Docker(Compose 포함). 설치할 때 서버가 compose 파일의 이미지를 받을 수 있어야 하므로, 폐쇄망에서는 사내 레지스트리가 필요하다.

서버 없이 먼저 써 보려면 `./test-local.sh`를 실행한다. 로컬 컨테이너로 전체 스택을 띄우고 끝까지 확인한다. 자세한 내용은 [설치](docs/ko/setup.md)에 있다.

## 동작 방식

1. PC가 `<이름>.<도메인>`을 물으면 CoreDNS가 엣지 IP를 답한다.
2. PC가 Traefik에 HTTPS로 접속한다. Traefik은 step-ca에서 받은 앱별 인증서로 응답하고, 호스트 이름을 보고 앱으로 넘긴다.
3. 앱은 이 서버의 컨테이너이거나, 다른 서버·VM에 떠 있는 서비스로 연결을 넘기는 작은 컨테이너다.
4. 개발자는 웹 콘솔이나 `app` 명령으로 배포한다. 컨테이너에 붙은 라벨을 Traefik이 읽어 주소가 바로 열린다.

| 구성 요소 | 역할 |
|---|---|
| [CoreDNS](https://coredns.io) | `*.<도메인>`을 모두 엣지 IP로 답한다. 앱이 늘어도 DNS 작업이 없다 |
| [step-ca](https://smallstep.com/docs/step-ca/) | 도메인으로 제한된 사설 CA. 앱별 인증서를 ACME로 자동 발급·갱신한다 |
| [Traefik](https://traefik.io/traefik/) | 이름으로 앱을 찾아 넘기고 HTTPS를 처리한다 |
| 웹 콘솔 | 배포, 수정, 로그, 모니터링, 계정 관리. 의존성 없는 Go 프로그램 하나다 |
| `app` 명령 | 콘솔과 같은 일을 하는 명령줄 도구. ssh와 에이전트에서 쓴다 |

## 다른 도구와 비교

Coolify, Dokploy, Dokku 같은 셀프 호스팅 PaaS는 배포 기능이 더 강하지만 도메인과 인증서는 사용자가 준비해야 한다. intragate는 사내망에서 그 도구들이 맡기는 부분을 채우고, 배포 기능은 일부러 작게 두었다.

| | intragate | 일반적인 셀프 호스팅 PaaS |
|---|---|---|
| 내부 와일드카드 DNS 존 | 내장 | 직접 준비 |
| 앱별 인증서를 자동 발급하는 사설 CA | 내장 | 인증서를 손으로 올림 |
| 사용자 PC의 DNS·신뢰 설정 | PC마다 명령 한 줄 | 다루지 않음 |
| 다른 곳에서 도는 서비스에 주소와 HTTPS 붙이기 | `IP:포트` | 도구마다 다름 |
| 여러 서버, 롤백, 데이터베이스 관리 | 없음 | 있음 |

## 문서

| 안내서 | 내용 |
|---|---|
| [설치](docs/ko/setup.md) | 로컬에서 써 보기, 설정 선택(DNS와 인증서 방식), 스택 배포, 제거 |
| [앱 올리기](docs/ko/apps.md) | 웹 콘솔, `app` 명령과 옵션, 에이전트, 직접 compose |
| [PC 온보딩](docs/ko/onboarding.md) | OS별 설치와 되돌리기 명령 |

## 로드맵

| 대상 | 상태 | 방식 |
|---|---|---|
| 컨테이너 | 제공 | 이 서버에서 이미지, Git 저장소, 압축파일로 띄운다 |
| VM | 제공 | VM이나 다른 서버의 서비스를 `IP:포트`로 연결한다(HTTP 서비스) |
| 쿠버네티스 | 예정 | 같은 DNS, CA, 콘솔을 쓰고 cert-manager가 같은 step-ca에서 인증서를 받는다 |

<details>
<summary>쿠버네티스 단계와 그 밖의 예정 항목</summary>

1. 클러스터의 Ingress 외부 IP를 와일드카드 존에 연결하고, cert-manager가 같은 step-ca에서 인증서를 받게 한다. DNS, CA, PC 온보딩은 바뀌지 않는다.
2. `app`과 같은 명령(`list`, `deploy`, `logs`, `restart`, `stats`, `remove`)을 받는 쿠버네티스용 배포 도구를 만든다. 콘솔은 이 명령만 부르므로 그대로 쓴다.
3. Git 저장소와 압축파일 배포를 위해 클러스터 안 빌드와 이미지 레지스트리를 붙인다.
4. 콘솔에서 앱마다 배포 대상(이 서버 또는 클러스터)을 고르게 한다.

그 밖에 예정된 것: 모니터링 알림(메신저 웹훅), VM 대상의 HTTPS 서비스 연결, 특정 IP만 골라 막는 차단 목록, 스크립트 메시지의 영어 지원.

</details>

## 보안 참고

- **콘솔 계정은 서버 관리 권한에 준한다.** 콘솔은 Docker 소켓으로 서버의 Docker를 다룬다. 그 서버에 배포를 맡겨도 되는 사람에게만 계정을 준다.
- **앱 목록은 내부망에 공개된다.** `https://console.<도메인>`에 닿는 사람은 로그인 없이 앱 이름과 주소를 본다.
- **HTTP 온보딩은 인증이 없다.** `http://<엣지 IP>/onboard/<os>`는 루트 CA를 암호화 없이 준다. 믿을 수 없는 망에서는 `out/onboarding/`의 파일을 직접 전달한다.
- **루트 키는 오프라인에 둔다.** `step-ca` 방식에서는 `out/offline/`을 암호화 저장소로 옮기고 운영자 PC에서 지운다. 루트 CA는 도메인으로 제한돼 있어 다른 이름의 인증서는 발급하지 못한다.
- **접속 기록에는 접속자 IP가 들어 있다.** 프록시의 컨테이너 로그(20MB까지)에 남고, 그 앱을 관리할 수 있는 사람에게만 보인다.
- **IP 허용 목록은 프록시가 실제 접속자 IP를 볼 때만 쓸 수 있다.** 먼저 앱의 최근 접속 기록을 확인한다. 모든 요청이 같은 Docker 내부 주소로 보이면 허용 목록에 기대지 않는다.

## 기여

이슈와 PR을 환영한다. [CONTRIBUTING.md](CONTRIBUTING.md)를 보고, 보안 문제는 [SECURITY.md](SECURITY.md)대로 비공개로 알린다.

## 라이선스

[MIT](LICENSE). 스택이 쓰는 외부 소프트웨어는 각자의 라이선스를 따른다: CoreDNS, step-ca, whoami, Docker(Apache-2.0), Traefik(MIT). `ghcr.io/spro1/intragate-step-ca` 이미지는 step-ca와 의존성을 함께 재배포하며, 라이선스 전문은 이미지 안 `/usr/share/licenses/step-ca`에 있다.

<sub>그림은 [stack-diagram](https://github.com/caru-ini/stack-diagram)으로 그렸다. 로고는 각 소유자의 상표다(출처: svgl, gilbarbara/logos, CNCF Artwork, Lucide, smallstep).</sub>
