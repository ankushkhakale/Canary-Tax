FROM golang:1.23-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/canarytax ./cmd/canarytax

FROM alpine:3.20
COPY --from=builder /out/canarytax /usr/local/bin/canarytax
EXPOSE 9101
ENTRYPOINT ["/usr/local/bin/canarytax"]
