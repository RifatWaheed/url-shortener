FROM golang:1.27-alpine AS build
WORKDIR /app
COPY go.mod ./
COPY go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/snip .
# =================================================== #

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /bin/snip /bin/snip
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/bin/snip"]
