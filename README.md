# 사설 CA + 자체 DNS 스택

팀이 운영하는 DNS(CoreDNS), 사내 ACME 서버(step-ca), 엣지 프록시(Traefik)로 앱별 도메인과 TLS를 제공한다. 배경과 판단 근거는 [private-ca-self-managed-dns.md](private-ca-self-managed-dns.md)에 있다.

## 0. 로컬에서 먼저 확인

```sh
./test-local.sh        # 띄우고 확인
./test-local.sh down   # 정리
```

docker 또는 podman에서 전체 스택을 띄우고, 우리 DNS만 쓰고 루트 CA만 믿는 컨테이너로 `https://whoami.<도메인>`에 접속해 본다. 호스트 포트를 열지 않고 PC의 DNS와 신뢰 저장소도 건드리지 않는다. 다른 도메인으로 해 보려면 `DOMAIN=apps.example.internal ./test-local.sh`.

## 1. 설정과 CA 생성 (운영자 PC, 1회)

```sh
./setup.sh
```

도메인(기본 `apps.custom.internal`)과 IP를 묻고, 그 도메인으로 제한된 루트 CA와 중간 CA를 만든 뒤 `out/`에 결과를 쓴다. `openssl`만 있으면 된다.

| 폴더 | 내용 | 가는 곳 |
|---|---|---|
| `out/deploy/` | `.env`, `compose.yml`, `Corefile`, step-ca 설정과 중간 CA | VM1, VM2 |
| `out/onboarding/` | OS별 설치 스크립트 | 사용자 PC |
| `out/offline/` | 루트 키 | 암호화 USB로 옮긴 뒤 삭제 |

도메인은 루트 CA에 박힌다. 바꾸려면 `out/`을 지우고 다시 실행한 뒤 모든 PC를 다시 온보딩해야 한다.

자동화할 때는 환경변수로 넘기면 묻지 않는다: `DOMAIN`, `EDGE_IP`, `DNS1`, `DNS2`, `UPSTREAM_DNS`, `ROOT_PW`.

## 2. 배포

`out/deploy/`를 두 VM에 복사한다. 방화벽은 53(DNS), 80/443(엣지), 9000(CA)을 연다.

```sh
# VM1: DNS + CA + 엣지
sudo chown -R 1000:1000 step     # step-ca 컨테이너의 실행 계정
docker compose up -d

# VM2: DNS만
DNS_BIND=<DNS2 IP> docker compose up -d coredns
```

확인:

```sh
dig @<DNS1> foo.<도메인> +short                         # 엣지 IP가 나와야 한다
curl --cacert step/certs/root_ca.crt https://whoami.<도메인> --resolve whoami.<도메인>:443:<엣지 IP>
```

## 3. 앱 올리기

같은 docker 호스트의 컨테이너에 라벨을 붙이면 도메인과 인증서가 자동으로 붙는다. `ca`와 `whoami`는 예약된 이름이다.

```yaml
labels:
  - traefik.enable=true
  - traefik.http.routers.myapp.rule=Host(`myapp.<도메인>`)
```

## 4. PC 온보딩

`out/onboarding/`의 스크립트를 사내 git이나 메신저처럼 이미 신뢰하는 경로로 전달한다. 도메인별 리졸버 등록과 루트 CA 설치를 하고 `https://whoami.<도메인>` 접속으로 확인한다.

| OS | 실행 |
|---|---|
| macOS | `bash install-macos.sh` |
| Linux (systemd-resolved) | `bash install-linux.sh` |
| Windows | 관리자 PowerShell에서 `powershell -ExecutionPolicy Bypass -File install-windows.ps1` |
