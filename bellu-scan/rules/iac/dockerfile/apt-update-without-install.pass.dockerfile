FROM alpine:3.19
RUN apt-get update && apt-get install -y --no-install-recommends curl
