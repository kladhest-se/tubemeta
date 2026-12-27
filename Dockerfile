FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod *.go yt-dlp.asc update-yt-dlp.sh ./
RUN CGO_ENABLED=0 go build -trimpath -o /tubemeta .
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl gpg \
    && rm -rf /var/lib/apt/lists/* \
    && install -d -m 0700 -o 10001 -g 10001 /data
COPY --from=build /tubemeta /usr/local/bin/
ENV TUBEMETA_YTDLP=auto
USER 10001:10001
EXPOSE 18476
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["curl", "-fsS", "http://127.0.0.1:18476/health"]
ENTRYPOINT ["tubemeta","-data","/data","-listen",":18476"]
