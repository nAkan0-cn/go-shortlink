#第一阶段 编译

FROM golang:1.27-alpine AS build
ENV GOPROXY=https://goproxy.cn,direct
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /shortlink ./cmd/server

#第二阶段 运行

FROM alpine:3.22
COPY --from=build  /shortlink /shortlink
EXPOSE 8080
ENTRYPOINT ["/shortlink"]