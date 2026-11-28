FROM golang:1.23-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY sim/payment-worker ./sim/payment-worker
RUN CGO_ENABLED=0 go build -o /out/payment-worker ./sim/payment-worker

FROM alpine:3.20
RUN adduser -D -H appuser
USER appuser
COPY --from=builder /out/payment-worker /usr/local/bin/payment-worker
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/payment-worker"]
