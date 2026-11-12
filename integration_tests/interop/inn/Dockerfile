FROM debian:bookworm-slim
RUN apt-get update -qq && \
    (DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends inn2 openssl ca-certificates || \
     (printf '\ndomain: spindle.test\n' >> /etc/news/inn.conf && dpkg --configure -a)) && \
    test -x /usr/lib/news/bin/nnrpd && rm -rf /var/lib/apt/lists/*
COPY start.sh /usr/local/bin/start-spindle-news
ENTRYPOINT ["/bin/sh", "/usr/local/bin/start-spindle-news"]
