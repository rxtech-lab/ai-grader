FROM golang:1.25.8-bookworm@sha256:4557cf171e3cdf5053a298d5171b1a5f5734d920260c25f22c79e94760eb2084 AS go
FROM --platform=$BUILDPLATFORM golang:1.25.8-bookworm@sha256:4557cf171e3cdf5053a298d5171b1a5f5734d920260c25f22c79e94760eb2084 AS standard
ARG TARGETARCH
# Include immutable standard archives for the target. Each attempt still owns
# its writable module/build cache, including on a host emulating this target.
RUN CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" GODEBUG=installgoroot=all go install std \
    && mkdir /archives && cp -a "/usr/local/go/pkg/linux_$TARGETARCH" /archives/

FROM oven/bun:1.3.11@sha256:0733e50325078969732ebe3b15ce4c4be5082f18c4ac1a0f0ca4839c2e4e42a7 AS bun
FROM node:24.14.1-bookworm@sha256:80fc934952c8f1b2b4d39907af7211f8a9fff1a4c2cf673fb49099292c251cec

# The full Debian buildpack image supplies Git, Python, GCC and G++.
COPY --from=go /usr/local/go /usr/local/go
COPY --from=standard /archives/ /usr/local/go/pkg/
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
WORKDIR /opt/grader
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund && npm cache clean --force \
    && ln -s /opt/grader/node_modules/.bin/solcjs /usr/local/bin/solc
ADD --checksum=sha256:f3b60b20ffaadd4415ed7957212a38ac63fa4c5fa375bd0f4a797777940fad13 https://files.pythonhosted.org/packages/07/25/ee8c38ae72d66b844ce8eb9711ba905dba21ca1a8a0c960057c41cd23337/pip-26.3-py3-none-any.whl /opt/grader/pip.whl
RUN chmod 0444 /opt/grader/pip.whl
COPY workspace.py packages.py /opt/grader/
COPY smoke.sh /usr/local/bin/grader-smoke
COPY solidity.cjs /opt/grader/solidity.cjs
RUN chmod 0555 /usr/local/bin/grader-smoke && mkdir /workspace && chown 65534:65534 /workspace
ENV PATH="/usr/local/go/bin:/opt/grader/node_modules/.bin:${PATH}" \
    NODE_PATH=/opt/grader/node_modules HOME=/tmp GOPATH=/tmp/go GOCACHE=/tmp/go-build \
    GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOSUMDB=off CGO_ENABLED=0 GODEBUG=installgoroot=all
WORKDIR /workspace
USER 65534:65534
CMD ["sleep", "infinity"]
