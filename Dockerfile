FROM --platform=$BUILDPLATFORM node:22-alpine AS web-builder
WORKDIR /src/web
RUN corepack enable && corepack prepare pnpm@10.33.0 --activate
COPY web/package.json web/pnpm-lock.yaml* ./
RUN pnpm install --frozen-lockfile || pnpm install
COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY cmd/ ./cmd/
COPY pkg/ ./pkg/
COPY migration/ ./migration/
COPY module/ ./module/
COPY deploy/ ./deploy/
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/gitea-ext ./cmd/server

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -o /out/gitea-ext-runner ./cmd/runner

FROM alpine:3.21
LABEL org.opencontainers.image.source="https://github.com/azicen/gitea-ext"
RUN apk add --no-cache ca-certificates tzdata git
ENV TZ=Asia/Shanghai
COPY --from=go-builder /out/gitea-ext /usr/local/bin/gitea-ext
COPY --from=go-builder /out/gitea-ext-runner /usr/local/bin/gitea-ext-runner
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/gitea-ext"]
