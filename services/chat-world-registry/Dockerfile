# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/chat-world-registry
# Aligned with ADR-0002, ADR-0008, ADR-0011, ADR-0014, ADR-0017, ADR-0023, and ADR-0024.
# Invoked from the repository root via `make docker-build SERVICE=chat-world-registry`
# or `make docker-buildx SERVICE=chat-world-registry` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=chat-world-registry
ARG SERVICE_VERSION=0.1.4
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/chat-world-registry/go.mod services/chat-world-registry/go.sum ./services/chat-world-registry/
RUN cd services/chat-world-registry && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/chat-world-registry/ ./services/chat-world-registry/
RUN test "${SERVICE_NAME}" = "chat-world-registry" && \
    cd services/chat-world-registry && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/chat-world-registry ./cmd/chat-world-registry

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="princesspink-chat-world-registry" \
      org.opencontainers.image.description="PrincessPink Tier 3 World Chat Server Directory, Occupancy Band, Recommendation & chat.* Baseline Migration Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/chat-world-registry /usr/local/bin/chat-world-registry

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/chat-world-registry"]
CMD ["serve"]
