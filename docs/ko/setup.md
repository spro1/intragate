# 설치

[← README](../../README.ko.md) · [설치](setup.md) · [앱 올리기](apps.md) · [PC 온보딩](onboarding.md) · [English](../setup.md)

## 로컬에서 먼저 확인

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

## 설정과 생성 (운영자 PC, 1회)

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

## 배포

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

전체를 제거할 때는 앱을 먼저 지우고 스택을 내린다. 같은 명령이 콘솔의 "서버에서 전체 제거하기"(관리자)에 나온다. PC 쪽은 [PC 온보딩](onboarding.md)의 되돌리기 명령으로 지운다.

```sh
for a in apps/*/; do sudo ./app remove "$(basename "$a")"; done
sudo docker compose down -v
```
