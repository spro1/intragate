FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod main.go auth.go deploy.go monitor.go en.go page.html ./
RUN CGO_ENABLED=0 go build -o /console .

# 콘솔이 ./app 스크립트를 실행하므로 docker CLI, bash, git, GNU tar가 필요하다.
FROM docker:29-cli
RUN apk upgrade --no-cache && apk add --no-cache bash git tar # upgrade: base image patches lag behind Alpine
COPY --from=build /console /usr/local/bin/console
ENTRYPOINT ["console"]
