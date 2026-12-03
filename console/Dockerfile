FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod main.go en.go page.html ./
RUN CGO_ENABLED=0 go build -o /console .

# 콘솔이 ./app 스크립트를 실행하므로 docker CLI, bash, git, GNU tar가 필요하다.
FROM docker:28-cli
RUN apk add --no-cache bash git tar
COPY --from=build /console /usr/local/bin/console
ENTRYPOINT ["console"]
