# 앱 올리기

[← README](../../README.ko.md) · [설치](setup.md) · [앱 올리기](apps.md) · [PC 온보딩](onboarding.md) · [English](../apps.md)

## 웹 콘솔

스택을 띄우면 `https://console.<도메인>`이 함께 열린다. 초기 관리자 비밀번호는 콘솔이 처음 뜰 때 한 번 로그에 남긴다. 로그인한 뒤 "내 계정"에서 바꾼다.

```sh
docker compose logs console | grep 비밀번호      # 아이디는 admin
```

| 누가 | 할 수 있는 일 |
|---|---|
| 로그인하지 않은 사람 | 앱 이름과 주소 목록 보기. `https://console.<도메인>` 하나만 알려 주면 된다 |
| 관리자 | 사용자 추가·삭제·비밀번호 재설정, 모든 앱(명령줄로 올린 것 포함)의 수정·재시작·삭제·로그 보기 |
| 개발자 | 앱 배포, 자기 앱의 수정·재시작·삭제·로그 보기, 자기 비밀번호 변경. 다른 사람의 앱은 목록만 보인다 |

| 화면 | 내용 |
|---|---|
| 앱 | 배포된 앱의 주소와 상태, 이름 검색, 열기·로그·수정·재시작·삭제. 컨테이너는 떠 있지만 서비스가 답하지 않으면(502, 504) "응답 없음"으로 표시한다 |
| 새 앱 배포 | 주소를 정하고 연결할 대상을 고른다. 이미 쓰는 이름은 입력하는 동안 알려 주고, 배포하는 동안 빌드 출력을 보여 준다 |
| 수정 | 마지막 배포 때 넣은 값이 채워진 배포 화면. 값을 바꿔 배포하면 교체되고, 그대로 배포하면 최신 소스로 다시 배포된다. Git 주소에 넣은 토큰과 올린 압축파일은 저장하지 않으므로 다시 넣는다 |
| 모니터링 | 서버의 디스크 여유·메모리·부하, 앱별 분당 요청(최근 1시간 추이), 누적 요청과 오류 수, 최근 5분 오류율, 평균 응답 시간, 전송량, CPU와 메모리, 죽어서 다시 뜬 횟수, 인증서의 남은 기간. 위험한 값은 빨갛게 표시한다. 10초마다 새로 고친다. 앱 이름을 누르면 상세 화면에서 요청·오류·응답 시간·CPU·메모리의 최근 1시간 추이, 응답 코드별 요청 수, 최근 로그를 본다. 앱을 관리하는 사람에게는 최근 접속 기록(접속자 IP, 주소, 응답 코드, 걸린 시간)과 요청이 많은 IP도 보여 준다. 접속 기록은 프록시 로그에서 읽으며 20MB까지만 보관한다. 트래픽 수치는 프록시가 센 값이라 프록시를 재시작하면 0부터 다시 센다 |
| 사용자 (관리자) | 계정 추가·삭제, 비밀번호 재설정 |
| 내 계정 | 비밀번호 변경 |

배포는 이름을 정하고 네 가지 중 하나를 넣는다.

| 방식 | 넣는 것 | 동작 |
|---|---|---|
| 실행 중인 서비스 | `IP:포트` 또는 `localhost:포트` | 이미 떠 있는 서비스에 주소와 HTTPS만 붙인다. 다른 서버는 IP로, 이 서버에서 도는 서비스는 `localhost`로 넣는다. 그 서비스는 HTTP여야 하고, `127.0.0.1`만이 아니라 모든 주소(`0.0.0.0`)에서 듣고 있어야 한다 |
| Git 저장소 | http(s) 주소와 브랜치 | 서버가 받아서 빌드해 띄운다. 최상위에 Dockerfile이 있어야 한다 |
| 컨테이너 이미지 | 이미지 이름 | 서버가 받아서 띄운다 |
| 압축파일 | zip, tar, tar.gz | 서버에서 빌드해 띄운다. 최상위에 Dockerfile이 있어야 한다 |

주소는 `https://<이름>.<도메인>`이 되고, 이미 쓰는 이름은 거부된다. 내 앱의 이름을 다시 쓰면 새 버전으로 교체된다.

콘솔은 서버의 docker를 직접 다루므로 콘솔 계정은 서버 관리 권한에 준한다. 계정과 앱 소유자 정보는 `console-data/users.json`에 있고, 이 파일을 지우고 콘솔을 재시작하면 관리자 계정이 새로 만들어진다.

## 명령줄

같은 일을 서버의 `app` 명령으로도 한다. 개발자 PC에서는 ssh로 부른다. 명령줄로 올린 앱은 콘솔에 소유자 없이 표시되고 관리자만 콘솔에서 관리할 수 있다.

```sh
ssh <서버> /opt/deploy/app list                                  # 현재 앱과 주소
ssh <서버> /opt/deploy/app deploy myapp registry/myapp:1.0       # 이미지로 배포
git archive HEAD | ssh <서버> /opt/deploy/app deploy myapp -     # 소스(Dockerfile 포함)를 보내 서버에서 빌드
ssh <서버> /opt/deploy/app deploy legacy 10.0.0.21:8080            # 이미 떠 있는 서비스에 주소만 붙임
ssh <서버> /opt/deploy/app deploy myapp registry/myapp:1.1 --replace
ssh <서버> /opt/deploy/app logs myapp
ssh <서버> /opt/deploy/app restart myapp
ssh <서버> /opt/deploy/app stats                                 # 앱별 CPU·메모리
ssh <서버> /opt/deploy/app remove myapp
```

주소는 `https://<이름>.<도메인>`이 된다. 이미 쓰는 이름이면 배포가 거부되고, 본인 앱을 새 버전으로 바꿀 때만 `--replace`를 붙인다. 앱이 듣는 포트가 여러 개면 `--port`, 환경변수는 `-e KEY=값`으로 넘긴다. `--allow 10.0.0.0/8,192.168.1.7`처럼 주면 그 IP 대역에서만 접속되고 나머지는 403을 받는다(웹 콘솔에서는 "접속 제한" 칸). 접속 기록은 `app access <이름>`으로 본다. 시작 직후 죽는 앱은 로그를 보여 주고 이름을 반납한다.

## 에이전트에게 맡기기

앱 저장소의 에이전트 지침 파일(`AGENTS.md` 등)에 아래를 넣으면 에이전트가 목록 확인부터 배포까지 한다. `<서버>`는 실제 ssh 주소로 바꾼다.

```markdown
## 사내 배포
- 배포 명령: `ssh <서버> /opt/deploy/app` (`help`로 사용법 확인)
- 배포 전에 `app list`로 쓰는 이름을 확인하고, 겹치지 않는 이름을 고른다.
- 새 앱: `git archive HEAD | ssh <서버> /opt/deploy/app deploy <이름> - --port <앱 포트>`
- 내가 올린 앱의 새 버전일 때만 `--replace`를 붙인다. 다른 사람의 앱 이름에는 쓰지 않는다.
- 저장소 최상위에 Dockerfile이 있어야 한다. 없으면 먼저 만든다.
- 성공하면 출력된 `https://<이름>.<도메인>` 주소를 사용자에게 알려 준다. 실패하면 출력된 로그를 보고 고친다.
- `app remove`는 사용자가 요청할 때만 실행한다.
```

## 직접 compose를 쓸 때

`app`이 만드는 것과 같은 형태다. `ca`, `whoami`, `console`, `onboard`는 예약된 이름이다.

```yaml
services:
  myapp:
    extends:
      file: /opt/deploy/app.yml
      service: app
    image: myapp:latest
    labels:
      - traefik.enable=true
      - traefik.http.routers.myapp.rule=Host(`myapp.<도메인>`)

networks:
  default:
    name: intragate
    external: true
```

`app.yml`이 넣어 주는 것:

- **DNS**: 컨테이너가 다른 앱의 도메인을 풀 수 있다.
- **신뢰 설정** (사설 CA일 때): 공인 루트와 사설 루트를 합친 번들을 마운트하고 런타임별 변수를 설정한다.

| 런타임 | 변수 |
|---|---|
| Node | `NODE_EXTRA_CA_CERTS` |
| Python, curl, OpenSSL 기반 | `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE` |
| Java | `JAVA_TOOL_OPTIONS` (truststore 지정. 시작할 때 "Picked up JAVA_TOOL_OPTIONS" 한 줄이 출력된다) |

번들은 `docker compose up` 때 `ca-bundle` 서비스가 `ca/`에 만든다. 공인 루트 목록을 갱신하려면 `docker compose up ca-bundle`을 다시 실행한다.
