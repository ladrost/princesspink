# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/website-service
# Aligned with ADR-0008, ADR-0011, ADR-0013, ADR-0014, ADR-0017, ADR-0023, and ADR-0024.
# Invoked from the repository root via `make docker-build SERVICE=website-service`
# or `make docker-buildx SERVICE=website-service` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=website-service
ARG SERVICE_VERSION=0.1.5
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/website-service/go.mod services/website-service/go.sum ./services/website-service/
RUN cd services/website-service && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/website-service/ ./services/website-service/
RUN test "${SERVICE_NAME}" = "website-service" && \
    cd services/website-service && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/website-service ./cmd/website-service

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="princesspink-website-service" \
      org.opencontainers.image.description="PrincessPink Always-On Tier 0 Pure-Go Static Website, Legal Pages & Authenticated Portal Snapshot Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/website-service /usr/local/bin/website-service

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/website-service"]
CMD ["serve"]
