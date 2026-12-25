FROM docker.io/library/node:24.24.0-bookworm-slim@sha256:115c0283a4266dd3efe6c0cd3841738842d8fd66fb8b4fd2eebbaee2ff7d27b8 AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
# 构建上下文不带 .git，构建信息只能由 make image 用 --build-arg 传进来
ARG MADOUMAKI_BUILD_TAG=
ARG MADOUMAKI_BUILD_COMMIT=
ARG MADOUMAKI_BUILD_COMMIT_TIME=
ARG MADOUMAKI_BUILD_DIRTY=
RUN pnpm build

FROM docker.io/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG MADOUMAKI_BUILD_TAG=
ARG MADOUMAKI_BUILD_COMMIT=
ARG MADOUMAKI_BUILD_COMMIT_TIME=
ARG MADOUMAKI_BUILD_DIRTY=
RUN BI=github.com/madousho-ai/madoumaki/internal/buildinfo \
    && CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X $BI.tag=${MADOUMAKI_BUILD_TAG} -X $BI.commit=${MADOUMAKI_BUILD_COMMIT} -X $BI.commitTime=${MADOUMAKI_BUILD_COMMIT_TIME} -X $BI.dirty=${MADOUMAKI_BUILD_DIRTY}" -o /madoumaki ./cmd/madoumaki \
    && mkdir -p /data/images

FROM gcr.io/distroless/base-debian12:nonroot@sha256:7f0c72cd138b442ae0deeb69c08b1acf5525439ba251a49ad93c320a061567e5
ARG MADOUMAKI_BUILD_TAG=
ARG MADOUMAKI_BUILD_COMMIT=
LABEL org.opencontainers.image.title="madoumaki" \
      org.opencontainers.image.source="https://github.com/madousho-ai/madoumaki" \
      org.opencontainers.image.version="${MADOUMAKI_BUILD_TAG}" \
      org.opencontainers.image.revision="${MADOUMAKI_BUILD_COMMIT}"
COPY --from=build /madoumaki /madoumaki
# distroless 没有 shell，没法在运行镜像里 chown；不预建 /data 和 /data/images 的话，
# Compose 创建的数据卷归 root 所有，nonroot 进程写不进 SQLite 和图片目录。
COPY --from=build --chown=65532:65532 /data /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/madoumaki", "serve"]
