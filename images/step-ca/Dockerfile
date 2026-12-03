# smallstep/step-ca rebuilt from source with a current Go toolchain and patched libraries.
# Same layout and behavior as the official image (entrypoint with DOCKER_STEPCA_INIT_*, healthcheck,
# /home/step volume), without the KMS plugin (cloud KMS and HSM keys only).
# CI publishes this as ghcr.io/spro1/intragate-step-ca and rebuilds it weekly.
# Keep in step with the image tag in compose.step-ca.yml.
ARG STEP_VERSION=0.30.2

FROM golang:1.27-alpine AS build
ARG STEP_VERSION
RUN apk add --no-cache git libcap
# Minimum versions that fix the CVEs found by Trivy in the official image. Drop when upstream catches up.
ARG PATCHES="golang.org/x/crypto@v0.58.0 golang.org/x/net@v0.62.0 google.golang.org/grpc@v1.83.2 \
  github.com/go-jose/go-jose/v3@v3.0.5 github.com/go-jose/go-jose/v4@v4.1.6 github.com/jackc/pgx/v5@v5.9.0 \
  github.com/klauspost/compress@v1.18.7"
ENV CGO_ENABLED=0
# go get also raises modules a repo does not use; tidy drops them again.
RUN git clone --depth 1 -b v${STEP_VERSION} https://github.com/smallstep/certificates /ca \
 && cd /ca && go get ${PATCHES} && go mod tidy \
 && go build -trimpath -ldflags "-s -w -X main.Version=${STEP_VERSION}" -o /out/step-ca ./cmd/step-ca \
 && setcap CAP_NET_BIND_SERVICE=+eip /out/step-ca \
 && cp docker/entrypoint.sh /out/entrypoint.sh
RUN git clone --depth 1 -b v${STEP_VERSION} https://github.com/smallstep/cli /cli \
 && cd /cli && go get ${PATCHES} && go mod tidy \
 && go build -trimpath -ldflags "-s -w -X main.Version=${STEP_VERSION}" -o /out/step ./cmd/step
# License texts of every module compiled into the binaries, for redistribution (Apache-2.0, MIT, BSD, MPL-2.0).
RUN for p in /ca:./cmd/step-ca /cli:./cmd/step; do (cd ${p%%:*} \
      && go list -deps -f '{{with .Module}}{{.Path}}@{{.Version}} {{.Dir}}{{end}}' ${p##*:} | sort -u); done | sort -u \
    | while read -r mod dir; do \
        d=/out/licenses/${mod%@}; mkdir -p "$d"; \
        for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do [ ! -f "$f" ] || cp "$f" "$d"/; done; \
        [ -n "$(ls "$d")" ] || { echo "no license file: $mod" >&2; exit 1; }; \
      done

FROM alpine:3
ENV STEP="/home/step" STEPPATH="/home/step" \
    CONFIGPATH="/home/step/config/ca.json" PWDPATH="/home/step/secrets/password"
RUN apk upgrade --no-cache && apk add --no-cache bash curl tzdata jq \
 && addgroup -g 1000 step && adduser -D -u 1000 -G step step && chown step:step /home/step
COPY --from=build /out/step /out/step-ca /usr/local/bin/
COPY --from=build /out/entrypoint.sh /entrypoint.sh
COPY --from=build /out/licenses /usr/share/licenses/step-ca
COPY NOTICE /usr/share/licenses/step-ca/NOTICE
LABEL org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.description="smallstep step-ca rebuilt with patched dependencies, for intragate"
USER step
WORKDIR /home/step
VOLUME ["/home/step"]
STOPSIGNAL SIGTERM
HEALTHCHECK CMD step ca health 2>/dev/null | grep "^ok" >/dev/null
ENTRYPOINT ["/bin/bash", "/entrypoint.sh"]
CMD ["/usr/local/bin/step-ca", "--password-file", "/home/step/secrets/password", "/home/step/config/ca.json"]
