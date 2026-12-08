FROM golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build_deps

RUN apk add --no-cache git

WORKDIR /workspace

COPY go.mod .
COPY go.sum .

RUN go mod download

FROM build_deps AS build

# Stamped into the binary by the -X flags below (the binary reports them
# in its startup log line). The defaults cover a build with no
# build-args, so a bare `docker build` produces a visible dev build.
ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED=

COPY . .

# The builders (docker, buildx, buildah) export declared ARGs to the
# RUN shell's environment, so the shell expands the ${...} form: the
# outer double quotes let that happen while the escaped inner quotes
# protect the -extldflags value. A single-quoted -ldflags would stamp
# the literal "${VERSION}" text into the binary instead.
RUN CGO_ENABLED=0 go build -o webhook -ldflags "-w -extldflags \"-static\" -X main.version=${VERSION} -X main.revision=${REVISION} -X main.created=${CREATED}" .

FROM alpine:3.24@sha256:0f49f331d9212aff11b932863be4eb01cdf962969aa86dab7d1ee21ac6f5f52b

RUN apk add --no-cache ca-certificates

COPY --from=build /workspace/webhook /usr/local/bin/webhook

USER 65532:65532

ENTRYPOINT ["webhook"]
