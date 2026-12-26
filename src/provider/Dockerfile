# qtcloud-infra provider：多阶段构建，静态编译。
# 运行时从环境变量读取配置（QTCLOUD_INFRA_ADDR、QTCLOUD_INFRA_STORAGE_*、
# QTCLOUD_INFRA_API_BASE_URL、QTCLOUD_OSS_*）。

FROM golang:1.26-alpine AS build

WORKDIR /src

ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/qtcloud-infra-server ./cmd/server

FROM alpine:3.20

RUN addgroup -S app && adduser -S -G app app
COPY --from=build /out/qtcloud-infra-server /usr/local/bin/qtcloud-infra-server

USER app
EXPOSE 8080

CMD ["/usr/local/bin/qtcloud-infra-server"]
