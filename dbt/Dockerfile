# The transform step runs as an ephemeral container that cron starts and that
# exits with a status worth alerting on.

# The same binary the collector and the api are, built the same way. It runs
# first inside this image: the models a deployment's configuration declares
# are written immediately before dbt reads them, from the configuration the
# deployment is collecting on, so what somebody saved in the console is what
# the next build transforms.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /xdos ./cmd/xdos

FROM python:3.12-slim

# Pinned: a transform layer that changes version on its own between two runs
# changes numbers on its own between two runs.
RUN pip install --no-cache-dir dbt-core==1.12.4 dbt-postgres==1.11.0

COPY --from=build /xdos /usr/local/bin/xdos
COPY deploy/dbt-run /usr/local/bin/dbt-run

# Written by the preparation step and thrown away with the container. A build
# input that outlives its build is one that can go stale, and this one cannot.
RUN mkdir -p /generated

WORKDIR /dbt
ENTRYPOINT ["dbt-run"]
CMD ["build"]
