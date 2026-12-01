#!/usr/bin/env bash
# 로컬 docker(또는 podman)에서 전체 스택을 띄워 DNS → ACME 발급 → HTTPS를 확인한다.
# PC의 DNS나 신뢰 저장소는 건드리지 않는다.
#   ./test-local.sh        띄우고 확인
#   ./test-local.sh down   정리
set -euo pipefail
cd "$(dirname "$0")"

if docker compose version >/dev/null 2>&1; then compose="docker compose"
elif podman compose version >/dev/null 2>&1; then compose="podman compose"
else echo "오류: docker compose 또는 podman compose가 필요합니다." >&2; exit 1
fi

W=.local-test
dc() { (cd $W/out/deploy && $compose -p private-apps-test -f compose.yml -f ../../../compose.local.yml "$@"); }

# 이전 실행의 인증서(acme.json)가 새 CA와 섞이지 않게 볼륨까지 지운다.
[ ! -d $W/out/deploy ] || dc --profile test down -v --remove-orphans
rm -rf $W
[ "${1:-}" != down ] || exit 0

mkdir $W
cp -R setup.sh compose.yml Corefile onboarding $W/
DOMAIN=${DOMAIN:-apps.custom.internal} EDGE_IP=172.30.53.10 DNS1=172.30.53.53 DNS2=172.30.53.53 \
  UPSTREAM_DNS=1.1.1.1 ROOT_PW=local-test-only $W/setup.sh >/dev/null

dc up -d
echo "인증서 발급을 기다리는 중..."
for _ in $(seq 20); do
  if dc --profile test run --rm test 2>/dev/null; then
    printf '\n통과: DNS, 인증서 발급, HTTPS 모두 동작합니다.\n정리: ./test-local.sh down\n'
    exit 0
  fi
  sleep 3
done

echo "실패: 60초 안에 https 접속이 되지 않았습니다. 로그:" >&2
dc logs --tail 30 coredns step-ca traefik >&2
exit 1
