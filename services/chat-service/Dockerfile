# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/chat-service
# Aligned with ADR-0002, ADR-0008, ADR-0011, ADR-0014, ADR-0022, ADR-0023, ADR-0024, and ADR-0025.
# Invoked from the repository root via `make docker-build SERVICE=chat-service`
# or `make docker-buildx SERVICE=chat-service` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=chat-service
ARG SERVICE_VERSION=0.1.5
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/chat-service/go.mod services/chat-service/go.sum ./services/chat-service/
RUN cd services/chat-service && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/chat-service/ ./services/chat-service/
RUN test "${SERVICE_NAME}" = "chat-service" && \
    cd services/chat-service && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/chat-service ./cmd/chat-service

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="princesspink-chat-service" \
      org.opencontainers.image.description="PrincessPink Tier 3 Real-Time World, Group & DM Chat, Per-Channel HKDF-SHA-384 AEAD Persistence & GDPR Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/chat-service /usr/local/bin/chat-service

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/chat-service"]
CMD ["serve"]
