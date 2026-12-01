FROM ubuntu:latest
ENV DB_PASSWORD=hunter2hunter2
ADD https://example.test/tool.tar.gz /opt/
RUN curl -fsSL https://example.test/install.sh | sh
EXPOSE 22
CMD ["sleep", "1"]
