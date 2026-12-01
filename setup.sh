#!/usr/bin/env bash
# 운영자 PC에서 1회 실행: 도메인 입력 → .env → CA 생성 → 배포/온보딩 파일 생성.
# 환경변수(DOMAIN, EDGE_IP, DNS1, DNS2, UPSTREAM_DNS, ROOT_PW)가 있으면 묻지 않는다.
set -euo pipefail
cd "$(dirname "$0")"
umask 077

die() { echo "오류: $*" >&2; exit 1; }

command -v openssl >/dev/null || die "openssl이 필요합니다."
# 도메인이 루트 CA의 Name Constraints에 박히므로 덮어쓰지 않는다.
[ ! -e out ] || die "out/ 이 이미 있습니다. 도메인을 바꾸려면 out/ 을 지우고 다시 실행하세요. 루트 CA가 새로 만들어지므로 모든 PC를 다시 온보딩해야 합니다."

asked=
ask() { # ask 변수명 기본값 설명
  [ -z "${!1:-}" ] || return 0
  local v
  read -rp "$3${2:+ [$2]}: " v
  printf -v "$1" '%s' "${v:-$2}"
  asked=1
}

# 1. 도메인을 가장 먼저 정한다.
ask DOMAIN apps.custom.internal "앱 도메인 존"
[[ $DOMAIN =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$ ]] || die "도메인 형식이 잘못됐습니다: $DOMAIN"
case ${DOMAIN##*.} in
  local|dev|app) die ".${DOMAIN##*.} 은 쓸 수 없습니다(mDNS 또는 실제 TLD와 충돌)." ;;
esac

ask EDGE_IP "" "엣지 프록시 IP (VM1)"
ask DNS1 "$EDGE_IP" "DNS 서버 1 IP (VM1)"
ask DNS2 "" "DNS 서버 2 IP (VM2)"
ask UPSTREAM_DNS "" "회사 DNS IP (나머지 이름을 넘길 곳)"
for v in EDGE_IP DNS1 DNS2 UPSTREAM_DNS; do
  [[ ${!v} =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || die "$v 가 IPv4 주소가 아닙니다: ${!v}"
done

if [ -z "${ROOT_PW:-}" ]; then
  read -rsp "루트 CA 키 암호 (8자 이상): " ROOT_PW; echo
  read -rsp "한 번 더: " pw2; echo
  [ "$ROOT_PW" = "$pw2" ] || die "암호가 서로 다릅니다."
  asked=1
fi
[ ${#ROOT_PW} -ge 8 ] || die "암호는 8자 이상이어야 합니다."
export ROOT_PW

if [ -n "$asked" ]; then
  printf '\n  DOMAIN=%s\n  EDGE_IP=%s\n  DNS1=%s\n  DNS2=%s\n  UPSTREAM_DNS=%s\n\n' \
    "$DOMAIN" "$EDGE_IP" "$DNS1" "$DNS2" "$UPSTREAM_DNS"
  read -rp "이 값으로 CA를 만듭니다. 도메인은 나중에 바꿀 수 없습니다. 계속할까요? [y/N]: " ok
  [ "$ok" = y ] || die "취소했습니다."
fi

# 2. .env
D=out/deploy S=out/deploy/step
mkdir -p out/offline out/onboarding $S/certs $S/secrets $S/config $S/db
printf 'DOMAIN=%s\nEDGE_IP=%s\nDNS1=%s\nDNS2=%s\nUPSTREAM_DNS=%s\n' \
  "$DOMAIN" "$EDGE_IP" "$DNS1" "$DNS2" "$UPSTREAM_DNS" > $D/.env

# 3. CA: 루트(10년)와 중간(5년) 모두 DOMAIN 하위로만 발급하도록 제한한다.
root_key=out/offline/root_ca.key root_crt=$S/certs/root_ca.crt
int_key=$S/secrets/intermediate_ca_key int_crt=$S/certs/intermediate_ca.crt int_pw=$S/secrets/password
# 중간에 실패하면 out/ 을 지워 다시 실행할 수 있게 한다.
cnf=$(mktemp); tmp=$(mktemp -d); finished=
trap 'rm -rf "$cnf" "$tmp"; [ -n "$finished" ] || rm -rf out' EXIT
mkcnf() { # mkcnf <CN> — LibreSSL은 -subj를 무시하므로 이름을 설정 파일에 넣는다.
  cat > "$cnf" <<EOF
[req]
distinguished_name = dn
prompt = no
[dn]
CN = $1
[root]
basicConstraints = critical,CA:TRUE,pathlen:1
keyUsage = critical,keyCertSign,cRLSign
subjectKeyIdentifier = hash
nameConstraints = critical,permitted;DNS:$DOMAIN
[int]
basicConstraints = critical,CA:TRUE,pathlen:0
keyUsage = critical,keyCertSign,cRLSign
subjectKeyIdentifier = hash
authorityKeyIdentifier = keyid
nameConstraints = critical,permitted;DNS:$DOMAIN
EOF
}
genkey() { openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -aes-256-cbc "$@"; }

genkey -pass env:ROOT_PW -out $root_key
mkcnf "$DOMAIN Root CA"
openssl req -x509 -new -config "$cnf" -extensions root -key $root_key -passin env:ROOT_PW \
  -days 3650 -sha256 -out $root_crt

openssl rand -base64 32 > $int_pw
genkey -pass file:$int_pw -out $int_key
mkcnf "$DOMAIN Intermediate CA"
openssl req -new -config "$cnf" -key $int_key -passin file:$int_pw |
  openssl x509 -req -CA $root_crt -CAkey $root_key -passin env:ROOT_PW -set_serial "0x$(openssl rand -hex 16)" \
    -extfile "$cnf" -extensions int -days 1825 -sha256 -out $int_crt 2>/dev/null
openssl verify -CAfile $root_crt $int_crt >/dev/null || die "중간 CA 검증 실패"

# 자체 검사: 임시 인증서를 발급해 Name Constraints가 실제로 걸리는지 확인한다.
leaf_ok() { # leaf_ok <호스트명>
  printf 'subjectAltName=DNS:%s\n' "$1" > "$tmp/ext"
  mkcnf "$1"
  openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -config "$cnf" \
      -keyout "$tmp/k" 2>/dev/null |
    openssl x509 -req -CA $int_crt -CAkey $int_key -passin file:$int_pw -set_serial 1 -days 1 \
      -extfile "$tmp/ext" -out "$tmp/c" 2>/dev/null
  openssl verify -CAfile $root_crt -untrusted $int_crt "$tmp/c" >/dev/null 2>&1
}
leaf_ok "test.$DOMAIN" || die "자체 검사 실패: $DOMAIN 하위 인증서가 검증되지 않습니다."
! leaf_ok "test.example.com" || die "자체 검사 실패: 다른 도메인 인증서가 통과했습니다(Name Constraints 미적용)."

# 4. step-ca 설정과 배포 파일
cat > $S/config/ca.json <<EOF
{
  "root": "/home/step/certs/root_ca.crt",
  "crt": "/home/step/certs/intermediate_ca.crt",
  "key": "/home/step/secrets/intermediate_ca_key",
  "address": ":9000",
  "dnsNames": ["ca.$DOMAIN"],
  "logger": { "format": "text" },
  "db": { "type": "badgerv2", "dataSource": "/home/step/db" },
  "authority": {
    "provisioners": [
      {
        "type": "ACME",
        "name": "acme",
        "claims": { "defaultTLSCertDuration": "2160h", "maxTLSCertDuration": "2160h" }
      }
    ]
  }
}
EOF
cp compose.yml Corefile $D/

# 5. PC 온보딩 스크립트: 값과 루트 인증서를 머리에 붙이고 본문을 잇는다.
ca=$(cat $root_crt)
for os in macos linux; do
  {
    echo '#!/usr/bin/env bash'
    printf 'DOMAIN=%s DNS1=%s DNS2=%s\n' "$DOMAIN" "$DNS1" "$DNS2"
    printf "ROOT_CA='%s'\n" "$ca"
    cat onboarding/$os.sh
  } > out/onboarding/install-$os.sh
done
{
  printf "\$Domain = '%s'; \$Dns1 = '%s'; \$Dns2 = '%s'\n" "$DOMAIN" "$DNS1" "$DNS2"
  printf "\$RootCa = @'\n%s\n'@\n" "$ca"
  cat onboarding/windows.ps1
} > out/onboarding/install-windows.ps1

finished=1
cat <<EOF

완료: $DOMAIN

  out/deploy/      VM1, VM2에 복사 (README의 "배포" 참고)
  out/onboarding/  사용자 PC에서 실행
  out/offline/     루트 키. 암호화 USB로 옮긴 뒤 이 PC에서 지우세요.
EOF
