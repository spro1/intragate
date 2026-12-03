set -euo pipefail
[ "$(id -u)" = 0 ] || exec sudo bash "$0" "$@"

# 되돌리기: bash install-linux.sh uninstall
if [ "${1:-}" = uninstall ]; then
  # private-apps는 예전 이름이다. 예전 버전으로 설치한 PC도 지운다.
  for f in /etc/systemd/resolved.conf.d/{intragate,private-apps}.conf; do
    [ ! -e "$f" ] || { rm -f "$f"; systemctl restart systemd-resolved; }
  done
  rm -f /usr/local/share/ca-certificates/{intragate,private-apps}-root.crt /etc/pki/ca-trust/source/anchors/{intragate,private-apps}-root.crt
  ! command -v update-ca-certificates >/dev/null || update-ca-certificates --fresh >/dev/null
  ! command -v update-ca-trust >/dev/null || update-ca-trust
  # 이 스크립트가 만든 그대로일 때만 Firefox 정책 파일을 지운다.
  ff=/etc/firefox/policies/policies.json
  ! grep -qx '{"policies":{"Certificates":{"Install":\["[^"]*\(intragate\|private-apps\)-root.crt"\]}}}' "$ff" 2>/dev/null || rm -f "$ff"
  echo "제거했습니다: $DOMAIN 의 DNS 설정과 루트 인증서. 브라우저를 다시 시작하세요."
  exit 0
fi

if [ -n "$DNS1" ]; then
  systemctl is-active --quiet systemd-resolved ||
    { echo "systemd-resolved가 필요합니다. 다른 리졸버를 쓰면 $DOMAIN 을 $DNS1, $DNS2 로 보내도록 직접 설정하세요." >&2; exit 1; }
  mkdir -p /etc/systemd/resolved.conf.d
  printf '[Resolve]\nDNS=%s %s\nDomains=~%s\n' "$DNS1" "$DNS2" "$DOMAIN" > /etc/systemd/resolved.conf.d/intragate.conf
  systemctl restart systemd-resolved
fi

if [ -n "$ROOT_CA" ]; then
  if command -v update-ca-certificates >/dev/null; then
    crt=/usr/local/share/ca-certificates/intragate-root.crt
    printf '%s\n' "$ROOT_CA" > "$crt"
    update-ca-certificates
  elif command -v update-ca-trust >/dev/null; then
    crt=/etc/pki/ca-trust/source/anchors/intragate-root.crt
    printf '%s\n' "$ROOT_CA" > "$crt"
    update-ca-trust
  else
    echo "신뢰 저장소 갱신 명령을 찾지 못했습니다(update-ca-certificates, update-ca-trust)." >&2
    exit 1
  fi
  # Firefox는 자체 저장소를 쓰므로 정책으로 루트를 넣는다. 기존 정책 파일은 덮어쓰지 않는다.
  ff=/etc/firefox/policies/policies.json
  if [ -e "$ff" ]; then
    echo "Firefox 정책 파일이 이미 있습니다. $ff 의 Certificates.Install 에 $crt 를 직접 추가하세요." >&2
  else
    mkdir -p "${ff%/*}"
    printf '{"policies":{"Certificates":{"Install":["%s"]}}}\n' "$crt" > "$ff"
  fi
fi

if curl -fsS -o /dev/null --max-time 10 "https://whoami.$DOMAIN"; then
  echo "완료: https://whoami.$DOMAIN 접속 확인"
else
  echo "설정은 끝났지만 접속 확인에 실패했습니다. VPN 연결과 브라우저의 보안 DNS(DoH) 설정을 확인하세요." >&2
  exit 1
fi
