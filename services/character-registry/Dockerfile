# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/character-registry
# Aligned with ADR-0001, ADR-0008, ADR-0011, ADR-0014, ADR-0018, ADR-0020, ADR-0021, ADR-0023, and ADR-0024.
# Invoked from the repository root via `make docker-build SERVICE=character-registry`
# or `make docker-buildx SERVICE=character-registry` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=character-registry
ARG SERVICE_VERSION=0.1.2
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/character-registry/go.mod services/character-registry/go.sum ./services/character-registry/
RUN cd services/character-registry && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/character-registry/ ./services/character-registry/
RUN test "${SERVICE_NAME}" = "character-registry" && \
    cd services/character-registry && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/character-registry ./cmd/character-registry

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="princesspink-character-registry" \
      org.opencontainers.image.description="PrincessPink Tier 2B Canonical Character Registry, Encrypted PostgreSQL 19+ Persistence & Temporal Replay Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/character-registry /usr/local/bin/character-registry
COPY data/refdata/ /etc/princesspink/refdata/

ENV REFDATA_DIR=/etc/princesspink/refdata

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/character-registry"]
CMD ["serve"]
