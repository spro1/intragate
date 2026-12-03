#!/usr/bin/env bash
# 앱 배포 도구. 서버의 deploy 폴더에 있고, 원격에서는 ssh로 부른다.
set -euo pipefail
cd "$(dirname "$0")"

DOCKER=${DOCKER:-docker}
NETWORK=${APP_NETWORK:-private-apps}
DOMAIN=$(sed -n 's/^DOMAIN=//p' .env)
PORT=${APP_URL_PORT:+:$APP_URL_PORT} # 엣지가 443이 아닌 포트로 열려 있을 때만 주소에 붙인다.

die() { echo "오류: $*" >&2; exit 1; }
usage() {
  cat <<EOF
사용법:
  app list                               배포된 앱과 주소
  app deploy <이름> <이미지> [옵션]      이미지를 배포
  app deploy <이름> - [옵션]             표준 입력의 tar(Dockerfile 포함)를 빌드해 배포
  app deploy <이름> <git 주소> [옵션]    http(s) 저장소를 받아 빌드해 배포 (주소#브랜치)
  app deploy <이름> <IP:포트>            이미 떠 있는 서비스(다른 서버 포함)에 주소만 붙임
                                         이 서버에서 도는 서비스는 localhost:<포트>
  app logs <이름>                        최근 로그
  app restart <이름>                     앱 재시작
  app stats                              실행 중인 앱의 CPU·메모리 사용량
  app access <이름>                      최근 접속 기록 (접속자 IP, 주소, 응답 코드)
  app remove <이름>                      앱 삭제

deploy 옵션:
  --port <번호>    앱이 듣는 포트 (이미지가 포트를 하나만 노출하면 생략)
  -e KEY=값        환경변수 (여러 번 가능)
  --allow <대역>   이 IP 대역에서만 접속 허용 (쉼표로 여러 개. 예: 10.0.0.0/8,192.168.1.7)
  --replace        같은 이름의 기존 앱을 새 버전으로 교체

주소는 https://<이름>.$DOMAIN 이 된다. 이름은 소문자, 숫자, 하이픈만 쓴다.
원격 예: git archive HEAD | ssh <서버> $PWD/app deploy myapp - --port 8080
EOF
}

# 프록시에 등록된 줄을 "이름<TAB>주소<TAB>이미지<TAB>상태"로 낸다. 이 도구 밖에서 띄운 컨테이너도 포함한다.
apps() {
  {
    $DOCKER ps -a --format '{{.Image}}|{{.Status}}|{{.Labels}}' | while IFS='|' read -r image status labels; do
      host=$(printf '%s' "$labels" | grep -o 'Host(`[^`]*`)' | head -1 | sed 's/Host(`\(.*\)`)/\1/') || true
      [ -n "$host" ] || continue
      # IP:포트로 연결한 외부 서비스는 이미지 자리에 대상을 보여 준다.
      target=$(printf '%s' "$labels" | grep -o 'private-apps.target[=:][0-9.:]*' | head -1 | sed 's/^[^=:]*[=:]//') || true
      [ -z "$target" ] || image=http://$target
      printf '%s\thttps://%s%s\t%s\t%s\n' "${host%%.*}" "$host" "$PORT" "$image" "$status"
    done
  } | sort
}

check_name() {
  [[ ${1:-} =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]] || die "이름은 소문자, 숫자, 하이픈만 쓸 수 있습니다: '${1:-}'"
}
dc() { (cd "apps/$name" && $DOCKER compose -p "app-$name" "$@"); }

deploy() {
  local replace= port= allow= src= e envs=() pos=()
  while [ $# -gt 0 ]; do
    case $1 in
      --replace) replace=1 ;;
      --port) port=${2:-}; shift ;;
      --allow) allow=${2:-}; shift ;;
      -e) envs+=("${2:-}"); shift ;;
      -) pos+=(-) ;;
      -*) die "모르는 옵션: $1" ;;
      *) pos+=("$1") ;;
    esac
    shift
  done
  [ ${#pos[@]} -eq 2 ] || { usage >&2; exit 1; }
  name=${pos[0]} src=${pos[1]}

  check_name "$name"
  case $name in ca|whoami|console) die "'$name' 은 예약된 이름입니다." ;; esac
  [ -z "$port" ] || [[ $port =~ ^[0-9]+$ ]] || die "포트는 숫자여야 합니다: $port"
  [[ $allow =~ ^[0-9a-fA-F.:/,]*$ ]] || die "허용 대역은 IP나 CIDR을 쉼표로 나눠 씁니다: $allow"
  local git= branch= proxy=
  [[ ! $src =~ ^localhost:[0-9]{1,5}$ ]] || src=127.0.0.1:${src#*:}
  if [[ $src =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}:[0-9]{1,5}$ ]]; then
    proxy=$src
  elif [[ $src =~ ^https?:// ]]; then
    # 주소 형식을 좁게 받아 git의 다른 전송 방식(ext:: 등)으로 명령이 실행되는 것을 막는다.
    [[ $src =~ ^https?://[A-Za-z0-9._~:/@%+-]+(#[A-Za-z0-9._/-]+)?$ ]] || die "git 주소가 잘못됐습니다."
    git=${src%%#*}
    [ "$git" = "$src" ] || branch=${src#*#}
  elif [ "$src" != - ]; then
    [[ $src =~ ^[A-Za-z0-9][A-Za-z0-9._/:@-]*$ ]] || die "이미지 이름이 잘못됐습니다: $src"
  fi
  for e in ${envs[@]+"${envs[@]}"}; do
    [[ $e =~ ^[A-Za-z_][A-Za-z0-9_]*= ]] || die "환경변수는 KEY=값 형식입니다: $e"
  done

  # 이름 중복 검사. mkdir이 원자적이라 동시에 같은 이름을 배포해도 한쪽만 성공한다.
  mkdir -p apps
  local fresh=
  if [ -n "$replace" ]; then
    [ -d "apps/$name" ] || die "'$name' 은 이 도구로 배포한 앱이 아니라 교체할 수 없습니다."
  else
    ! apps | cut -f1 | grep -qxF "$name" && mkdir "apps/$name" 2>/dev/null ||
      die "'$name' 은 이미 쓰는 이름입니다. 다른 이름을 고르거나, 본인 앱이면 --replace 를 붙이세요. 현재 목록: app list"
    fresh=1
  fi
  # 새 배포가 실패하면 이름을 차지하지 않게 흔적을 지운다.
  fail() {
    dc logs --tail 30 >&2 2>/dev/null || true
    [ -z "$fresh" ] || { dc down >/dev/null 2>&1 || true; rm -rf "apps/$name"; }
    die "$1"
  }

  {
    echo "services:"
    echo "  app:"
    echo "    extends: { file: ../../app.yml, service: app }"
    if [ -n "$proxy" ]; then
      # 외부 서비스: 받은 연결을 그대로 넘기는 작은 컨테이너를 띄운다. 다른 앱과 같은 경로로 바로 반영된다.
      port=8080
      local dest=$proxy
      # 컨테이너 안의 127.0.0.1은 컨테이너 자신이다. 서버(호스트)를 뜻하므로 호스트 게이트웨이로 바꾼다.
      if [[ $proxy == 127.* ]]; then
        dest=host.docker.internal:${proxy##*:}
        echo "    extra_hosts: [\"host.docker.internal:host-gateway\"]"
      fi
      echo "    image: alpine/socat:1.8.0.3"
      echo "    command: [\"TCP-LISTEN:8080,fork,reuseaddr\", \"TCP:$dest\"]"
    elif [ "$src" = - ] || [ -n "$git" ]; then
      local s="apps/$name/src" ctx=src
      rm -rf "$s"; mkdir "$s"
      if [ -n "$git" ]; then
        git clone -q --depth 1 ${branch:+--branch "$branch"} -- "$git" "$s" >&2 || fail "저장소를 받지 못했습니다."
        rm -rf "$s/.git" # 주소에 넣은 토큰이 서버에 남지 않게 한다.
      else
        tar -xf - -C "$s" || fail "표준 입력을 tar로 풀지 못했습니다."
      fi
      # 압축파일이 폴더 하나로 감싸져 있으면 그 안을 빌드한다.
      if [ ! -f "$s/Dockerfile" ]; then
        set -- "$s"/*/
        [ $# -ne 1 ] || [ ! -f "$1Dockerfile" ] || ctx=src/$(basename "$1")
      fi
      [ -f "apps/$name/$ctx/Dockerfile" ] || fail "최상위에 Dockerfile이 없습니다."
      echo "    build: \"./$ctx\""
      echo "    image: private-apps/$name"
    else
      echo "    image: $src"
    fi
    echo "    labels:"
    echo "      - traefik.enable=true"
    echo "      - traefik.http.routers.$name.rule=Host(\`$name.$DOMAIN\`)"
    [ -z "$port" ] || echo "      - traefik.http.services.$name.loadbalancer.server.port=$port"
    [ -z "$proxy" ] || echo "      - private-apps.target=$proxy"
    if [ -n "$allow" ]; then # 목록 밖의 IP는 프록시가 403으로 거절한다.
      echo "      - traefik.http.middlewares.$name-allow.ipallowlist.sourcerange=$allow"
      echo "      - traefik.http.routers.$name.middlewares=$name-allow"
    fi
    if [ ${#envs[@]} -gt 0 ]; then
      echo "    environment:"
      for e in "${envs[@]}"; do
        e=${e//\$/\$\$}; e=${e//\'/\'\'} # compose의 변수 치환과 YAML 따옴표를 피한다.
        printf "      - '%s'\n" "$e"
      done
    fi
    echo "networks:"
    echo "  default: { name: $NETWORK, external: true }"
  } > "apps/$name/compose.yml"

  dc up -d --build --force-recreate >&2 || fail "컨테이너를 띄우지 못했습니다."
  sleep 3 # 시작하자마자 죽는 앱을 잡는다.
  dc ps --status running -q | grep -q . || fail "컨테이너가 시작 직후 종료됐습니다. 위 로그를 확인하세요."
  echo "배포됨: https://$name.$DOMAIN$PORT"
}

cmd=${1:-}; shift || true
case $cmd in
  list)
    out=$(apps)
    [ -n "$out" ] || { echo "배포된 앱이 없습니다."; exit 0; }
    printf '이름\t주소\t이미지\t상태\n%s\n' "$out" ;;
  deploy) deploy "$@" ;;
  logs)
    name=${1:-}; check_name "$name"
    [ -d "apps/$name" ] || die "'$name' 은 이 도구로 배포한 앱이 아닙니다."
    dc logs --tail 100 ;;
  restart)
    name=${1:-}; check_name "$name"
    [ -d "apps/$name" ] || die "'$name' 은 이 도구로 배포한 앱이 아닙니다."
    dc restart >&2
    echo "재시작됨: $name" ;;
  stats) # "이름<TAB>CPU<TAB>메모리<TAB>메모리 비율<TAB>재시작 횟수". 한 번 재는 데 1~2초 걸린다.
    # 이름이 아니라 ID로 짝짓는다. docker CLI가 podman에 붙으면 이름의 첫 글자를 잘라 낸다.
    s=$($DOCKER stats --no-stream --format '{{.ID}}|{{.CPUPerc}}|{{.MemUsage}}|{{.MemPerc}}' 2>/dev/null) || s=
    $DOCKER ps --format '{{.ID}}|{{.Labels}}' | while IFS='|' read -r cname labels; do
      host=$(printf '%s' "$labels" | grep -o 'Host(`[^`]*`)' | head -1 | sed 's/Host(`\(.*\)`)/\1/') || true
      [ -n "$host" ] || continue
      line=$(printf '%s\n' "$s" | awk -F'|' -v n="$cname" 'substr($1, 1, 12) == substr(n, 1, 12)' | head -1)
      [ -n "$line" ] || continue
      IFS='|' read -r _ cpu mem memp <<<"$line"
      restarts=$($DOCKER inspect -f '{{.RestartCount}}' "$cname" 2>/dev/null) || restarts=0
      printf '%s\t%s\t%s\t%s\t%s\n' "${host%%.*}" "$cpu" "${mem%% /*}" "$memp" "$restarts"
    done | sort ;;
  access) # 프록시의 접근 로그에서 이 앱의 줄만 고른다. 콘솔의 상태 확인 요청은 뺀다.
    name=${1:-}; check_name "$name"
    t=$($DOCKER ps -q --filter label=com.docker.compose.service=traefik | head -1)
    [ -n "$t" ] || die "프록시 컨테이너를 찾지 못했습니다."
    $DOCKER logs --tail 5000 "$t" 2>/dev/null | grep -E "\"(websecure-)?$name@docker\"" | grep -v '"console-health"' | tail -1000 || true ;;
  remove)
    name=${1:-}; check_name "$name"
    [ -d "apps/$name" ] || die "'$name' 은 이 도구로 배포한 앱이 아닙니다."
    dc down >&2
    rm -rf "apps/$name"
    echo "삭제됨: $name" ;;
  *) usage; [ "$cmd" = help ] || [ -z "$cmd" ] || exit 1 ;;
esac
