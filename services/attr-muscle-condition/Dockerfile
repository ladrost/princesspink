# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/attr-muscle-condition
# Aligned with ADR-0008, ADR-0011, ADR-0012, ADR-0014, ADR-0018, ADR-0023, and ADR-0024.
# Invoked from the repository root via `make docker-build SERVICE=attr-muscle-condition`
# or `make docker-buildx SERVICE=attr-muscle-condition` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=attr-muscle-condition
ARG SERVICE_VERSION=0.1.0
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/attr-muscle-condition/go.mod services/attr-muscle-condition/go.sum ./services/attr-muscle-condition/
RUN cd services/attr-muscle-condition && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/attr-muscle-condition/ ./services/attr-muscle-condition/
RUN test "${SERVICE_NAME}" = "attr-muscle-condition" && \
    cd services/attr-muscle-condition && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/attr-muscle-condition ./cmd/attr-muscle-condition

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="princesspink-attr-muscle-condition" \
      org.opencontainers.image.description="PrincessPink Tier 2A Stateless Musculoskeletal Conditioning Tier Attribute Calculator Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/attr-muscle-condition /usr/local/bin/attr-muscle-condition

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/attr-muscle-condition"]
CMD ["serve"]
