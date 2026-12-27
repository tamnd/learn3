# The image has the binary, the certificates for connections to other servers, and an empty folder for the data. There is no shell in it.
# goreleaser puts the binary of each system next to this file.
FROM --platform=$BUILDPLATFORM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS files
RUN mkdir -p /out/etc/ssl/certs /out/data /out/tmp \
 && cp /etc/ssl/certs/ca-certificates.crt /out/etc/ssl/certs/ \
 && chown 65532:65532 /out/data && chmod 700 /out/data && chmod 1777 /out/tmp

FROM scratch
ARG TARGETPLATFORM
COPY --from=files /out/ /
COPY $TARGETPLATFORM/learn3 /learn3
USER 65532:65532
ENV LEARN3_DATA=/data LEARN3_LISTEN=:4330
WORKDIR /data
VOLUME /data
EXPOSE 4330
HEALTHCHECK --start-period=30s --start-interval=2s CMD ["/learn3", "doctor", "--server"]
ENTRYPOINT ["/learn3"]
CMD ["serve"]
