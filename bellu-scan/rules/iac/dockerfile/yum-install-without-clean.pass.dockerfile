FROM alpine:3.19
RUN yum install -y curl && yum clean all
