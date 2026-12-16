# syntax=docker/dockerfile:1

FROM golang:1.23-bookworm AS builder

RUN apt-get update && apt-get install -y --no-install-recommends \
    git make curl unzip xz-utils ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Node.js 19.8.0
RUN curl -fsSL https://nodejs.org/dist/v19.8.0/node-v19.8.0-linux-x64.tar.xz \
    | tar -xJ -C /usr/local --strip-components=1

# protoc 25.9
RUN curl -fsSL https://github.com/protocolbuffers/protobuf/releases/download/v25.9/protoc-25.9-linux-x86_64.zip -o /tmp/protoc.zip \
    && unzip -o /tmp/protoc.zip -d /usr/local \
    && chmod +x /usr/local/bin/protoc \
    && rm /tmp/protoc.zip

RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.6

WORKDIR /src
COPY . .

RUN npm ci
RUN make custom-items
RUN make dist/wotlk/.dirstamp
RUN make wowsimwotlk

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y ca-certificates && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /src/wowsimwotlk /app/wowsimwotlk
RUN mkdir -p /data

ENV DATA_DIR=/data HOST=0.0.0.0:3333
EXPOSE 3333
VOLUME ["/data"]

ENTRYPOINT ["/app/wowsimwotlk", "--launch=false", "--usefs=false"]
