# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/attr-biological-age
# Aligned with ADR-0008, ADR-0011, ADR-0012, ADR-0014, ADR-0018, ADR-0023, and ADR-0024.
# Invoked from the repository root via `make docker-build SERVICE=attr-biological-age`
# or `make docker-buildx SERVICE=attr-biological-age` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=attr-biological-age
ARG SERVICE_VERSION=0.1.0
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/attr-biological-age/go.mod services/attr-biological-age/go.sum ./services/attr-biological-age/
RUN cd services/attr-biological-age && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/attr-biological-age/ ./services/attr-biological-age/
RUN test "${SERVICE_NAME}" = "attr-biological-age" && \
    cd services/attr-biological-age && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/attr-biological-age ./cmd/attr-biological-age

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="princesspink-attr-biological-age" \
      org.opencontainers.image.description="PrincessPink Tier 2A Stateless Chronological Age, Developmental Stage & Adult Simulation-Eligibility Attribute Calculator Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/attr-biological-age /usr/local/bin/attr-biological-age

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/attr-biological-age"]
CMD ["serve"]
