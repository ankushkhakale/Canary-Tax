FROM golang:1.23-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY sim/checkout-api ./sim/checkout-api
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/checkout-api ./sim/checkout-api

FROM alpine:3.20
RUN adduser -D -H appuser
USER appuser
COPY --from=builder /out/checkout-api /usr/local/bin/checkout-api
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/checkout-api"]
