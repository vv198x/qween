FROM alpine:latest as build
RUN apk add --no-cache ca-certificates


FROM scratch

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY qween /

EXPOSE 7772

ENTRYPOINT ["./qween"]