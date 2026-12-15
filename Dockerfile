FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build_deps

RUN apk add --no-cache git

WORKDIR /workspace

COPY go.mod .
COPY go.sum .

RUN go mod download

FROM build_deps AS build

# Stamped into the binary by the -X flags in the build stage.
ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED=

COPY . .

# -ldflags must stay double-quoted for the ARGs to expand; single-quoting stamps literal "${VERSION}".
RUN CGO_ENABLED=0 go build -o webhook -ldflags "-w -extldflags \"-static\" -X main.version=${VERSION} -X main.revision=${REVISION} -X main.created=${CREATED}" .

FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc

RUN apk add --no-cache ca-certificates

COPY --from=build /workspace/webhook /usr/local/bin/webhook

USER 65532:65532

ENTRYPOINT ["webhook"]
