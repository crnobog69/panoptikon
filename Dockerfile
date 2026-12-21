# The image for Argus. The programs come ready from: go run ./tools/build -version vX.Y.Z
FROM alpine:3.25
ARG TARGETARCH
# mtr may open raw sockets, so Argus itself does not need root
RUN apk add --no-cache mtr ca-certificates && apk add --no-cache --virtual .cap libcap-setcap \
 && setcap cap_net_raw+ep /usr/sbin/mtr-packet && apk del .cap
ADD dist/argus-linux-${TARGETARCH}.tar.gz /app/
ENV ARGUS_DATA=/data
USER 1000:1000
HEALTHCHECK --interval=60s --timeout=10s --start-period=20s CMD ["/app/argus", "-health"]
ENTRYPOINT ["/app/argus"]
