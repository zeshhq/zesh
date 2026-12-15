# Base runner image for Zesh ephemeral sandboxes
FROM debian:bookworm-slim

ENV DEBIAN_FRONTEND=noninteractive \
    LANG=C.UTF-8 \
    LC_ALL=C.UTF-8 \
    GO_VERSION=1.24.0 \
    NODE_VERSION=22.14.0

# Install base dependencies and developer toolchains
RUN apt-get update && apt-get install -y --no-install-recommends \
    bash \
    build-essential \
    ca-certificates \
    curl \
    git \
    gnupg \
    gzip \
    jq \
    openssh-client \
    patch \
    procps \
    python3 \
    python3-pip \
    python3-venv \
    tar \
    unzip \
    wget \
    && rm -rf /var/lib/apt/lists/*

# Install Go
RUN ARCH=$(dpkg --print-architecture) && \
    case "$ARCH" in \
        amd64) GO_ARCH="amd64" ;; \
        arm64) GO_ARCH="arm64" ;; \
        *) echo "Unsupported architecture: $ARCH" && exit 1 ;; \
    esac && \
    curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${GO_ARCH}.tar.gz" | tar -C /usr/local -xz

# Install Node.js
RUN ARCH=$(dpkg --print-architecture) && \
    case "$ARCH" in \
        amd64) NODE_ARCH="x64" ;; \
        arm64) NODE_ARCH="arm64" ;; \
        *) echo "Unsupported architecture: $ARCH" && exit 1 ;; \
    esac && \
    curl -fsSL "https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-${NODE_ARCH}.tar.xz" | tar -C /usr/local --strip-components=1 -xJ

# Install Playwright Chromium runtime and shared OS libraries for browser verification
ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
RUN npx -y playwright install --with-deps chromium && chmod -R 777 /ms-playwright

# Setup workspace and developer environment
ENV GOPATH=/go
ENV PATH=/usr/local/go/bin:/go/bin:/workspace/node_modules/.bin:$PATH

RUN mkdir -p /workspace /go && chmod 777 /workspace /go

WORKDIR /workspace

CMD ["tail", "-f", "/dev/null"]

