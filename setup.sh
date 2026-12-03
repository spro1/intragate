#!/usr/bin/env bash
# 운영자 PC에서 1회 실행: 도메인 입력 → .env → (CA 생성) → 배포/온보딩 파일 생성.
# 아래 변수가 환경에 있으면 묻지 않는다. 터미널이 아니면 기본값을 쓴다.
#   DOMAIN, DNS_MODE(builtin|external), TLS_MODE(step-ca|acme|wildcard), EDGE_IP, DNS1, DNS2
#   builtin:  UPSTREAM_DNS          step-ca:  ROOT_PW
#   acme:     ACME_URL, CA_CERT     wildcard: WILDCARD_CERT, WILDCARD_KEY, CA_CERT
set -euo pipefail
cd "$(dirname "$0")"

die() { echo "오류: $*" >&2; exit 1; }

command -v openssl >/dev/null || die "openssl이 필요합니다."
# 도메인이 루트 CA의 Name Constraints에 박히므로 덮어쓰지 않는다.
[ ! -e out ] || die "out/ 이 이미 있습니다. 설정을 바꾸려면 out/ 을 지우고 다시 실행하세요. 루트 CA가 새로 만들어지면 모든 PC를 다시 온보딩해야 합니다."

asked=
ask() { # ask 변수명 기본값 설명
  [ -z "${!1:-}" ] || return 0
  local v=
  if [ -t 0 ]; then
    read -rp "$3${2:+ [$2]}: " v
    asked=1
  fi
  printf -v "$1" '%s' "${v:-$2}"
}

# ── 1. 입력: 도메인을 가장 먼저 정한다.
ask DOMAIN apps.custom.internal "앱 도메인 존"
[[ $DOMAIN =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$ ]] || die "도메인 형식이 잘못됐습니다: $DOMAIN"
case ${DOMAIN##*.} in
  local) die ".local 은 쓸 수 없습니다(mDNS와 충돌)." ;;
esac

ask DNS_MODE builtin "DNS 방식 (builtin: CoreDNS를 함께 띄움 | external: 와일드카드 레코드가 이미 있음)"
ask TLS_MODE step-ca "인증서 방식 (step-ca: 사설 CA 신규 구축 | acme: 기존 ACME 서버 | wildcard: 인증서 직접 등록)"
ask EDGE_IP "" "엣지 프록시 IP"
case $DNS_MODE in
  builtin)
    ask DNS1 "$EDGE_IP" "DNS 서버 1 IP"
    ask DNS2 "$DNS1" "DNS 서버 2 IP"
    ask UPSTREAM_DNS "" "회사 DNS IP (나머지 이름을 넘길 곳)"
    ips="EDGE_IP DNS1 DNS2 UPSTREAM_DNS" ;;
  external)
    ask DNS1 "" "앱 도메인을 풀 수 있는 DNS IP (컨테이너가 사용)"
    ask DNS2 "$DNS1" "두 번째 DNS IP"
    ips="EDGE_IP DNS1 DNS2" ;;
  *) die "DNS_MODE는 builtin 또는 external 입니다: $DNS_MODE" ;;
esac
for v in $ips; do
  [[ ${!v} =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || die "$v 가 IPv4 주소가 아닙니다: '${!v}'"
done

CA_CERT=${CA_CERT:-}
case $TLS_MODE in
  step-ca)
    case ${DOMAIN##*.} in
      dev|app) die ".${DOMAIN##*.} 은 실제 TLD라 사설 CA로 쓸 수 없습니다." ;;
    esac
    if [ -z "${ROOT_PW:-}" ]; then
      [ -t 0 ] || die "ROOT_PW가 필요합니다."
      read -rsp "루트 CA 키 암호 (8자 이상): " ROOT_PW; echo
      read -rsp "한 번 더: " pw2; echo
      [ "$ROOT_PW" = "$pw2" ] || die "암호가 서로 다릅니다."
      asked=1
    fi
    [ ${#ROOT_PW} -ge 8 ] || die "암호는 8자 이상이어야 합니다."
    export ROOT_PW ;;
  acme)
    ask ACME_URL "" "ACME 디렉터리 URL"
    [[ $ACME_URL =~ ^https:// ]] || die "ACME_URL은 https:// 로 시작해야 합니다: '$ACME_URL'"
    ask CA_CERT "" "ACME 서버의 루트 CA 인증서 파일 (공인 CA면 비움)" ;;
  wildcard)
    ask WILDCARD_CERT "" "와일드카드 인증서 파일 (체인 포함 PEM)"
    ask WILDCARD_KEY "" "개인 키 파일"
    ask CA_CERT "" "발급한 루트 CA 인증서 파일 (공인 CA면 비움)"
    [ -f "$WILDCARD_CERT" ] || die "인증서 파일이 없습니다: '$WILDCARD_CERT'"
    [ -f "$WILDCARD_KEY" ] || die "키 파일이 없습니다: '$WILDCARD_KEY'"
    openssl x509 -in "$WILDCARD_CERT" -noout -text | grep -qF "DNS:*.$DOMAIN" ||
      die "인증서가 *.$DOMAIN 을 포함하지 않습니다."
    [ "$(openssl x509 -in "$WILDCARD_CERT" -noout -pubkey)" = "$(openssl pkey -in "$WILDCARD_KEY" -pubout)" ] ||
      die "인증서와 키가 짝이 맞지 않습니다." ;;
  *) die "TLS_MODE는 step-ca, acme, wildcard 중 하나입니다: $TLS_MODE" ;;
esac
[ -z "$CA_CERT" ] || openssl x509 -in "$CA_CERT" -noout 2>/dev/null || die "CA 인증서를 읽을 수 없습니다: $CA_CERT"

if [ -n "$asked" ]; then
  printf '\n  DOMAIN=%s\n  DNS_MODE=%s\n  TLS_MODE=%s\n  EDGE_IP=%s\n  DNS1=%s\n  DNS2=%s\n\n' \
    "$DOMAIN" "$DNS_MODE" "$TLS_MODE" "$EDGE_IP" "$DNS1" "$DNS2"
  read -rp "이 값으로 만듭니다. 사설 CA의 도메인은 나중에 바꿀 수 없습니다. 계속할까요? [y/N]: " ok
  [ "$ok" = y ] || die "취소했습니다."
fi

# ── 2. 생성. 중간에 실패하면 out/ 을 지워 다시 실행할 수 있게 한다.
D=out/deploy
cnf=$(mktemp); tmp=$(mktemp -d); finished=
trap 'rm -rf "$cnf" "$tmp"; [ -n "$finished" ] || rm -rf out' EXIT
mkdir -p $D/ca

make_ca() { # 루트(10년)와 중간(5년) 모두 DOMAIN 하위로만 발급하도록 제한한다.
  local S=$D/step
  local root_key=out/offline/root_ca.key root_crt=$D/ca/root_ca.crt
  local int_key=$S/secrets/intermediate_ca_key int_crt=$S/certs/intermediate_ca.crt int_pw=$S/secrets/password
  mkdir -p $S/certs $S/config $S/db
  mkdir -m 700 out/offline $S/secrets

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
  genkey() { (umask 077; openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -aes-256-cbc "$@"); }

  genkey -pass env:ROOT_PW -out $root_key
  mkcnf "$DOMAIN Root CA"
  openssl req -x509 -new -config "$cnf" -extensions root -key $root_key -passin env:ROOT_PW \
    -days 3650 -sha256 -out $root_crt

  (umask 077; openssl rand -base64 32 > $int_pw)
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

  cp $root_crt $S/certs/root_ca.crt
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
  # step ca init이 만드는 파일. 컨테이너의 헬스체크(step ca health)가 읽는다.
  local fp; fp=$(openssl x509 -in $root_crt -noout -fingerprint -sha256 | sed 's/.*=//; s/://g' | tr 'A-F' 'a-f')
  cat > $S/config/defaults.json <<EOF
{
  "ca-url": "https://ca.$DOMAIN:9000",
  "ca-config": "/home/step/config/ca.json",
  "fingerprint": "$fp",
  "root": "/home/step/certs/root_ca.crt"
}
EOF
}

files=compose.yml:compose.console.yml
case $TLS_MODE in
  step-ca)
    make_ca
    ACME_URL=https://ca.$DOMAIN:9000/acme/acme/directory
    files+=:compose.acme.yml:compose.step-ca.yml ;;
  acme)
    files+=:compose.acme.yml ;;
  wildcard)
    mkdir $D/tls
    cp "$WILDCARD_CERT" $D/tls/wildcard.crt
    (umask 077; cp "$WILDCARD_KEY" $D/tls/wildcard.key)
    cat > $D/tls/dynamic.yml <<EOF
tls:
  stores:
    default:
      defaultCertificate:
        certFile: /tls/wildcard.crt
        keyFile: /tls/wildcard.key
EOF
    files+=:compose.wildcard.yml ;;
esac
[ -z "$CA_CERT" ] || cp "$CA_CERT" $D/ca/root_ca.crt
root_ca=
if [ -f $D/ca/root_ca.crt ]; then
  root_ca=$(cat $D/ca/root_ca.crt)
  files+=:compose.private-ca.yml
fi

profiles=
[ "$DNS_MODE" != builtin ] || profiles=dns
cat > $D/.env <<EOF
DOMAIN=$DOMAIN
EDGE_IP=$EDGE_IP
DNS1=$DNS1
DNS2=$DNS2
UPSTREAM_DNS=${UPSTREAM_DNS:-}
ACME_URL=${ACME_URL:-}
COMPOSE_FILE=$files
COMPOSE_PROFILES=$profiles
EOF
cp Corefile compose*.yml app $D/
cp -R console images $D/
rm -f $D/compose.local.yml

# 앱 컨테이너 공통 설정: 우리 DNS를 쓰고, 사설 CA가 있으면 런타임별 신뢰 설정을 넣는다.
# 값을 그대로 써 넣는다. extends로 불러 쓰는 쪽은 이 폴더의 .env를 읽지 않는다.
{
  cat <<EOF
# 앱의 compose에서 extends로 가져다 쓴다. README의 "앱 올리기" 참고.
services:
  app:
    dns: ["$DNS1", "$DNS2"]
    restart: unless-stopped
EOF
  [ -z "$root_ca" ] || cat <<'EOF'
    environment:
      NODE_EXTRA_CA_CERTS: /etc/intragate/root_ca.crt
      SSL_CERT_FILE: /etc/intragate/ca-bundle.crt
      REQUESTS_CA_BUNDLE: /etc/intragate/ca-bundle.crt
      CURL_CA_BUNDLE: /etc/intragate/ca-bundle.crt
      JAVA_TOOL_OPTIONS: >-
        -Djavax.net.ssl.trustStore=/etc/intragate/truststore.p12
        -Djavax.net.ssl.trustStorePassword=changeit
        -Djavax.net.ssl.trustStoreType=PKCS12
    volumes:
      - ./ca:/etc/intragate:ro
EOF
} > $D/app.yml

# ── 3. PC 온보딩 스크립트: 값과 루트 인증서를 머리에 붙이고 본문을 잇는다.
# 내장 DNS가 아니면 리졸버 설정을, 사설 CA가 없으면 인증서 설치를 건너뛴다.
pc_dns1= pc_dns2=
[ "$DNS_MODE" != builtin ] || { pc_dns1=$DNS1; pc_dns2=$DNS2; }
if [ -n "$pc_dns1$root_ca" ]; then
  mkdir out/onboarding
  for os in macos linux; do
    {
      echo '#!/usr/bin/env bash'
      printf "DOMAIN='%s' DNS1='%s' DNS2='%s'\n" "$DOMAIN" "$pc_dns1" "$pc_dns2"
      printf "ROOT_CA='%s'\n" "$root_ca"
      cat onboarding/$os.sh
    } > out/onboarding/install-$os.sh
  done
  {
    printf "\$Domain = '%s'; \$Dns1 = '%s'; \$Dns2 = '%s'\n" "$DOMAIN" "$pc_dns1" "$pc_dns2"
    printf "\$RootCa = @'\n%s\n'@\n" "$root_ca"
    cat onboarding/windows.ps1
  } > out/onboarding/install-windows.ps1
  cp -R out/onboarding $D/ # 콘솔이 http://<엣지 IP>/onboard/<os> 로 내려 준다.
fi

finished=1
printf '\n완료: %s (DNS: %s, 인증서: %s)\n\n' "$DOMAIN" "$DNS_MODE" "$TLS_MODE"
echo "  out/deploy/      서버에 복사 (README의 \"배포\" 참고)"
echo "                   띄운 뒤 콘솔: https://console.$DOMAIN"
[ ! -d out/onboarding ] || echo "  out/onboarding/  사용자 PC에서 실행. 서버를 띄운 뒤에는: curl -fsS http://$EDGE_IP/onboard/macos | sudo bash"
[ ! -d out/offline ] || echo "  out/offline/     루트 키. 암호화 USB로 옮긴 뒤 이 PC에서 지우세요."
[ -d out/onboarding ] || echo "  PC 온보딩이 필요 없습니다(외부 DNS + 공인 인증서)."
