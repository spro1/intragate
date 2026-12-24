package main

import (
	"sort"
	"strings"
)

// 영어 번역표. 화면(page.html)은 한국어로 쓰고, 영어 화면은 아래 표로 원문 조각을 바꿔서 만든다.
// 화면에 문구를 더하면 여기에도 더한다. 빠뜨리면 TestEnglishComplete가 실패한다.

// toEN은 한국어 화면 원문을 영어로 바꾼다. 긴 조각부터 바꿔 짧은 조각이 긴 문장 안을 건드리지 않게 한다.
func toEN(src string) string {
	keys := make([]string, 0, len(enPage))
	for k := range enPage {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return len(keys[i]) > len(keys[j]) || len(keys[i]) == len(keys[j]) && keys[i] < keys[j]
	})
	for _, k := range keys {
		src = strings.ReplaceAll(src, k, enPage[k])
	}
	return strings.Replace(src, `<html lang="ko">`, `<html lang="en">`, 1)
}

// tr은 서버가 만드는 문구를 고른 언어로 바꾼다. 표에 없으면 그대로 둔다.
func tr(lang, s string) string {
	if v, ok := enMsg[s]; ok && lang == "en" {
		return v
	}
	return s
}

// enPage: 화면 원문 조각 → 영어. 짧은 낱말은 앞뒤 태그를 함께 적어 다른 문장과 겹치지 않게 한다.
var enPage = map[string]string{
	// 공통
	`컨테이너는 떠 있지만 연결한 서비스가 답하지 않습니다`:       `The container is up but the service behind it does not answer`,
	`응답 없음{{else if .Up}}실행 중{{else}}중지됨`: `Not responding{{else if .Up}}Running{{else}}Stopped`,
	`처음 쓰는 PC 설정하기`:                       `Set up a new PC`,
	`이 주소들이 열리지 않는 PC에서 한 번만 실행합니다. 동료에게 아래 명령을 그대로 전달하면 됩니다.`: `Run this once on a PC where these addresses do not open. You can send the command below to a colleague as is.`,
	`macOS (터미널)`:                 `macOS (Terminal)`,
	`Linux (터미널)`:                 `Linux (Terminal)`,
	`Windows (관리자 PowerShell)`:    `Windows (admin PowerShell)`,
	`끝나면 브라우저를 완전히 껐다 켭니다.`:       `When it finishes, quit the browser completely and start it again.`,
	`설정 되돌리기 (DNS 설정과 루트 인증서 제거)`: `Undo (removes the DNS setting and the root certificate)`,
	`>로그인<`:                       `>Log in<`,
	`>로그아웃<`:                      `>Log out<`,
	`>아이디<`:                       `>Username<`,
	`>비밀번호<`:                      `>Password<`,
	`>앱</a>`:                      `>Apps</a>`,
	`>모니터링</a>`:                   `>Monitoring</a>`,
	`>사용자</a>`:                    `>Users</a>`,
	`>내 계정</a>`:                   `>Account</a>`,
	`자동으로 만들어진 초기 비밀번호를 쓰고 있습니다. 아래에서 바꿔 주세요.`: `You are using the auto-generated initial password. Change it below.`,
	`자동으로 만들어진 초기 비밀번호를 쓰고 있습니다.`:              `You are using the auto-generated initial password.`,
	`비밀번호 바꾸기`:     `Change password`,
	`앱 열기 ↗`:       `Open app ↗`,
	`열기 ↗`:         `Open ↗`,
	`배포 로그 보기`:     `Show deploy log`,
	`>로그</a>`:      `>Logs</a>`,
	`>수정</a>`:      `>Edit</a>`,
	`← 앱 목록`:       `← Apps`,
	`>새로고침<`:       `>Refresh<`,
	`아직 로그가 없습니다.`: `No logs yet.`,

	// 포털과 앱 목록
	`<h1>앱</h1><p>{{.Domain}} 에서 쓸 수 있는 앱입니다.`: `<h1>Apps</h1><p>Apps available on {{.Domain}}.`,
	`<h1>앱</h1><p>{{.Domain}} 에 올라와 있는 앱입니다.`:  `<h1>Apps</h1><p>Apps deployed on {{.Domain}}.`,
	`아직 배포된 앱이 없습니다`:                           `No apps deployed yet`,
	`＋ 새 앱 배포`:                                 `＋ Deploy new app`,
	`<span>전체</span>`:                          `<span>Total</span>`,
	`<span>실행 중</span>`:                        `<span>Running</span>`,
	`<span>중지됨</span>`:                         `<span>Stopped</span>`,
	`배포된 앱`:                                    `Deployed apps`,
	` 내 앱만`:                                    ` My apps only`,
	`이름으로 찾기`:                                  `Search by name`,
	`소유자 {{.Owner}}{{else}}시스템`:                `Owner {{.Owner}}{{else}}System`,
	`{{else}}시스템{{end}}`:                       `{{else}}System{{end}}`,
	`{{.Name}} 앱을 재시작할까요? 잠깐 접속이 끊깁니다.`: `Restart {{.Name}}? It will be unreachable for a moment.`,
	`{{.Name}} 앱을 삭제할까요? 되돌릴 수 없습니다.`:   `Remove {{.Name}}? This cannot be undone.`,
	`<button>재시작</button>`:              `<button>Restart</button>`,
	`>삭제</button>`:                      `>Remove</button>`,
	`조건에 맞는 앱이 없습니다.`:                   `No apps match.`,
	`첫 앱을 올리면 여기에 주소와 상태가 나타납니다.`:       `Deploy your first app and its address and status appear here.`,
	`서버에서 전체 제거하기`:                      `Remove everything from the server`,
	`모든 앱, 계정, 발급된 인증서가 지워지고 되돌릴 수 없습니다. 서버에 ssh로 접속해 실행합니다.`: `All apps, accounts and issued certificates are deleted and cannot be restored. Run this over ssh on the server.`,
	`# 배포한 앱 모두 삭제`:                 `# remove all deployed apps`,
	`# DNS, 프록시, CA, 콘솔 중지와 데이터 삭제`: `# stop DNS, proxy, CA and console, delete data`,
	`# 설정과 CA 파일 삭제`:                `# delete settings and CA files`,
	`그다음 각 PC에서 위 "처음 쓰는 PC 설정하기"의 되돌리기 명령을 실행합니다. 서버를 먼저 지웠다면 PC에서는 받아 둔 파일로 <span class="mono">bash install-macos.sh uninstall</span> 을 실행합니다.`: `Then run the undo command from "Set up a new PC" above on each PC. If the server is already gone, run <span class="mono">bash install-macos.sh uninstall</span> with the downloaded file.`,

	// 배포와 수정
	`{{.F.name}} 수정{{else}}새 앱 배포`: `Edit {{.F.name}}{{else}}Deploy new app`,
	`값을 바꾸고 배포하면 새 설정으로 교체됩니다. 그대로 배포하면 최신 소스로 다시 배포합니다.`: `Change values and deploy to replace the app. Deploy unchanged to rebuild from the latest source.`,
	`주소를 정하고 무엇을 연결할지 고르면 HTTPS 주소가 만들어집니다.`:              `Pick an address and what to connect, and an HTTPS address is created.`,
	`주소 정하기`: `Choose an address`,
	`소문자, 숫자, 하이픈만 쓸 수 있습니다.`:             `Lowercase letters, digits and hyphens only.`,
	`무엇을 연결할까요?`:                          `What do you want to connect?`,
	`<b>실행 중인 서비스</b><span>이미 떠 있는 IP:포트`: `<b>Running service</b><span>An IP:PORT that is already up`,
	`<b>Git 저장소</b><span>받아서 빌드`:          `<b>Git repository</b><span>Clone and build`,
	`<b>컨테이너 이미지</b><span>만들어 둔 이미지`:      `<b>Container image</b><span>An image you already built`,
	`<b>압축파일 올리기</b><span>소스를 올려 빌드`:      `<b>Upload archive</b><span>Upload source and build`,
	`서비스 위치`:                           `Service location`,
	`10.0.0.21:8080 또는 localhost:3000`: `10.0.0.21:8080 or localhost:3000`,
	`이미 떠 있는 서비스에 주소와 HTTPS만 붙입니다. 다른 서버는 <b>IP:포트</b>, 이 서버에서 도는 서비스는 <b>localhost:포트</b>로 넣습니다.`: `Adds only an address and HTTPS to a service that is already running. Use <b>IP:PORT</b> for another server and <b>localhost:PORT</b> for a service on this server.`,
	`저장소 주소`: `Repository URL`,
	`>브랜치<`:  `>Branch<`,
	`기본 브랜치`: `default branch`,
	`저장소 최상위에 Dockerfile이 있어야 합니다. 서버가 받아서 빌드합니다.`: `A Dockerfile must be at the top of the repository. The server clones and builds it.`,
	`>이미지<`: `>Image<`,
	`서버가 받을 수 있는 레지스트리의 이미지여야 합니다.`:                          `The image must be in a registry the server can pull from.`,
	`소스 압축파일을 끌어다 놓거나 눌러서 고르세요`:                              `Drop a source archive here or click to choose`,
	`zip · tar · tar.gz, 512MB까지. 최상위에 Dockerfile이 있어야 합니다.`: `zip · tar · tar.gz, up to 512 MB. A Dockerfile must be at the top level.`,
	`<h2>접속 제한 `:    `<h2>Access restriction `,
	`<h2>설정 `:       `<h2>Settings `,
	`>선택</span>`:    `>optional</span>`,
	`접속을 허용할 IP 대역`: `IP ranges allowed to connect`,
	`비우면 누구나 접속합니다. 쉼표로 여러 개를 씁니다. 목록에 없는 PC는 "Forbidden"(403)을 받으니 본인 PC의 대역도 넣으세요.`: `Leave empty to allow everyone. Separate several with commas. PCs outside the list get "Forbidden" (403), so include your own range.`,
	`앱이 듣는 포트`: `Port the app listens on`,
	`포트를 하나만 노출하는 이미지는 비워도 됩니다.`: `Leave empty if the image exposes exactly one port.`,
	`>환경변수<`:             `>Environment variables<`,
	`KEY=값&#10;한 줄에 하나씩`: `KEY=value&#10;one per line`,
	`>배포하기<`:             `>Deploy<`,
	`'배포하기'`:             `'Deploy'`,
	`>취소<`:               `>Cancel<`,
	`빌드하고 있습니다. 몇 분 걸릴 수 있으니 창을 닫지 마세요.`: `Building. This can take a few minutes, so keep this window open.`,
	`이미 쓰는 이름입니다. 다른 이름을 고르세요.`:          `This name is taken. Choose another.`,
	`내 앱입니다. 배포하면 새 버전으로 교체됩니다.`:         `This is your app. Deploying replaces it with a new version.`,
	`쓸 수 있는 이름입니다.`:                      `This name is available.`,
	`배포 중…`:                              `Deploying…`,
	`서버와 연결이 끊겼습니다. 앱 목록에서 배포됐는지 확인하세요.`: `Lost connection to the server. Check the app list to see whether it was deployed.`,

	// 모니터링
	`<h1>모니터링</h1>`:                   `<h1>Monitoring</h1>`,
	`10초마다 새로 고칩니다. 마지막 갱신`:           `Refreshes every 10 seconds. Last update`,
	`지금 새로고침`:                         `Refresh now`,
	`실행 중인 앱`:                         `apps running`,
	`분당 요청 (전체)`:                      `requests/min (all)`,
	`CPU 합계 (코어 1개 = 100%)`:           `total CPU (1 core = 100%)`,
	`앱 메모리 합계`:                        `total app memory`,
	`서버 디스크 여유 ({{.DiskPct}} 사용)`:     `server disk free ({{.DiskPct}} used)`,
	`서버 메모리 사용`:                       `server memory used`,
	`서버 부하 (코어 {{.Cores}}개, 넘으면 과부하)`: `server load ({{.Cores}} cores; above that is overload)`,
	`<th>앱</th><th>상태</th><th>분당 요청 (최근 1시간)</th><th>누적 요청</th><th>응답</th><th>CPU</th><th>메모리</th><th>인증서</th>`: `<th>App</th><th>Status</th><th>Requests/min (last hour)</th><th>Total requests</th><th>Response</th><th>CPU</th><th>Memory</th><th>Certificate</th>`,
	`죽어서 다시 뜬 횟수`:     `restarts after crash`,
	`>/분<`:            `>/min<`,
	`최근 1시간 분당 요청 추이`: `requests per minute over the last hour`,
	`>오류 {{printf`:    `>errors {{printf`,
	`최근 5분 오류율`:       `error rate, last 5 min`,
	`{{.T.Size}} 전송`:  `{{.T.Size}} sent`,
	`오류는 서버 오류(5xx)입니다. 인증서는 자동으로 갱신되며, 14일 안쪽으로 남았는데 갱신되지 않으면 빨갛게 표시합니다. 요청 수, 오류, 응답 시간, 전송량은 프록시가 시작된 뒤의 누적값입니다. 앱 이름을 누르면 상세 화면이 열립니다. 추이는 최근 1시간만 보관하고 콘솔을 재시작하면 지워집니다.`: `Errors are server errors (5xx). Certificates renew automatically; one with under 14 days left that has not renewed is shown in red. Request counts, errors, response time and bytes sent are totals since the proxy started. Click an app name for details. Trends cover the last hour and are cleared when the console restarts.`,
	`← 모니터링`:                       `← Monitoring`,
	`<span>분당 요청</span>`:           `<span>requests/min</span>`,
	`평균 응답 시간 (누적)`:                `average response time (total)`,
	`전송량 (누적)`:                     `bytes sent (total)`,
	`<span>메모리</span>`:             `<span>memory</span>`,
	`<span>인증서</span>`:             `<span>certificate</span>`,
	`· 지금 {{.Now}} · 최고 {{.Peak}}`: `· now {{.Now}} · peak {{.Peak}}`,
	`{{.Title}} 최근 1시간 추이`:         `{{.Title}}, last hour`,
	`그래프는 최근 1시간이고 왼쪽이 과거입니다. 세로 눈금은 그 시간 안의 최고값에 맞춥니다. 콘솔을 재시작하면 지워집니다.`: `Graphs cover the last hour, oldest on the left. The vertical scale follows the peak in that hour. Cleared when the console restarts.`,
	`아직 쌓인 기록이 없습니다. 요청이 들어오면 추이가 나타납니다.`:                                 `No history yet. Trends appear once requests arrive.`,
	`응답 코드별 요청 수`:               `Requests per status code`,
	`<th>코드</th><th>누적 요청</th>`: `<th>Code</th><th>Total requests</th>`,
	`요청이 많은 IP</h2>`:            `Busiest client IPs</h2>`,
	`<th>요청 수</th>`:             `<th>Requests</th>`,
	`최근 접속 기록 (100건)`:           `Recent requests (100)`,
	`<th>시각</th><th>IP</th><th>요청</th><th>응답</th><th>걸린 시간</th>`: `<th>Time</th><th>IP</th><th>Request</th><th>Status</th><th>Duration</th>`,
	`아직 접속 기록이 없습니다.`:                                            `No requests recorded yet.`,
	`접속 기록은 프록시 로그의 최근 5000줄에서 고르며, "요청이 많은 IP"는 그 안의 이 앱 요청(최대 1000건)을 셉니다. 프록시 로그는 20MB까지만 보관합니다. 콘솔의 상태 확인 요청은 빼고 보여 줍니다.`: `Requests are picked from the last 5000 lines of the proxy log, and "Busiest client IPs" counts this app's requests within them (up to 1000). The proxy log is capped at 20 MB. The console's own health checks are left out.`,
	`최근 로그 (100줄)`:                   `Recent logs (100 lines)`,
	`{{.App}} 로그</h1><p>최근 100줄입니다.`: `{{.App}} logs</h1><p>The last 100 lines.`,

	// 사용자와 계정
	`<h1>사용자</h1><p>콘솔에 로그인할 수 있는 계정입니다. 계정이 있으면 이 서버에 앱을 띄울 수 있습니다.`: `<h1>Users</h1><p>Accounts that can log in to the console. Anyone with an account can run apps on this server.`,
	`<th>아이디</th><th>권한</th>`: `<th>Username</th><th>Role</th>`,
	`(나)`:                     `(me)`,
	`관리자{{else}}개발자`:          `Admin{{else}}Developer`,
	`비밀번호 재설정`:                `Reset password`,
	`{{.Name}} 의 새 비밀번호`:      `New password for {{.Name}}`,
	`"8자 이상"`:                 `"8+ characters"`,
	`>8자 이상<`:                 `>8+ characters<`,
	`>바꾸기<`:                   `>Change<`,
	`>변경<`:                    `>Change<`,
	`{{.Name}} 계정을 삭제할까요?`:    `Delete the account {{.Name}}?`,
	`내 비밀번호 변경`:               `Change my password`,
	`비밀번호 변경`:                 `Change password`,
	`사용자 추가`:                  `Add user`,
	`소문자, 숫자, 점, 밑줄, 하이픈`:     `Lowercase letters, digits, dot, underscore, hyphen`,
	`8자 이상. 본인에게 전달하고 로그인 후 바꾸게 하세요.`: `8+ characters. Pass it to the user and have them change it after logging in.`,
	` 관리자 권한 주기`:    ` Grant admin rights`,
	`>추가<`:          `>Add<`,
	`<h1>내 계정</h1>`: `<h1>Account</h1>`,
	`현재 비밀번호`:       `Current password`,
	`새 비밀번호 확인`:     `Confirm new password`,
	`>새 비밀번호<`:      `>New password<`,
}

// enMsg: 서버가 만드는 문구 → 영어. %s가 있는 것은 msgf로 채운다.
var enMsg = map[string]string{
	"발급 안 됨":           "not issued",
	"%d일 남음":           "%d days left",
	"분당 요청":            "Requests/min",
	"분당 서버 오류(5xx)":    "Server errors (5xx)/min",
	"평균 응답 시간":         "Average response time",
	"메모리":              "Memory",
	" /분":              " /min",
	"관리자만 쓸 수 있습니다.":   "Admins only.",
	"내 앱만 관리할 수 있습니다.": "You can manage only your own apps.",
	"zip, tar, tar.gz 파일만 올릴 수 있습니다":                                   "Only zip, tar and tar.gz files can be uploaded",
	"요청을 읽지 못했습니다. 파일은 512MB까지 올릴 수 있습니다.":                             "Could not read the request. Files can be up to 512 MB.",
	"이름은 소문자, 숫자, 하이픈만 쓸 수 있습니다.":                                      "Names can use only lowercase letters, digits and hyphens.",
	"'%s' 은 다른 사용자의 앱입니다. 다른 이름을 고르세요.":                                "'%s' belongs to another user. Choose another name.",
	"서비스 위치는 IP:포트 형식입니다. 예: 10.0.0.21:8080 (이 서버의 서비스는 localhost:포트)": "Service location must be IP:PORT, for example 10.0.0.21:8080 (use localhost:PORT for a service on this server)",
	"이미지 이름이 잘못됐습니다.":                                                  "Invalid image name.",
	"Git 주소는 http:// 또는 https:// 로 시작해야 합니다.":                          "The Git URL must start with http:// or https://.",
	"올릴 파일을 고르세요.":                                                     "Choose a file to upload.",
	"배포 방식을 고르세요.":                                                     "Choose what to connect.",
	"포트는 숫자여야 합니다.":                                                    "The port must be a number.",
	"접속 허용 대역은 IP나 CIDR 형식입니다. 예: 10.0.0.0/8, 192.168.1.7":             "Allowed ranges must be IPs or CIDRs, for example 10.0.0.0/8, 192.168.1.7",
	"환경변수는 한 줄에 KEY=값 형식으로 씁니다.":                                       "Environment variables are written one per line as KEY=value.",
	"배포하지 못했습니다. 아래 로그를 확인하세요.":                                        "Deploy failed. See the log below.",
	"%s 앱을 배포했습니다.":                                                    "Deployed %s.",
	"아이디 또는 비밀번호가 틀렸습니다.":                                              "Wrong username or password.",
	"%s 앱을 재시작하지 못했습니다.":                                               "Could not restart %s.",
	"%s 앱을 재시작했습니다.":                                                   "Restarted %s.",
	"%s 앱을 삭제하지 못했습니다.":                                                "Could not remove %s.",
	"%s 앱을 삭제했습니다.":                                                    "Removed %s.",
	"저장하지 못했습니다. 서버 로그를 확인하세요.":                                        "Could not save. Check the server log.",
	"'%s' 은 지금 배포 중입니다. 끝난 뒤에 다시 하세요.":                                 "'%s' is being deployed right now. Try again when it finishes.",
	"현재 비밀번호가 틀렸습니다.":                                                  "Current password is wrong.",
	"새 비밀번호는 8자 이상이어야 합니다.":                                            "The new password must be at least 8 characters.",
	"새 비밀번호와 확인이 서로 다릅니다.":                                             "The new password and its confirmation differ.",
	"비밀번호를 바꿨습니다.":                                                     "Password changed.",
	"아이디는 소문자, 숫자, 점, 밑줄, 하이픈으로 32자까지 씁니다.":                            "Usernames use lowercase letters, digits, dot, underscore and hyphen, up to 32 characters.",
	"이미 있는 아이디입니다.":                                                    "That username already exists.",
	"비밀번호는 8자 이상이어야 합니다.":                                              "The password must be at least 8 characters.",
	"%s 계정을 추가했습니다.":                                                   "Added the account %s.",
	"없는 계정입니다.":                                                        "No such account.",
	"%s 계정의 비밀번호를 바꿨습니다.":                                              "Changed the password of %s.",
	"자기 자신은 삭제할 수 없습니다.":                                               "You cannot delete yourself.",
	"%s 계정을 삭제했습니다. 이 사용자의 앱은 남아 있고 관리자가 관리합니다.":                       "Deleted the account %s. Their apps remain and are managed by admins.",
}
