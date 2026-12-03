#!/usr/bin/env bash
# 로컬 docker(또는 podman)에서 전체 스택을 띄워 DNS → 인증서 → HTTPS를 확인한다.
# PC의 DNS나 신뢰 저장소는 건드리지 않는다.
#   ./test-local.sh                     사설 CA(step-ca) 방식으로 띄우고 확인
#   TLS_MODE=wildcard ./test-local.sh   와일드카드 인증서 방식으로 확인
#   ./test-local.sh down                정리
set -euo pipefail
cd "$(dirname "$0")"

if docker compose version >/dev/null 2>&1; then compose="docker compose"
elif podman compose version >/dev/null 2>&1; then compose="podman compose"
else echo "오류: docker compose 또는 podman compose가 필요합니다." >&2; exit 1
fi

W=.local-test D=.local-test/out/deploy
dc() { (cd $D && COMPOSE_FILE=$(cat .compose-file) $compose -p intragate-test --profile test "$@"); }

# 이전 실행의 인증서(acme.json)가 새 CA와 섞이지 않게 볼륨까지 지운다.
export DOCKER=${compose%% *} APP_NETWORK=intragate-test APP_URL_PORT=8443
if [ -f $D/.compose-file ]; then
  for a in $D/apps/*/; do [ ! -d "$a" ] || $D/app remove "$(basename "$a")" >/dev/null 2>&1 || true; done
  dc down -v --remove-orphans
fi
rm -rf $W
[ "${1:-}" != down ] || exit 0

mkdir $W
cp -R setup.sh compose*.yml Corefile onboarding app console images $W/
export DOMAIN=${DOMAIN:-apps.custom.internal} TLS_MODE=${TLS_MODE:-step-ca} DNS_MODE=builtin
export EDGE_IP=172.30.53.10 DNS1=172.30.53.53 DNS2=172.30.53.53 UPSTREAM_DNS=1.1.1.1 ROOT_PW=local-test-only
local_files=compose.local.yml

case $TLS_MODE in
  step-ca)
    local_files+=:compose.local.step-ca.yml ;;
  wildcard) # 일회용 CA로 와일드카드 인증서를 만들어 등록한다.
    wc=$PWD/$W/wildcard; mkdir "$wc"
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj "/CN=local test CA" \
      -keyout "$wc/ca.key" -out "$wc/ca.crt" 2>/dev/null
    printf 'subjectAltName=DNS:*.%s\n' "$DOMAIN" > "$wc/ext"
    openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=*.$DOMAIN" \
        -keyout "$wc/wildcard.key" 2>/dev/null |
      openssl x509 -req -CA "$wc/ca.crt" -CAkey "$wc/ca.key" -set_serial 1 -days 1 \
        -extfile "$wc/ext" -out "$wc/wildcard.crt" 2>/dev/null
    export WILDCARD_CERT=$wc/wildcard.crt WILDCARD_KEY=$wc/wildcard.key CA_CERT=$wc/ca.crt ;;
  *) echo "오류: 로컬 테스트는 TLS_MODE=step-ca, wildcard만 지원합니다." >&2; exit 1 ;;
esac
$W/setup.sh >/dev/null </dev/null

cp compose.local.yml $D/
# 이 PC의 브라우저용 응답: 같은 존을 5300 포트에서는 127.0.0.1로 답한다.
cat >> $D/Corefile <<'EOF'

{$DOMAIN}:5300 {
    template IN A {
        answer "{{ .Name }} 60 IN A 127.0.0.1"
    }
    template IN AAAA {
        rcode NOERROR
    }
}
EOF
cat > $D/compose.local.step-ca.yml <<'EOF'
services:
  step-ca:
    ports: !reset []
    user: "0" # 바인드 마운트 소유권 문제를 피한다. 로컬 테스트 전용.
EOF
echo "$(sed -n 's/^COMPOSE_FILE=//p' $D/.env):$local_files" > $D/.compose-file

dc up -d --build coredns traefik whoami console
[ "$TLS_MODE" != step-ca ] || dc up -d step-ca
dc run --rm ca-bundle >/dev/null
echo "확인 중 ($TLS_MODE)..."
for _ in $(seq 20); do
  if dc run --rm test 2>/dev/null && dc run --rm apptest 2>/dev/null; then
    stack_ok=1; break
  fi
  sleep 3
done
if [ -z "${stack_ok:-}" ]; then
  echo "실패: 60초 안에 https 접속이 되지 않았습니다. 로그:" >&2
  dc logs --tail 30 >&2
  exit 1
fi

# 배포 도구: 이미지 배포, tar 빌드 배포, 이름 중복 거부, 목록, 삭제.
reach() { dc run --rm test -fsS --max-time 10 -o /dev/null -w "PC → $1: %{http_code}\n" --cacert /root_ca.crt "https://$1.$DOMAIN" 2>/dev/null; }
fail() { echo "실패: $*" >&2; exit 1; }
$D/app deploy hello traefik/whoami:v1.12 2>/dev/null
printf 'FROM traefik/whoami:v1.12\n' > $W/Dockerfile
tar -cf - -C $W Dockerfile | $D/app deploy built - -e 'GREETING=it'"'"'s $HOME' 2>/dev/null
$D/app deploy ext 172.30.53.20:80 2>/dev/null
! $D/app deploy hello traefik/whoami:v1.12 2>/dev/null || fail "중복 이름이 거부되지 않았습니다."
! $D/app deploy whoami traefik/whoami:v1.12 2>/dev/null || fail "예약된 이름이 거부되지 않았습니다."
$D/app list
for a in hello built ext; do
  for _ in $(seq 20); do reach $a && continue 2; sleep 3; done
  fail "$a 앱에 접속되지 않습니다."
done
$D/app access built | grep -q '"GET / ' || fail "접속 기록에 앱 요청이 나오지 않습니다."
$D/app deploy built traefik/whoami:v1.12 --replace --allow 192.0.2.0/24 2>/dev/null
for _ in $(seq 10); do [ "$(dc run --rm test -s -o /dev/null -w '%{http_code}' --cacert /root_ca.crt "https://built.$DOMAIN" 2>/dev/null)" = 403 ] && blocked=1 && break; sleep 2; done
[ -n "${blocked:-}" ] || fail "허용 목록 밖의 IP가 막히지 않습니다."
$D/app deploy built traefik/whoami:v1.12 --replace --allow 172.30.53.0/24 2>/dev/null
for _ in $(seq 10); do reach built && allowed=1 && break; sleep 2; done
[ -n "${allowed:-}" ] || fail "허용 목록 안의 IP가 접속되지 않습니다."
$D/app stats | grep -q '^built' || fail "stats에 실행 중인 앱이 나오지 않습니다."
$D/app restart built 2>/dev/null
$D/app remove hello
! $D/app list | grep -q '^hello' || fail "삭제한 앱이 목록에 남아 있습니다."

# 웹 콘솔: 로그인 → 이미지 배포 → zip 업로드 배포 → 다른 사용자가 남의 앱을 못 건드리는지.
pw=$(dc logs console 2>/dev/null | sed -n 's/.*비밀번호: \([0-9a-f]*\).*/\1/p' | head -1)
[ -n "$pw" ] || fail "콘솔 로그에서 초기 관리자 비밀번호를 찾지 못했습니다."
printf 'FROM traefik/whoami:v1.12\n' > $D/Dockerfile
(cd $D && rm -rf webzip && mkdir webzip && cp Dockerfile webzip/ && zip -qr web.zip webzip && rm -rf webzip Dockerfile)
web() { dc run --rm -v "$PWD/$D/web.zip:/web.zip:ro" --entrypoint sh test -c "$1" 2>/dev/null; }
web "
  set -e
  c='curl -sS --max-time 120 --cacert /root_ca.crt -b /tmp/j -c /tmp/j -H Accept-Language:ko'
  u=https://console.$DOMAIN
  for i in \$(seq 20); do \$c -o /dev/null \$u/login && break; sleep 3; done
  \$c \$u/ | grep -q 'https://built.$DOMAIN' || { echo '로그인 없이 보는 앱 목록에 앱이 없음'; exit 1; }
  curl -fsS --max-time 10 http://172.30.53.10/onboard/macos | grep -q \"DOMAIN='$DOMAIN'\" || { echo 'http로 온보딩 스크립트를 받지 못함'; exit 1; }
  [ \$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 -H 'Host: whoami.$DOMAIN' http://172.30.53.10/) = 301 ] || { echo 'http가 https로 넘어가지 않음'; exit 1; }
  \$c -o /dev/null -d user=admin -d password=$pw \$u/login
  \$c -F name=webimg -F kind=image -F image=traefik/whoami:v1.12 \$u/deploy | grep -q '배포했습니다' || { echo '이미지 배포 실패'; exit 1; }
  \$c -F name=webzip -F kind=upload -F file=@/web.zip \$u/deploy | grep -q '배포했습니다' || { echo 'zip 배포 실패'; exit 1; }
  \$c -F name=webext -F kind=proxy -F target=172.30.53.20:80 \$u/deploy | grep -q '배포했습니다' || { echo 'IP:포트 연결 실패'; exit 1; }
  for p in /new /monitor /monitor/webimg /monitor/webext /account /apps/webimg/logs; do
    [ \$(\$c -o /dev/null -w '%{http_code}' \$u\$p) = 200 ] || { echo \"\$p 화면이 열리지 않음\"; exit 1; }
  done
  \$c \$u/monitor > /tmp/m
  for w in MiB '서버 디스크 여유' '서버 메모리 사용' '일 남음'; do
    grep -q \"\$w\" /tmp/m || { echo \"모니터링에 '\$w' 가 나오지 않음\"; exit 1; }
  done
  \$c -X POST \$u/apps/webimg/restart | grep -q '재시작했습니다' || { echo '재시작 실패'; exit 1; }
  \$c -o /dev/null https://webimg.$DOMAIN/hello-access
  \$c \$u/monitor/webimg | grep -q '/hello-access' || { echo '상세 화면에 접속 기록이 없음'; exit 1; }
  \$c -F name=webimg -F kind=image -F image=traefik/whoami:v1.12 -F allow=nope \$u/deploy | grep -q 'CIDR 형식' || { echo '잘못된 허용 대역이 거부되지 않음'; exit 1; }
  \$c \$u/apps/webext/edit | grep -q 'value=\"172.30.53.20:80\"' || { echo '수정 화면에 이전 값이 없음'; exit 1; }
  curl -sS --cacert /root_ca.crt \$u/login | grep -q 'Log in' || { echo '영어 화면이 나오지 않음'; exit 1; }
  \$c \$u/apps/built/edit | grep -q 'built 수정' || { echo '관리자가 명령줄로 올린 앱을 관리하지 못함'; exit 1; }
  \$c -F name=dead -F kind=proxy -F target=172.30.53.20:9 \$u/deploy >/dev/null
  \$c \$u/ | grep -q '응답 없음' || { echo '답하지 않는 서비스가 표시되지 않음'; exit 1; }
  \$c -o /dev/null -d user=dev1 -d password=first-password \$u/users
  \$c -d password=dev1-password \$u/users/dev1/password | grep -q '비밀번호를 바꿨습니다' || { echo '비밀번호 재설정 실패'; exit 1; }
  \$c -o /dev/null -X POST \$u/logout
  \$c -o /dev/null -d user=dev1 -d password=dev1-password \$u/login
  \$c -F name=webimg -F kind=image -F image=traefik/whoami:v1.12 \$u/deploy | grep -q '다른 사용자의 앱' || { echo '남의 앱 교체가 막히지 않음'; exit 1; }
  [ \$(\$c -o /dev/null -w '%{http_code}' -X POST \$u/apps/webimg/remove) = 403 ] || { echo '남의 앱 삭제가 막히지 않음'; exit 1; }
  [ \$(\$c -o /dev/null -w '%{http_code}' \$u/users) = 403 ] || { echo '개발자가 사용자 관리에 접근됨'; exit 1; }
  echo '콘솔: 포털, 온보딩 내려받기, 로그인, 배포 3종, 수정, 응답 없음 표시, 모니터링, 재시작, 비밀번호 재설정, 권한 분리 확인'
" || fail "웹 콘솔 확인 실패"
for a in webimg webzip webext; do
  for _ in $(seq 20); do reach $a && continue 2; sleep 3; done
  fail "$a 앱에 접속되지 않습니다."
done

printf '\n통과: DNS, 인증서, HTTPS, 앱 간 호출, 배포 도구, 웹 콘솔 모두 동작합니다.\n정리: ./test-local.sh down\n'
cat <<EOF

브라우저로 직접 보려면:
  1. sudo sh -c 'mkdir -p /etc/resolver && printf "nameserver 127.0.0.1\nport 5300\n" > /etc/resolver/$DOMAIN'
     (macOS 전용. *.$DOMAIN 을 이 PC의 테스트 스택으로 보낸다. 한 번만 하면 된다.)
  2. https://console.$DOMAIN:8443 을 열고 인증서 경고를 넘긴다(테스트용 CA라 PC가 믿지 않는다).
  3. 아이디 admin, 비밀번호 $pw

로컬 테스트에서만 주소에 :8443 이 붙는다. 실제 서버는 443을 쓰므로 붙지 않는다.
다 쓴 뒤: ./test-local.sh down && sudo rm /etc/resolver/$DOMAIN
EOF
exit 0

