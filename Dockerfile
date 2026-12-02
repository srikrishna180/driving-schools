# Two stages, and the final one is empty.
#
# The Go binary is statically linked with CGO_ENABLED=0 and carries its own
# templates, CSS and htmx, so it needs nothing from a base image — no libc,
# no shell, no package manager. That removes the entire class of "a CVE was
# found in a distro package this app never calls", and makes the image about
# 20MB instead of the 120MB Node one.

FROM golang:1.27-alpine AS build
WORKDIR /src

# Dependencies first, so a code change does not re-download the module
# cache on every build.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# -trimpath keeps build-machine paths out of panics and binary diffs.
# -ldflags "-s -w" drops the symbol table and DWARF, which is a few MB of
# nothing useful in production.
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath -ldflags="-s -w" \
    -o /out/server ./cmd/server

# Root certificates, so the binary can talk to Stripe and Resend over TLS.
# A scratch image has none, and without them every outbound HTTPS call fails
# with an opaque x509 error.
#
# Timezone data is NOT copied here: cmd/server imports time/tzdata, which
# embeds the IANA database in the binary. One fewer thing to go missing, and
# it matters — a failed zone lookup falls back to UTC and shifts every
# displayed time by ten hours without erroring.
FROM alpine:3 AS certs
RUN apk add --no-cache ca-certificates

FROM scratch
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/server /server

# The database lives on a mounted volume, never in the image: a container
# filesystem is thrown away on every deploy.
ENV DATABASE_PATH=/data/app.db
ENV PORT=8080
EXPOSE 8080

# Runs as root, and has to.
#
# Fly's init mounts the volume as `uid: 0, gid: 0, chmod 0755` on every boot
# — the boot log says so — and there is no way to configure that. SQLite
# needs to create `app.db-wal` and `app.db-shm` *next to* the database, so it
# needs write permission on the directory, not just the file. A non-root user
# therefore cannot write at all: reads succeed, every write fails, and the
# symptom is a login that verifies the password and then 500s on the session
# insert. Chowning the volume does not help, because the next boot re-mounts
# it root-owned.
#
# What would normally justify a non-root user is mostly absent here: this is
# a single-process microVM with no shell, no package manager and no other
# tenant, and the only writable path is the volume this process owns.
ENTRYPOINT ["/server"]
