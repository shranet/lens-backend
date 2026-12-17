# Uç image bitta manbadan: backend (panel API, MCP), agent (SSH, docker, proyektlar papkasi) va files (proyekt fayllari).
FROM golang:1.26.10 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,id=gomod,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,id=gomod,target=/go/pkg/mod --mount=type=cache,id=gobuild,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /out/lens ./cmd/lens && \
    CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /out/lens-agent ./cmd/lens-agent && \
    CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /out/lens-files ./cmd/lens-files

# backend — imtiyozsiz user, tarmoqdan keladigan sörovlar; SSH kaliti va docker socket yöq.
FROM alpine:3.24.4 AS backend
RUN adduser -D -H -u 10001 lens
COPY --from=build /out/lens /usr/local/bin/lens
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s CMD ["lens", "healthcheck"]
ENTRYPOINT ["lens"]
CMD ["serve"]

# agent — root (rootless docker da = shranet): ~/.ssh kalitlari, docker CLI (dev image va IDE töplami build), git.
FROM alpine:3.24.4 AS agent
RUN --mount=type=cache,id=apk-cache,target=/var/cache/apk,sharing=locked \
    apk add bash openssh-client git ca-certificates docker-cli docker-cli-buildx tini
COPY --from=build /out/lens-agent /usr/local/bin/lens-agent
ENTRYPOINT ["/sbin/tini", "--", "lens-agent"]

# files — proyekt fayllari: faqat fayllar papkasi va backend bilan socket (compose da tarmoqsiz, read_only, cap_drop ALL).
# root (rootless docker da = shranet): host papkadagi fayllar egasi shranet bölsin. pdftotext — PDF matni.
FROM alpine:3.24.4 AS files
RUN --mount=type=cache,id=apk-cache,target=/var/cache/apk,sharing=locked \
    apk add poppler-utils tini
COPY --from=build /out/lens-files /usr/local/bin/lens-files
ENTRYPOINT ["/sbin/tini", "--", "lens-files"]
