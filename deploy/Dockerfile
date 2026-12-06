FROM golang:1.27.4 AS builder

RUN mkdir -p /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/cmd/server
COPY go.* /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/
COPY cmd/server/*.go /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/cmd/server/

RUN mkdir -p /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/k8sclient
RUN mkdir -p /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/api
RUN mkdir -p /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/isolator
RUN mkdir -p /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/hardener

COPY internal/k8sclient/*.go /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/k8sclient/
COPY internal/api/*.go /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/api/
COPY internal/isolator/*.go /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/isolator/
COPY internal/hardener/*.go /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/hardener/

WORKDIR /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool

RUN go mod download
ARG VERSION=dev
RUN go build -ldflags "-X main.Version=${VERSION}" -o server cmd/server/*

FROM gcr.io/distroless/base-debian12:latest

COPY --from=builder /go/src/github.com/betorvs/svc-net-sec-k8s-sre-tool/server /bin/server

USER 65534

ENTRYPOINT ["/bin/server"]