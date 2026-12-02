# 사설 CA + 자체 DNS 스택

팀이 운영하는 DNS(CoreDNS), 사내 ACME 서버(step-ca), 엣지 프록시(Traefik)로 앱별 도메인과 TLS를 제공한다. 배경과 판단 근거는 [private-ca-self-managed-dns.md](private-ca-self-managed-dns.md)에 있다.

## 0. 로컬에서 먼저 확인

```sh
./test-local.sh                     # 사설 CA 방식으로 띄우고 확인
TLS_MODE=wildcard ./test-local.sh   # 와일드카드 인증서 방식으로 확인
./test-local.sh down                # 정리
```

docker 또는 podman에서 전체 스택을 띄우고 두 가지를 확인한다. 호스트 포트를 열지 않고 PC의 DNS와 신뢰 저장소도 건드리지 않는다.

- PC 역할 컨테이너가 우리 DNS만 쓰고 루트 CA만 믿는 상태로 `https://whoami.<도메인>`에 접속한다.
- 앱 역할 컨테이너가 `app.yml` 설정만으로 다른 앱을 HTTPS로 호출한다.
- `app` 명령으로 앱을 배포하고, 중복 이름 거부와 삭제를 확인한다.
- 웹 콘솔에 로그인해 이미지와 zip으로 배포하고, 다른 사용자가 남의 앱을 건드리지 못하는지 확인한다.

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
| `out/deploy/` | `.env`, compose 파일, `app.yml`, `app`, 콘솔 소스, CA와 인증서 | 서버 |
| `out/onboarding/` | OS별 설치 스크립트 | 사용자 PC |
| `out/offline/` | 루트 키 (`step-ca` 방식만) | 암호화 USB로 옮긴 뒤 삭제 |

`step-ca` 방식의 도메인은 루트 CA에 박힌다. 바꾸려면 `out/`을 지우고 다시 실행한 뒤 모든 PC를 다시 온보딩해야 한다.

자동화할 때는 환경변수로 넘기면 묻지 않는다. 변수 목록은 `setup.sh` 머리말에 있다.

## 2. 배포

`out/deploy/`를 서버에 복사한다(아래 예시는 `/opt/deploy`). 방화벽은 53(DNS), 80/443(엣지), 9000(CA)을 연다. 어떤 서비스가 뜰지는 `.env`의 `COMPOSE_FILE`과 `COMPOSE_PROFILES`가 정하므로 명령은 방식과 상관없이 같다.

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

## 3. 앱 올리기

### 웹 콘솔

스택을 띄우면 `https://console.<도메인>`이 함께 열린다. 초기 관리자 비밀번호는 콘솔이 처음 뜰 때 한 번 로그에 남긴다. 로그인한 뒤 "내 계정"에서 바꾼다.

```sh
docker compose logs console | grep 비밀번호      # 아이디는 admin
```

| 누가 | 할 수 있는 일 |
|---|---|
| 관리자 | 사용자 추가·삭제, 모든 앱의 교체·삭제·로그 보기 |
| 개발자 | 앱 배포, 자기 앱의 교체·삭제·로그 보기. 다른 사람의 앱은 목록만 보인다 |

배포는 이름을 정하고 세 가지 중 하나를 넣는다: 소스 압축파일(zip, tar, tar.gz), Git 저장소 주소(http/https), 컨테이너 이미지. 소스에는 최상위에 Dockerfile이 있어야 한다. 주소는 `https://<이름>.<도메인>`이 되고, 이미 쓰는 이름은 거부된다. 내 앱의 이름을 다시 쓰면 새 버전으로 교체된다.

콘솔은 서버의 docker를 직접 다루므로 콘솔 계정은 서버 관리 권한에 준한다. 계정과 앱 소유자 정보는 `console-data/users.json`에 있고, 이 파일을 지우고 콘솔을 재시작하면 관리자 계정이 새로 만들어진다.

### 명령줄

같은 일을 서버의 `app` 명령으로도 한다. 개발자 PC에서는 ssh로 부른다. 명령줄로 올린 앱은 콘솔에 소유자 없이 표시되고 콘솔에서는 관리할 수 없다.

```sh
ssh <서버> /opt/deploy/app list                                  # 현재 앱과 주소
ssh <서버> /opt/deploy/app deploy myapp registry/myapp:1.0       # 이미지로 배포
git archive HEAD | ssh <서버> /opt/deploy/app deploy myapp -     # 소스(Dockerfile 포함)를 보내 서버에서 빌드
ssh <서버> /opt/deploy/app deploy myapp registry/myapp:1.1 --replace
ssh <서버> /opt/deploy/app logs myapp
ssh <서버> /opt/deploy/app remove myapp
```

주소는 `https://<이름>.<도메인>`이 된다. 이미 쓰는 이름이면 배포가 거부되고, 본인 앱을 새 버전으로 바꿀 때만 `--replace`를 붙인다. 앱이 듣는 포트가 여러 개면 `--port`, 환경변수는 `-e KEY=값`으로 넘긴다. 시작 직후 죽는 앱은 로그를 보여 주고 이름을 반납한다.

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

`out/onboarding/`의 스크립트를 사내 git이나 메신저처럼 이미 신뢰하는 경로로 전달한다. 도메인별 리졸버 등록(내장 DNS일 때), 루트 CA 설치와 Firefox 정책 설정(사설 CA일 때)을 하고 `https://whoami.<도메인>` 접속으로 확인한다. 외부 DNS에 공인 인증서를 쓰면 온보딩이 필요 없어 폴더가 생기지 않는다.

| OS | 실행 |
|---|---|
| macOS | `bash install-macos.sh` |
| Linux (systemd-resolved) | `bash install-linux.sh` |
| Windows | 관리자 PowerShell에서 `powershell -ExecutionPolicy Bypass -File install-windows.ps1` |
