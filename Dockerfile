FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /tubemeta .
FROM alpine:3.22
RUN apk add --no-cache ca-certificates yt-dlp && mkdir /data && chown 10001:10001 /data
COPY --from=build /tubemeta /usr/local/bin/
USER 10001:10001
EXPOSE 18476
ENTRYPOINT ["tubemeta","-data","/data","-listen",":18476"]
