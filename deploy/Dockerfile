# syntax=docker/dockerfile:1
# --- build stage: static Go binary ---
FROM golang:1.26-alpine AS build
ENV CGO_ENABLED=0 GOPROXY=https://goproxy.cn,direct
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV GOFLAGS=-mod=vendor GOPROXY=off
RUN go build -trimpath -ldflags="-s -w" -o /out/cobble ./cmd/cobble

# --- runtime stage: ubuntu 22.04 tool layer ---
FROM ubuntu:22.04
ENV DEBIAN_FRONTEND=noninteractive
# Build-time-only network: apt + pip + radare2 deb. Runtime runs offline.
RUN apt-get update && apt-get install -y --no-install-recommends \
        file binutils vim-common python3 python3-pip curl unzip tar ca-certificates xz-utils \
    && rm -rf /var/lib/apt/lists/* \
    && curl -sL -o /tmp/r2.deb \
        https://github.com/radareorg/radare2/releases/download/5.9.8/radare2_5.9.8_amd64.deb \
    && dpkg -i /tmp/r2.deb && rm /tmp/r2.deb

COPY pyproject.toml /tmp/pyproject.toml
# This container is the minimal build profile. The complete Python 3.12
# offline pack is defined in tools/python-requirements.txt.
RUN pip3 install --no-cache-dir --break-system-packages \
        "scapy==2.8.0" "pycryptodome==4.1.0" "gmpy2==2.3.2" "beautifulsoup4==4.15.0" \
    && rm /tmp/pyproject.toml

COPY --from=build /out/cobble /app/bin/cobble
COPY worker /app/worker
COPY tools /app/tools
COPY skills /app/skills
COPY deploy/ghidra-headless-capped /usr/local/bin/ghidra-headless-capped
RUN chmod +x /usr/local/bin/ghidra-headless-capped /app/bin/cobble \
    && mkdir -p /app/data \
    && useradd -r -d /app -s /usr/sbin/nologin cobble \
    && chown -R cobble:cobble /app

USER cobble
WORKDIR /app
ENTRYPOINT ["/app/bin/cobble"]
