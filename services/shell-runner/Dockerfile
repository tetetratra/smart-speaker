FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY internal/resultfile/*.go ./internal/resultfile/
COPY internal/shellinspect/*.go ./internal/shellinspect/
COPY services/shell-runner/main.go services/shell-runner/inspect.go ./services/shell-runner/
RUN CGO_ENABLED=0 go build -trimpath -o /shell-runner ./services/shell-runner

FROM nixos/nix:2.34.6
ENV HOME=/workspace/home \
    USER=runner \
    PATH=/workspace/home/.nix-profile/bin:/nix/var/nix/profiles/default/bin:/bin \
    NIX_PATH=""
RUN set -eu; \
    printf 'runner:x:17200:17200::/workspace/home:/bin/sh\n' >> /etc/passwd; \
    printf 'runner:x:17200:\n' >> /etc/group; \
    mkdir -p /workspace/home /workspace/work /workspace/inputs /run/speaker-shell; \
    chown -R 17200:17200 /nix /workspace/home /workspace/work /run/speaker-shell; \
    printf 'experimental-features = nix-command flakes\nbuild-users-group =\nsandbox = false\nflake-registry =\n' > /etc/nix/nix.conf
COPY --from=build /shell-runner /shell-runner
WORKDIR /workspace/work
USER 17200:17200
ENTRYPOINT ["/shell-runner"]
