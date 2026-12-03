# syntax=docker/dockerfile:1

# ---- build ----
FROM golang:1.26-alpine AS build
WORKDIR /src

# Download modules first so this layer is cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Static binary: no cgo, so it runs on distroless/static. Time zones are
# embedded via time/tzdata in cmd/api, so ?tz= works without OS tzdata.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# ---- run ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
USER nonroot:nonroot
# Default listen port; platforms such as Render override it with $PORT.
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/api"]
