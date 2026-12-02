set -euo pipefail
[ "$(id -u)" = 0 ] || exec sudo bash "$0"

if [ -n "$DNS1" ]; then
  mkdir -p /etc/resolver
  printf 'nameserver %s\nnameserver %s\n' "$DNS1" "$DNS2" > "/etc/resolver/$DOMAIN"
  dscacheutil -flushcache
  killall -HUP mDNSResponder 2>/dev/null || true
fi

if [ -n "$ROOT_CA" ]; then
  crt=$(mktemp)
  printf '%s\n' "$ROOT_CA" > "$crt"
  security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain "$crt"
  rm -f "$crt"
  # Firefox는 자체 저장소를 쓰므로 OS 신뢰 저장소를 따르게 한다.
  defaults write /Library/Preferences/org.mozilla.firefox EnterprisePoliciesEnabled -bool TRUE
  defaults write /Library/Preferences/org.mozilla.firefox Certificates__ImportEnterpriseRoots -bool TRUE
fi

if curl -fsS -o /dev/null --max-time 10 "https://whoami.$DOMAIN"; then
  echo "완료: https://whoami.$DOMAIN 접속 확인"
else
  echo "설정은 끝났지만 접속 확인에 실패했습니다. VPN 연결과 브라우저의 보안 DNS(DoH) 설정을 확인하세요." >&2
  exit 1
fi
