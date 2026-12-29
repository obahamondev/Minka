FROM scratch
COPY go/ /usr/local/go/
COPY src/ /src/
ENV GOROOT=/usr/local/go PATH=/usr/local/go/bin HOME=/tmp/home GOPATH=/tmp/gopath GOCACHE=/tmp/cache GOTELEMETRY=off GOTOOLCHAIN=local GOWORK=off GOENV=off GOPROXY=off CGO_ENABLED=0 GOMAXPROCS=2 GOMEMLIMIT=384MiB
WORKDIR /src
USER 65532:65532
ENTRYPOINT ["/usr/local/go/bin/go"]
