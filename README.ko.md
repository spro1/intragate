# intragate

[English](README.md) | 한국어

**사내망·폐쇄망용 셀프 호스팅 앱 게이트웨이.** 서버 한 대로 사내 앱에 `https://<이름>.<도메인>` 주소를 붙여 준다. 공인 도메인이나 공인 인증서 없이, 직접 운영하는 DNS와 사설 CA로 앱별 도메인과 HTTPS를 제공한다.

- **개발자**는 웹 콘솔이나 명령 한 줄로 앱을 올린다. 이미지, Git 저장소, 압축파일, 이미 떠 있는 `IP:포트` 중 하나를 넣으면 주소와 인증서가 자동으로 붙는다.
- **사용자**는 PC에서 명령 한 줄을 한 번 실행하면 모든 앱 주소를 경고 없이 연다.
- **운영자**는 스크립트 하나로 도메인, CA, 배포 파일, PC 설정 스크립트를 만든다.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/architecture-dark.png">
  <img src="docs/architecture.png" alt="아키텍처: 사용자 PC가 CoreDNS에 이름을 묻고 Traefik에 HTTPS로 접속한다. Traefik은 step-ca에서 앱별 인증서를 받아 호스트 이름에 따라 컨테이너 앱으로 넘기고, 컨테이너 앱은 다른 VM의 서비스로 IP:포트 연결을 넘길 수 있다. 개발자는 웹 콘솔로 배포하고 관리한다. 쿠버네티스는 예정이다." width="100%">
</picture>

1. PC가 `<이름>.<도메인>`을 물으면 CoreDNS가 엣지 IP를 답한다.
2. PC가 Traefik에 HTTPS로 접속한다. Traefik은 step-ca에서 받은 앱별 인증서로 응답하고, 호스트 이름을 보고 앱으로 넘긴다.
3. 앱은 이 서버의 컨테이너이거나, 다른 서버·VM에 떠 있는 서비스로 연결을 넘기는 작은 컨테이너다.
4. 개발자는 웹 콘솔이나 `app` 명령으로 배포한다. 컨테이너에 붙은 라벨을 Traefik이 읽어 주소가 바로 열린다.

파란 실선은 요청이 지나가는 길, 회색 실선은 내부 연결, 점선은 배포와 예정 항목이다.

<sub>그림은 [stack-diagram](https://github.com/caru-ini/stack-diagram)으로 그렸다. 로고는 각 소유자의 상표다(출처: svgl, gilbarbara/logos, CNCF Artwork, Lucide, smallstep).</sub>

| 구성 요소 | 역할 |
|---|---|
| CoreDNS | `*.<도메인>`을 모두 엣지 IP로 답한다. 앱이 늘어도 DNS 작업이 없다 |
| step-ca | 도메인으로 제한된 사설 CA. 앱별 인증서를 ACME로 자동 발급·갱신한다 |
| Traefik | 이름으로 앱을 찾아 넘기고 HTTPS를 처리한다 |
| 웹 콘솔 | 배포, 수정, 로그, 모니터링, 계정 관리. 한국어와 영어를 지원한다. `https://console.<도메인>` |
| `app` 명령 | 콘솔과 같은 일을 하는 명령줄 도구. ssh와 에이전트에서 쓴다 |

DNS와 인증서는 바꿔 끼울 수 있다. 이미 있는 DNS, 기존 ACME 서버, 직접 가진 와일드카드 인증서도 쓸 수 있다.

## 셀프 호스팅 PaaS와 다른 점

Coolify, Dokploy, Dokku 같은 도구는 배포 기능(여러 서버, 롤백, 데이터베이스)이 더 강하지만 도메인과 인증서는 사용자가 준비해야 한다. 이 프로젝트는 사내망에서 그 도구들이 맡기는 부분을 채운다.

- 내부 와일드카드 DNS 존
- 앱별 인증서를 자동으로 발급하는 사설 CA
- 사용자 PC와 앱 컨테이너의 신뢰·DNS 설정
- 이미 다른 곳에서 도는 서비스(`IP:포트`)에 주소와 HTTPS 붙이기

배포 기능은 일부러 작게 두었다. 서버 한 대, Docker Compose, Docker 외의 의존성 없음.

## 빠른 시작

```sh
./setup.sh                                    # 1. 도메인과 IP를 넣고 out/ 생성 (운영자 PC)
scp -r out/deploy <서버>:/opt/deploy           # 2. 서버에 복사
ssh <서버> 'cd /opt/deploy && sudo chown -R 1000:1000 step && sudo docker compose up -d --build'
curl -fsS http://<서버 IP>/onboard/macos | sudo bash   # 3. 각 PC에서 한 번
```

그다음 `https://console.<도메인>`을 열어 앱을 올린다. 필요한 것은 운영자 PC의 `openssl`과 서버의 docker(compose 포함)다. 설치할 때 서버가 compose 파일의 이미지(CoreDNS, Traefik, step-ca, whoami, 콘솔 빌드용 Go와 Docker CLI 이미지)를 받을 수 있어야 한다. 설치한 뒤에는 인터넷이 필요 없고, 폐쇄망에서는 이 이미지들을 둔 사내 레지스트리가 있어야 한다.

## 목차

0. [로컬에서 먼저 확인](#0-로컬에서-먼저-확인)
1. [설정과 생성](#1-설정과-생성-운영자-pc-1회)
2. [배포](#2-배포)
3. [앱 올리기](#3-앱-올리기): [웹 콘솔](#웹-콘솔), [명령줄](#명령줄), [에이전트](#에이전트에게-맡기기), [직접 compose](#직접-compose를-쓸-때)
4. [PC 온보딩](#4-pc-온보딩)
5. [로드맵](#5-로드맵)
6. [보안 참고](#보안-참고)

## 0. 로컬에서 먼저 확인

```sh
./test-local.sh                     # 사설 CA 방식으로 띄우고 확인
TLS_MODE=wildcard ./test-local.sh   # 와일드카드 인증서 방식으로 확인
./test-local.sh down                # 정리
```

docker 또는 podman에서 전체 스택을 띄우고 아래를 확인한다. 호스트 포트를 열지 않고 PC의 DNS와 신뢰 저장소도 건드리지 않는다.

- PC 역할 컨테이너가 우리 DNS만 쓰고 루트 CA만 믿는 상태로 `https://whoami.<도메인>`에 접속한다.
- 앱 역할 컨테이너가 `app.yml` 설정만으로 다른 앱을 HTTPS로 호출한다.
- `app` 명령으로 앱을 배포하고, 중복 이름 거부, 접속 기록, IP 허용 목록, 삭제를 확인한다.
- 웹 콘솔에서 포털, 온보딩 스크립트 내려받기, 배포 3종, 수정, 모니터링, 권한 분리를 확인한다.

끝나면 브라우저로 직접 열어 보는 방법을 출력한다.

## 1. 설정과 생성 (운영자 PC, 1회)

```sh
./setup.sh
```

도메인(기본 `apps.custom.internal`)을 먼저 묻고, 방식과 IP를 받은 뒤 `out/`에 결과를 쓴다. `openssl`만 있으면 된다.

| 선택 | 값 | 동작 |
|---|---|---|
| DNS 방식 | `builtin` (기본) | CoreDNS를 함께 띄우고 와일드카드 존을 응답한다 |
| | `external` | 와일드카드 레코드가 이미 있다고 보고 DNS를 띄우지 않는다 |
| 인증서 방식 | `step-ca` (기본) | 도메인으로 제한된 루트·중간 CA를 새로 만들고 사내 ACME 서버를 띄운다 |
| | `acme` | 기존 ACME 서버(사설 또는 공인)의 URL을 지정한다 |
| | `wildcard` | 가지고 있는 와일드카드 인증서와 키를 등록한다 |

`acme`와 `wildcard`에서 사설 CA가 발급한 인증서를 쓰면 그 루트 CA 인증서 파일을 함께 넣는다. 공인 CA면 비운다.

| 폴더 | 내용 | 가는 곳 |
|---|---|---|
| `out/deploy/` | `.env`, compose 파일, `app.yml`, `app`, 콘솔 소스, CA와 인증서, 온보딩 스크립트 | 서버 |
| `out/onboarding/` | OS별 설치 스크립트 | 사용자 PC |
| `out/offline/` | 루트 키 (`step-ca` 방식만) | 암호화 USB로 옮긴 뒤 삭제 |

`step-ca` 방식의 도메인은 루트 CA에 박힌다. 바꾸려면 `out/`을 지우고 다시 실행한 뒤 모든 PC를 다시 온보딩해야 한다.

자동화할 때는 환경변수로 넘기면 묻지 않는다. 변수 목록은 `setup.sh` 머리말에 있다.

## 2. 배포

`out/deploy/`를 서버에 복사한다(아래 예시는 `/opt/deploy`). 방화벽은 80/443(엣지)을 열고, 내장 DNS 방식이면 53, `step-ca` 방식이면 9000도 연다. 어떤 서비스가 뜰지는 `.env`의 `COMPOSE_FILE`과 `COMPOSE_PROFILES`가 정하므로 명령은 방식과 상관없이 같다.

```sh
# VM1
sudo chown -R 1000:1000 step     # step-ca 방식만: 컨테이너의 실행 계정
docker compose up -d --build     # 반드시 이 폴더에서 실행한다(콘솔이 현재 경로를 쓴다)

# VM2: 내장 DNS 이중화
DNS_BIND=<DNS2 IP> docker compose up -d coredns
```

확인:

```sh
dig @<DNS1> foo.<도메인> +short                         # 엣지 IP가 나와야 한다
curl --cacert ca/root_ca.crt https://whoami.<도메인> --resolve whoami.<도메인>:443:<엣지 IP>
```

공인 ACME에서 연락처가 필요하면 `.env`에 `ACME_EMAIL=`을 추가한다.

전체를 제거할 때는 앱을 먼저 지우고 스택을 내린다. 같은 명령이 콘솔의 "서버에서 전체 제거하기"(관리자)에 나온다. PC 쪽은 4장의 되돌리기 명령으로 지운다.

```sh
for a in apps/*/; do sudo ./app remove "$(basename "$a")"; done
sudo docker compose down -v
```

## 3. 앱 올리기

### 웹 콘솔

스택을 띄우면 `https://console.<도메인>`이 함께 열린다. 초기 관리자 비밀번호는 콘솔이 처음 뜰 때 한 번 로그에 남긴다. 로그인한 뒤 "내 계정"에서 바꾼다.

```sh
docker compose logs console | grep 비밀번호      # 아이디는 admin
```

| 누가 | 할 수 있는 일 |
|---|---|
| 로그인하지 않은 사람 | 앱 이름과 주소 목록 보기. `https://console.<도메인>` 하나만 알려 주면 된다 |
| 관리자 | 사용자 추가·삭제·비밀번호 재설정, 모든 앱(명령줄로 올린 것 포함)의 수정·재시작·삭제·로그 보기 |
| 개발자 | 앱 배포, 자기 앱의 수정·재시작·삭제·로그 보기, 자기 비밀번호 변경. 다른 사람의 앱은 목록만 보인다 |

| 화면 | 내용 |
|---|---|
| 앱 | 배포된 앱의 주소와 상태, 이름 검색, 열기·로그·수정·재시작·삭제. 컨테이너는 떠 있지만 서비스가 답하지 않으면(502, 504) "응답 없음"으로 표시한다 |
| 새 앱 배포 | 주소를 정하고 연결할 대상을 고른다. 이미 쓰는 이름은 입력하는 동안 알려 주고, 배포하는 동안 빌드 출력을 보여 준다 |
| 수정 | 마지막 배포 때 넣은 값이 채워진 배포 화면. 값을 바꿔 배포하면 교체되고, 그대로 배포하면 최신 소스로 다시 배포된다. Git 주소에 넣은 토큰과 올린 압축파일은 저장하지 않으므로 다시 넣는다 |
| 모니터링 | 서버의 디스크 여유·메모리·부하, 앱별 분당 요청(최근 1시간 추이), 누적 요청과 오류 수, 최근 5분 오류율, 평균 응답 시간, 전송량, CPU와 메모리, 죽어서 다시 뜬 횟수, 인증서의 남은 기간. 위험한 값은 빨갛게 표시한다. 10초마다 새로 고친다. 앱 이름을 누르면 상세 화면에서 요청·오류·응답 시간·CPU·메모리의 최근 1시간 추이, 응답 코드별 요청 수, 최근 로그를 본다. 앱을 관리하는 사람에게는 최근 접속 기록(접속자 IP, 주소, 응답 코드, 걸린 시간)과 요청이 많은 IP도 보여 준다. 접속 기록은 프록시 로그에서 읽으며 20MB까지만 보관한다. 트래픽 수치는 프록시가 센 값이라 프록시를 재시작하면 0부터 다시 센다 |
| 사용자 (관리자) | 계정 추가·삭제, 비밀번호 재설정 |
| 내 계정 | 비밀번호 변경 |

배포는 이름을 정하고 네 가지 중 하나를 넣는다.

| 방식 | 넣는 것 | 동작 |
|---|---|---|
| 실행 중인 서비스 | `IP:포트` 또는 `localhost:포트` | 이미 떠 있는 서비스에 주소와 HTTPS만 붙인다. 다른 서버는 IP로, 이 서버에서 도는 서비스는 `localhost`로 넣는다. 그 서비스는 HTTP여야 하고, `127.0.0.1`만이 아니라 모든 주소(`0.0.0.0`)에서 듣고 있어야 한다 |
| Git 저장소 | http(s) 주소와 브랜치 | 서버가 받아서 빌드해 띄운다. 최상위에 Dockerfile이 있어야 한다 |
| 컨테이너 이미지 | 이미지 이름 | 서버가 받아서 띄운다 |
| 압축파일 | zip, tar, tar.gz | 서버에서 빌드해 띄운다. 최상위에 Dockerfile이 있어야 한다 |

주소는 `https://<이름>.<도메인>`이 되고, 이미 쓰는 이름은 거부된다. 내 앱의 이름을 다시 쓰면 새 버전으로 교체된다.

콘솔은 서버의 docker를 직접 다루므로 콘솔 계정은 서버 관리 권한에 준한다. 계정과 앱 소유자 정보는 `console-data/users.json`에 있고, 이 파일을 지우고 콘솔을 재시작하면 관리자 계정이 새로 만들어진다.

### 명령줄

같은 일을 서버의 `app` 명령으로도 한다. 개발자 PC에서는 ssh로 부른다. 명령줄로 올린 앱은 콘솔에 소유자 없이 표시되고 관리자만 콘솔에서 관리할 수 있다.

```sh
ssh <서버> /opt/deploy/app list                                  # 현재 앱과 주소
ssh <서버> /opt/deploy/app deploy myapp registry/myapp:1.0       # 이미지로 배포
git archive HEAD | ssh <서버> /opt/deploy/app deploy myapp -     # 소스(Dockerfile 포함)를 보내 서버에서 빌드
ssh <서버> /opt/deploy/app deploy legacy 10.0.0.21:8080            # 이미 떠 있는 서비스에 주소만 붙임
ssh <서버> /opt/deploy/app deploy myapp registry/myapp:1.1 --replace
ssh <서버> /opt/deploy/app logs myapp
ssh <서버> /opt/deploy/app restart myapp
ssh <서버> /opt/deploy/app stats                                 # 앱별 CPU·메모리
ssh <서버> /opt/deploy/app remove myapp
```

주소는 `https://<이름>.<도메인>`이 된다. 이미 쓰는 이름이면 배포가 거부되고, 본인 앱을 새 버전으로 바꿀 때만 `--replace`를 붙인다. 앱이 듣는 포트가 여러 개면 `--port`, 환경변수는 `-e KEY=값`으로 넘긴다. `--allow 10.0.0.0/8,192.168.1.7`처럼 주면 그 IP 대역에서만 접속되고 나머지는 403을 받는다(웹 콘솔에서는 "접속 제한" 칸). 접속 기록은 `app access <이름>`으로 본다. 시작 직후 죽는 앱은 로그를 보여 주고 이름을 반납한다.

### 에이전트에게 맡기기

앱 저장소의 에이전트 지침 파일(`AGENTS.md` 등)에 아래를 넣으면 에이전트가 목록 확인부터 배포까지 한다. `<서버>`는 실제 ssh 주소로 바꾼다.

```markdown
## 사내 배포
- 배포 명령: `ssh <서버> /opt/deploy/app` (`help`로 사용법 확인)
- 배포 전에 `app list`로 쓰는 이름을 확인하고, 겹치지 않는 이름을 고른다.
- 새 앱: `git archive HEAD | ssh <서버> /opt/deploy/app deploy <이름> - --port <앱 포트>`
- 내가 올린 앱의 새 버전일 때만 `--replace`를 붙인다. 다른 사람의 앱 이름에는 쓰지 않는다.
- 저장소 최상위에 Dockerfile이 있어야 한다. 없으면 먼저 만든다.
- 성공하면 출력된 `https://<이름>.<도메인>` 주소를 사용자에게 알려 준다. 실패하면 출력된 로그를 보고 고친다.
- `app remove`는 사용자가 요청할 때만 실행한다.
```

### 직접 compose를 쓸 때

`app`이 만드는 것과 같은 형태다. `ca`, `whoami`, `console`은 예약된 이름이다.

```yaml
services:
  myapp:
    extends:
      file: /opt/deploy/app.yml
      service: app
    image: myapp:latest
    labels:
      - traefik.enable=true
      - traefik.http.routers.myapp.rule=Host(`myapp.<도메인>`)

networks:
  default:
    name: private-apps
    external: true
```

`app.yml`이 넣어 주는 것:

- **DNS**: 컨테이너가 다른 앱의 도메인을 풀 수 있다.
- **신뢰 설정** (사설 CA일 때): 공인 루트와 사설 루트를 합친 번들을 마운트하고 런타임별 변수를 설정한다.

| 런타임 | 변수 |
|---|---|
| Node | `NODE_EXTRA_CA_CERTS` |
| Python, curl, OpenSSL 기반 | `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE` |
| Java | `JAVA_TOOL_OPTIONS` (truststore 지정. 시작할 때 "Picked up JAVA_TOOL_OPTIONS" 한 줄이 출력된다) |

번들은 `docker compose up` 때 `ca-bundle` 서비스가 `ca/`에 만든다. 공인 루트 목록을 갱신하려면 `docker compose up ca-bundle`을 다시 실행한다.

## 4. PC 온보딩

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

## 5. 로드맵

앱이 어디서 돌든 같은 DNS, 같은 CA, 같은 콘솔로 주소와 HTTPS를 붙이는 것이 목표다.

| 대상 | 상태 | 방식 |
|---|---|---|
| 컨테이너 | 제공 | 이 서버에서 이미지, Git 저장소, 압축파일로 띄운다 |
| VM | 제공 | VM이나 다른 서버에 떠 있는 서비스를 `IP:포트`로 연결한다. HTTP 서비스만 된다 |
| 쿠버네티스 | 예정 | 아래 순서로 진행한다 |

쿠버네티스 단계:

1. 클러스터의 Ingress 외부 IP를 와일드카드 존에 연결하고, cert-manager가 같은 step-ca에서 인증서를 받게 한다. DNS, CA, PC 온보딩은 바뀌지 않는다.
2. `app`과 같은 명령(`list`, `deploy`, `logs`, `restart`, `stats`, `remove`)을 받는 쿠버네티스용 배포 도구를 만든다. 콘솔은 이 명령만 부르므로 그대로 쓴다. 이미지 배포와 서비스 연결부터 지원한다.
3. Git 저장소와 압축파일 배포를 위해 클러스터 안 빌드와 이미지 레지스트리를 붙인다.
4. 콘솔에서 앱마다 배포 대상(이 서버 또는 클러스터)을 고르게 한다.

그 밖에 예정된 것: 모니터링 알림(메신저 웹훅), VM 대상의 HTTPS 서비스 연결, 특정 IP만 골라 막는 차단 목록, 스크립트 메시지의 영어 지원.

## 보안 참고

- **콘솔 계정은 서버 관리 권한에 준한다.** 콘솔은 Docker 소켓으로 서버의 Docker를 다룬다. 그 서버에 배포를 맡겨도 되는 사람에게만 계정을 준다.
- **앱 목록은 내부망에 공개된다.** `https://console.<도메인>`에 닿는 사람은 로그인 없이 앱 이름과 주소를 본다.
- **HTTP 온보딩은 인증이 없다.** `http://<엣지 IP>/onboard/<os>`는 루트 CA를 암호화 없이 준다. 믿을 수 없는 망에서는 `out/onboarding/`의 파일을 직접 전달한다.
- **루트 키는 오프라인에 둔다.** `step-ca` 방식에서는 `out/offline/`을 암호화 저장소로 옮기고 운영자 PC에서 지운다. 루트 CA는 도메인으로 제한돼 있어 다른 이름의 인증서는 발급하지 못한다.
- **접속 기록에는 접속자 IP가 들어 있다.** 프록시의 컨테이너 로그(20MB까지)에 남고, 그 앱을 관리할 수 있는 사람에게만 보인다.
- **IP 허용 목록은 프록시가 실제 접속자 IP를 볼 때만 쓸 수 있다.** 먼저 앱의 최근 접속 기록을 확인한다. 모든 요청이 같은 Docker 내부 주소로 보이면 허용 목록에 기대지 않는다.

## 라이선스

[MIT](LICENSE)
