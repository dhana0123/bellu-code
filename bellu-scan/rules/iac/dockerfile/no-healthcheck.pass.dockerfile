FROM alpine:3.19
HEALTHCHECK CMD wget -q -O /dev/null http://localhost/ || exit 1
CMD ["/bin/app"]
