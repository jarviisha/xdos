# The collector and the api service are one binary, so they are one image and
# the container decides which subcommand runs.
FROM golang:1.26-alpine AS build
WORKDIR /src

# Dependencies first: they change far less often than the code, so this layer
# survives most rebuilds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO off because the final image has no libc to link against. Stripped because
# the symbol table is of no use in a container nobody attaches a debugger to.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /xdos ./cmd/xdos

# A scratch image has no /tmp, and the api writes one: the acceptance check
# lays a deployment's folder out somewhere it may write, because the folder
# itself is mounted read-only. Made here so it arrives with the mode a
# temporary directory has; a COPY is the only way to put an empty directory
# into an image with no shell.
RUN mkdir -m 1777 /emptytmp

FROM scratch
# The only thing a static Go binary still needs from the outside world: the
# certificate roots. Without them every https call to a source system fails
# with a verification error that reads like a network fault.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /xdos /xdos
COPY --from=build --chown=65534:65534 /emptytmp /tmp

# The two declarations the console reads to know what a deployment's own
# people may edit: the columns every staging model must return, and the
# columns every business rule has. They are the transform layer's files, not
# copies of them — the same bytes that ship to dbt — because a console that
# offered a column dbt does not enforce would be a console that lies.
COPY --from=build /src/dbt/models/staging/_stg_models.yml /contract/_stg_models.yml
COPY --from=build /src/dbt/seeds/_seeds.yml /contract/_seeds.yml

# The semantic layer's model, so that the service can check its own scoping:
# every fact cube in the scope table, every snapshot cube pinned. A cube left
# out of either is served unfiltered or summed across month ends, with a
# success status and nothing downstream able to tell — which is why the check
# has to be somewhere an operator can reach without a checkout.
COPY --from=build /src/cube /cube

# Nothing else is copied. The storage schema is compiled into the binary, so an
# image is a whole deployment rather than an image plus a volume of files that
# have to match it.

USER 65534:65534
ENTRYPOINT ["/xdos"]
CMD ["serve"]
