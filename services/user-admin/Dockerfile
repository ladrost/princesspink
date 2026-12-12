# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/user-admin
# Aligned with ADR-0008, ADR-0011, ADR-0014, ADR-0017, ADR-0023, and ADR-0024.
# Invoked from the repository root via `make docker-build SERVICE=user-admin`
# or `make docker-buildx SERVICE=user-admin` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=user-admin
ARG SERVICE_VERSION=0.1.0
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/user-admin/go.mod services/user-admin/go.sum ./services/user-admin/
RUN cd services/user-admin && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/user-admin/ ./services/user-admin/
RUN test "${SERVICE_NAME}" = "user-admin" && \
    cd services/user-admin && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/user-admin ./cmd/user-admin

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.title="princesspink-user-admin" \
      org.opencontainers.image.description="PrincessPink Always-On Tier 0 Identity, Auth, RBAC, Group Governance & GDPR Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/user-admin /usr/local/bin/user-admin

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/user-admin"]
CMD ["serve"]
