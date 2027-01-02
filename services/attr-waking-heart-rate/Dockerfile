# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-stage static Linux container image for services/attr-waking-heart-rate
# Aligned with ADR-0008, ADR-0011, ADR-0012, ADR-0014, ADR-0018, ADR-0023, and ADR-0024.
# Invoked from the repository root via `make docker-build SERVICE=attr-waking-heart-rate`
# or `make docker-buildx SERVICE=attr-waking-heart-rate` (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG SERVICE_NAME=attr-waking-heart-rate
ARG SERVICE_VERSION=0.1.0
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src
ENV GOWORK=off

# Copy standalone module manifests first for layer-cached dependency download.
COPY services/attr-waking-heart-rate/go.mod services/attr-waking-heart-rate/go.sum ./services/attr-waking-heart-rate/
RUN cd services/attr-waking-heart-rate && go mod download && go mod verify

# Copy full service source and build a stripped, reproducible static Linux ELF
# binary with embedded semantic version, commit, and build timestamp.
COPY services/attr-waking-heart-rate/ ./services/attr-waking-heart-rate/
RUN test "${SERVICE_NAME}" = "attr-waking-heart-rate" && \
    cd services/attr-waking-heart-rate && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/attr-waking-heart-rate ./cmd/attr-waking-heart-rate

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="princesspink-attr-waking-heart-rate" \
      org.opencontainers.image.description="PrincessPink Tier 2A Stateless Lifecycle Resting Waking Heart Rate and Age-Stage Reference Band Attribute Calculator Microservice" \
      org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/attr-waking-heart-rate /usr/local/bin/attr-waking-heart-rate

EXPOSE 50051 9090

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/attr-waking-heart-rate"]
CMD ["serve"]
