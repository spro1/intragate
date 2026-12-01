set -euo pipefail
[ "$(id -u)" = 0 ] || exec sudo bash "$0"

systemctl is-active --quiet systemd-resolved ||
  { echo "systemd-resolved가 필요합니다. 다른 리졸버를 쓰면 $DOMAIN 을 $DNS1, $DNS2 로 보내도록 직접 설정하세요." >&2; exit 1; }
mkdir -p /etc/systemd/resolved.conf.d
printf '[Resolve]\nDNS=%s %s\nDomains=~%s\n' "$DNS1" "$DNS2" "$DOMAIN" > /etc/systemd/resolved.conf.d/private-apps.conf
systemctl restart systemd-resolved

if command -v update-ca-certificates >/dev/null; then
  printf '%s\n' "$ROOT_CA" > /usr/local/share/ca-certificates/private-apps-root.crt
  update-ca-certificates
elif command -v update-ca-trust >/dev/null; then
  printf '%s\n' "$ROOT_CA" > /etc/pki/ca-trust/source/anchors/private-apps-root.crt
  update-ca-trust
else
  echo "신뢰 저장소 갱신 명령을 찾지 못했습니다(update-ca-certificates, update-ca-trust)." >&2
  exit 1
fi

if curl -fsS -o /dev/null --max-time 10 "https://whoami.$DOMAIN"; then
  echo "완료: https://whoami.$DOMAIN 접속 확인"
else
  echo "설정은 끝났지만 접속 확인에 실패했습니다. VPN 연결과 브라우저의 보안 DNS(DoH) 설정을 확인하세요." >&2
  exit 1
fi
