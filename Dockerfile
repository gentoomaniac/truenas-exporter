# the CA bundle is the same on every architecture, so build this stage natively (no emulation
# for the arm64 image)
FROM --platform=$BUILDPLATFORM alpine:3 AS certs
RUN apk add --no-cache ca-certificates

FROM scratch

# scratch has no CA bundle, which verified TLS to TrueNAS needs.
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY truenas-exporter /

ENTRYPOINT ["/truenas-exporter"]
