# One Dockerfile for every style: docker build --build-arg SERVICE=layered .
FROM golang:1.27-alpine AS builder

ARG SERVICE
RUN test -n "$SERVICE" || (echo "build with --build-arg SERVICE=layered|hexagonal|cqrs" && false)

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY internal ./internal
COPY ${SERVICE} ./${SERVICE}
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./${SERVICE}

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/app /app
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
